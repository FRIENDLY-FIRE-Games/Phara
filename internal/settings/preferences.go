package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"unicode/utf8"

	"phara/internal/platform"
)

const MaxPortableBytes = 64 * 1024

var ErrUnauthorized = errors.New("settings access denied")

type Values map[string]json.RawMessage

// Policy is a typed proposal for human preference defaults/mandatory values;
// it is separate from operational server fields. The future persistence layer
// must compare the version and session epoch in its transaction.
type Policy struct {
	Version   int64  `json:"version"`
	Defaults  Values `json:"defaults"`
	Mandatory Values `json:"mandatory"`
}

func validateValues(values Values, allowed func(Field) bool) (Values, error) {
	if len(values) > len(fields) {
		return nil, ErrInvalidValue
	}
	out := make(Values, len(values))
	for id, input := range values {
		field, ok := fields[id]
		if !ok {
			return nil, ErrUnknownField
		}
		if !allowed(field) {
			return nil, ErrWrongScope
		}
		value, err := validate(field, input)
		if err != nil {
			return nil, err
		}
		out[id] = value
	}
	return out, nil
}

func ValidatePolicy(policy Policy) (Policy, error) {
	if policy.Version < 0 {
		return Policy{}, ErrInvalidValue
	}
	check := func(values Values) (Values, error) {
		out, err := validateValues(values, func(field Field) bool { return field.Scope == User && field.Policy })
		if errors.Is(err, ErrWrongScope) {
			return nil, ErrPolicyField
		}
		return out, err
	}
	defaults, err := check(policy.Defaults)
	if err != nil {
		return Policy{}, err
	}
	mandatory, err := check(policy.Mandatory)
	if err != nil {
		return Policy{}, err
	}
	return Policy{Version: policy.Version, Defaults: defaults, Mandatory: mandatory}, nil
}

// PlanPolicy accepts a proposed complete policy (not a patch or persistence).
// Changing mandatory values is a dangerous action: the caller must obtain a
// fresh action-bound step-up and check the authoritative current version.
func PlanPolicy(actor Actor, current, proposed Policy) (Policy, bool, error) {
	if !actor.CanOpenConsole() {
		return Policy{}, false, ErrUnauthorized
	}
	old, err := ValidatePolicy(current)
	if err != nil {
		return Policy{}, false, err
	}
	next, err := ValidatePolicy(proposed)
	if err != nil {
		return Policy{}, false, err
	}
	// A stale version must not be reinterpreted as a new proposal.
	if old.Version != next.Version {
		return Policy{}, false, ErrInvalidValue
	}
	return next, !equalValues(old.Mandatory, next.Mandatory), nil
}

func equalValues(left, right Values) bool {
	if len(left) != len(right) {
		return false
	}
	for id, value := range left {
		if !bytes.Equal(value, right[id]) {
			return false
		}
	}
	return true
}

type Source string

const (
	Builtin       Source = "builtin"
	ServerDefault Source = "server-default"
	UserChoice    Source = "explicit"
	ServerLocked  Source = "server-mandatory"
)

type Effective struct {
	Value         json.RawMessage `json:"value"`
	Source        Source          `json:"source"`
	Locked        bool            `json:"locked"`
	Reason        string          `json:"reason,omitempty"`
	PolicyVersion int64           `json:"policyVersion"`
}

// Resolve provides effective values of one field in one verified account/device
// preference store. Operational server settings and the profile are distinct
// domains, not resolved against personal policies.
func Resolve(id string, explicit Values, policy Policy) (Effective, error) {
	field, ok := fields[id]
	if !ok {
		return Effective{}, ErrUnknownField
	}
	if field.Scope != User && field.Scope != Device {
		return Effective{}, ErrWrongScope
	}
	checked, err := ValidatePolicy(policy)
	if err != nil {
		return Effective{}, err
	}
	if value, ok := checked.Mandatory[id]; ok {
		return Effective{Value: clone(value), Source: ServerLocked, Locked: true, Reason: "server-policy", PolicyVersion: checked.Version}, nil
	}
	if input, ok := explicit[id]; ok {
		value, err := validate(field, input)
		if err != nil {
			return Effective{}, err
		}
		return Effective{Value: value, Source: UserChoice, PolicyVersion: checked.Version}, nil
	}
	if value, ok := checked.Defaults[id]; ok {
		return Effective{Value: clone(value), Source: ServerDefault, PolicyVersion: checked.Version}, nil
	}
	return Effective{Value: clone(field.Default), Source: Builtin, PolicyVersion: checked.Version}, nil
}

type Patch struct {
	Values         Values `json:"values"`
	RequiresStepUp bool   `json:"requiresStepUp"`
}

