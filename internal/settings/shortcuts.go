package settings

import (
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
)

var (
	ErrShortcutConflict = errors.New("settings shortcut conflict")
	shortcutKey         = regexp.MustCompile(`^([A-Z0-9]|F([1-9]|1[0-2]))$`)
	// Common browser/native destructive or navigation shortcuts. The device
	// manager must additionally ask the actual platform and validate the full
	// command registry before applying any remap.
	reservedModKeys = []string{"L", "R", "T", "W", "N", "F4", "Shift+C", "Shift+I", "Shift+J", "Shift+N", "Shift+T", "Shift+W"}
)

func canonicalShortcut(value string) (string, error) {
	if len(value) > 40 {
		return "", ErrInvalidValue
	}
	parts := strings.Split(value, "+")
	if len(parts) < 2 || len(parts) > 4 {
		return "", ErrInvalidValue
	}
	key := strings.ToUpper(parts[len(parts)-1])
	if !shortcutKey.MatchString(key) {
		return "", ErrInvalidValue
	}
	mods := map[string]bool{}
	for _, part := range parts[:len(parts)-1] {
		switch part {
		case "Mod", "Ctrl", "Alt", "Shift", "Meta":
			if mods[part] {
				return "", ErrInvalidValue
			}
			mods[part] = true
		default:
			return "", ErrInvalidValue
		}
	}
	if !mods["Mod"] && !mods["Ctrl"] && !mods["Meta"] || mods["Mod"] && (mods["Ctrl"] || mods["Meta"]) || mods["Ctrl"] && mods["Meta"] {
		return "", ErrInvalidValue
	}
	// Ctrl/Meta/Mod+known browser shortcuts are reserved; do not allow
	// hiding security-relevant native navigation behind a remap.
	reservedKey := key
	if mods["Shift"] {
		reservedKey = "Shift+" + reservedKey
	}
	if !mods["Alt"] && slices.Contains(reservedModKeys, reservedKey) {
		return "", ErrInvalidValue
	}
	out := make([]string, 0, len(parts))
	for _, mod := range []string{"Mod", "Ctrl", "Meta", "Alt", "Shift"} {
		if mods[mod] {
			out = append(out, mod)
		}
	}
	return strings.Join(append(out, key), "+"), nil
}

// ValidateShortcutAssignments checks the currently registered command
// contexts against a complete candidate device preference map. Defaults fill
// missing keys. Generic patch validation alone cannot detect conflict with
// a different previously saved key; call this after merging the proposed
// local patch and again before actually binding keyboard handlers.
func ValidateShortcutAssignments(candidate Values) error {
	seen := map[string]bool{}
	for _, field := range Fields(Device) {
		if field.Kind != Shortcut {
			continue
		}
		input, ok := candidate[field.ID]
		if !ok {
			input = field.Default
		}
		canonical, err := validate(field, input)
		if err != nil {
			return err
		}
		var binding string
		if err := json.Unmarshal(canonical, &binding); err != nil {
			return ErrInvalidValue
		}
		// Product Mod is Ctrl on Windows, Meta on macOS and can be either
		// in the browser. Conservatively forbid an ambiguous same-context
		// remap even on a platform for which the other key is distinct.
		binding = strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(binding, "Mod+"), "Ctrl+"), "Meta+")
		key := field.ShortcutContext + "\x00" + binding
		if seen[key] {
			return ErrShortcutConflict
		}
		seen[key] = true
	}
	return nil
}
