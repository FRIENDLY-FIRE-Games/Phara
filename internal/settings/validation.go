package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
	"unicode"
	"unicode/utf8"
)

const maxValueBytes = 4096

var (
	ErrUnknownField = errors.New("unknown settings field")
	ErrInvalidValue = errors.New("invalid settings value")
	ErrWrongScope   = errors.New("incorrect settings scope")
	ErrPolicyField  = errors.New("field does not accept a server preference policy")
	ErrLockedField  = errors.New("field is locked by server policy")
	ErrImport       = errors.New("invalid settings import")
	ErrNotPortable  = errors.New("setting is not portable")
)

var (
	integerSyntax = regexp.MustCompile(`^-?(0|[1-9][0-9]*)$`)
	zoneSyntax    = regexp.MustCompile(`^[A-Za-z0-9_+-]+(/[A-Za-z0-9_+-]+)+$`)
	handleSyntax  = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,31}$`)
	reservedTags  = []string{"all", "everyone", "here", "channel", "system", "admin", "phara"}
)

func clone(value json.RawMessage) json.RawMessage {
	return append(json.RawMessage(nil), value...)
}

// ValidateValue checks and canonicalizes the shape only. It is not approval,
// ownership, a ready voice capability, a real signed catalog check, or a
// substitute for the existing identity/domain validation.
func ValidateValue(id string, input json.RawMessage) (json.RawMessage, error) {
	field, ok := fields[id]
	if !ok {
		return nil, ErrUnknownField
	}
	return validate(field, input)
}

func validate(field Field, input json.RawMessage) (json.RawMessage, error) {
	if len(input) == 0 || len(input) > maxValueBytes || !utf8.Valid(input) || !json.Valid(input) {
		return nil, ErrInvalidValue
	}
	input = bytes.TrimSpace(input)
	switch field.Kind {
	case Boolean:
		if !bytes.Equal(input, []byte("true")) && !bytes.Equal(input, []byte("false")) {
			return nil, ErrInvalidValue
		}
		return clone(input), nil
	case Integer:
		if !integerSyntax.Match(input) || len(input) > 16 {
			return nil, ErrInvalidValue
		}
		value, err := strconv.Atoi(string(input))
		if err != nil || field.Min == nil || field.Max == nil || value < *field.Min || value > *field.Max {
			return nil, ErrInvalidValue
		}
		if field.ID == "files.cache-limit-mib" && value > 0 && value < 16 {
			return nil, ErrInvalidValue
		}
		return raw(value), nil
	case Choice, Text, TimeZone, Shortcut:
		if len(input) == 0 || input[0] != '"' {
			return nil, ErrInvalidValue
		}
		var value string
		if err := json.Unmarshal(input, &value); err != nil || !safeString(value, field.ID == "profile.bio") {
			return nil, ErrInvalidValue
		}
		switch field.Kind {
		case Choice:
			if !slices.Contains(field.Choices, value) {
				return nil, ErrInvalidValue
			}
		case Text:
			if field.ID == "profile.display-name" {
				value = strings.TrimSpace(value)
			}
			n := utf8.RuneCountInString(value)
			if field.Min == nil || field.Max == nil || n < *field.Min || n > *field.Max {
				return nil, ErrInvalidValue
			}
			if field.ID == "profile.handle" && (!handleSyntax.MatchString(value) || slices.Contains(reservedTags, value)) {
				return nil, ErrInvalidValue
			}
		case Shortcut:
			var err error
			value, err = canonicalShortcut(value)
			if err != nil {
				return nil, err
			}
		case TimeZone:
			// Limit names to canonical area/location style or UTC; reject path
			// traversal, arbitrary absolute paths and host-specific "Local".
			if value != "UTC" && (len(value) > 128 || !zoneSyntax.MatchString(value)) {
				return nil, ErrInvalidValue
			}
			if _, err := time.LoadLocation(value); err != nil {
				return nil, ErrInvalidValue
			}
		}
		return raw(value), nil
	case Weekdays:
		if len(input) == 0 || input[0] != '[' {
			return nil, ErrInvalidValue
		}
		// Avoid json.Unmarshal's permissive null-to-zero conversion and
		// reject floats, objects, strings, repeated or out-of-range days.
		var values []json.RawMessage
		if err := json.Unmarshal(input, &values); err != nil || len(values) > 7 {
			return nil, ErrInvalidValue
		}
		days := make([]int, 0, len(values))
		for _, item := range values {
			if !integerSyntax.Match(item) {
				return nil, ErrInvalidValue
			}
			day, err := strconv.Atoi(string(item))
			if err != nil || day < 1 || day > 7 || slices.Contains(days, day) {
				return nil, ErrInvalidValue
			}
			days = append(days, day)
		}
		slices.Sort(days)
		return raw(days), nil
	default:
		return nil, ErrInvalidValue
	}
}

func safeString(value string, multiline bool) bool {
	// Invalid UTF-16 escapes decode to RuneError; fail closed at the settings
	// boundary instead of saving a malformed identifier or contact.
	if strings.ContainsRune(value, utf8.RuneError) {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) && !(multiline && (r == '\n' || r == '\t')) {
			return false
		}
	}
	return true
}