// PlanPatch is a proposal validator, not a save operation. The scope is chosen by
// the authenticated endpoint or native device manager, not by arbitrary input.
// Profile mutations remain in the existing identity API.
func PlanPatch(actor Actor, scope Scope, proposed Values, policy Policy) (Patch, error) {
	if !actor.Allows(scope) {
		return Patch{}, ErrUnauthorized
	}
	if scope == Profile {
		return Patch{}, ErrWrongScope
	}
	checked, err := ValidatePolicy(policy)
	if err != nil {
		return Patch{}, err
	}
	values, err := validateValues(proposed, func(field Field) bool { return field.Scope == scope })
	if err != nil {
		return Patch{}, err
	}
	out := Patch{Values: values}
	for id := range values {
		if _, ok := checked.Mandatory[id]; ok {
			return Patch{}, ErrLockedField
		}
		out.RequiresStepUp = out.RequiresStepUp || fields[id].Danger == StepUp
	}
	return out, nil
}

// PlanSectionReset removes explicit personal preferences (inherits effective
// defaults), never a profile, runtime setting, session, raw device ID or cache.
func PlanSectionReset(actor Actor, scope Scope, section string, policy Policy) ([]string, error) {
	if !actor.Allows(scope) {
		return nil, ErrUnauthorized
	}
	if scope != User && scope != Device {
		return nil, ErrWrongScope
	}
	checked, err := ValidatePolicy(policy)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0)
	known := false
	for _, field := range Fields(scope) {
		if field.Section != section {
			continue
		}
		known = true
		if _, locked := checked.Mandatory[field.ID]; !locked {
			out = append(out, field.ID)
		}
	}
	if !known {
		return nil, ErrUnknownField
	}
	return out, nil
}

type portableDocument struct {
	SchemaVersion int    `json:"schemaVersion"`
	Values        Values `json:"values"`
}

// Export emits only explicitly allowlisted portable preference fields. Unknown,
// identity, operational, private ID/path/device settings are dropped without
// inspection or echo. It never includes account/server identifiers or secrets.
func Export(actor Actor, user, device Values) ([]byte, error) {
	if !actor.Allows(User) {
		return nil, ErrUnauthorized
	}
	out := make(Values)
	for _, entry := range []struct {
		scope Scope
		input Values
	}{{User, user}, {Device, device}} {
		for _, field := range Fields(entry.scope) {
			if !field.Exportable {
				continue
			}
			input, ok := entry.input[field.ID]
			if !ok {
				continue
			}
			value, err := validate(field, input)
			if err != nil {
				return nil, err
			}
			out[field.ID] = value
		}
	}
	if err := ValidateShortcutAssignments(out); err != nil {
		return nil, err
	}
	result, err := json.Marshal(portableDocument{SchemaVersion: SchemaVersion, Values: out})
	if err != nil || len(result) > MaxPortableBytes {
		return nil, ErrImport
	}
	return result, nil
}

type ImportPreview struct {
	User    Values   `json:"user"`
	Device  Values   `json:"device"`
	Blocked []string `json:"blocked"` // known locked field IDs, never untrusted values
}

// PreviewImport strictly validates the portable document. Unknown, duplicated,
// non-portable, foreign or malformed fields reject the entire document without
// echoing their contents. Known policy-locked fields are explicitly listed but
// never returned in an applicable patch. The caller must display a preview,
// bind it to a verified target scope and obtain explicit confirmation before
// applying; policy/version and session must be rechecked at apply time.
func PreviewImport(actor Actor, input []byte, policy Policy) (ImportPreview, error) {
	if !actor.Allows(User) {
		return ImportPreview{}, ErrUnauthorized
	}
	if len(input) == 0 || len(input) > MaxPortableBytes || !utf8.Valid(input) {
		return ImportPreview{}, ErrImport
	}
	var envelope map[string]json.RawMessage
	if !platform.DecodeStrictJSON(input, &envelope) || len(envelope) != 2 ||
		!bytes.Equal(bytes.TrimSpace(envelope["schemaVersion"]), raw(SchemaVersion)) {
		return ImportPreview{}, ErrImport
	}
	valueJSON := bytes.TrimSpace(envelope["values"])
	if len(valueJSON) == 0 || valueJSON[0] != '{' {
		return ImportPreview{}, ErrImport
	}
	var values Values
	if !platform.DecodeStrictJSON(valueJSON, &values) || len(values) > len(fields) {
		return ImportPreview{}, ErrImport
	}
	checked, err := ValidatePolicy(policy)
	if err != nil {
		return ImportPreview{}, err
	}
	out := ImportPreview{User: make(Values), Device: make(Values), Blocked: make([]string, 0)}
	for id, input := range values {
		field, ok := fields[id]
		if !ok || !field.Exportable || (field.Scope != User && field.Scope != Device) {
			return ImportPreview{}, ErrNotPortable
		}
		value, err := validate(field, input)
		if err != nil {
			return ImportPreview{}, err
		}
		if _, locked := checked.Mandatory[id]; locked {
			out.Blocked = append(out.Blocked, id)
			continue
		}
		if field.Scope == User {
			out.User[id] = value
		} else {
			out.Device[id] = value
		}
	}
	if err := ValidateShortcutAssignments(out.Device); err != nil {
		return ImportPreview{}, err
	}
	slices.Sort(out.Blocked)
	return out, nil
}
