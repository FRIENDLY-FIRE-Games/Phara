package settings

// Review-only narrow general notification preference authority helper. The
// actual owner adapter must supply initialized persisted account flags and
// explicit initialized policy version. Registry defaults alone never allow.
import (
	"bytes"
	"encoding/json"
)

var notificationReviewFields = []string{"notifications.messenger", "notifications.mentions", "notifications.direct", "notifications.sound", "notifications.push"}

func notificationReviewField(id string) bool {
	for _, v := range notificationReviewFields {
		if id == v {
			return true
		}
	}
	return false
}

// All values are explicit bools, and full account initialization requires every
// supported field. Never resolve a missing field through builtin defaults.
func ValidateNotificationReviewValues(input Values, complete bool) (Values, error) {
	if input == nil || len(input) > len(notificationReviewFields) || complete && len(input) != len(notificationReviewFields) {
		return nil, ErrInvalidValue
	}
	out := make(Values, len(input))
	for id, v := range input {
		if !notificationReviewField(id) {
			return nil, ErrUnknownField
		}
		value, e := ValidateValue(id, v)
		if e != nil {
			return nil, e
		}
		out[id] = value
	}
	return out, nil
}

// Optional alert policy may add a mandatory disable, never force a user opted-out flag to true.
func ValidateNotificationReviewMandatory(input Values) (Values, error) {
	checked, e := ValidateNotificationReviewValues(input, false)
	if e != nil {
		return nil, e
	}
	for _, v := range checked {
		if !bytes.Equal(v, []byte("false")) {
			return nil, ErrPolicyField
		}
	}
	return checked, nil
}
func ValidateNotificationReviewPolicy(p Policy) (Policy, error) {
	if p.Version <= 0 || len(p.Defaults) != 0 {
		return Policy{}, ErrInvalidValue
	}
	values, e := ValidateNotificationReviewMandatory(p.Mandatory)
	if e != nil {
		return Policy{}, e
	}
	return ValidatePolicy(Policy{Version: p.Version, Mandatory: values})
}

// Self patch: complete explicit initialization, then only unlocked fields. A
// newly initialized account must explicitly choose the mandatory effective
// value for locked fields, never stage hidden contrary values. Existing values
// under a subsequent mandatory lock are retained, not silently rewritten.
func PatchNotificationReviewValues(current, patch Values, initialized bool, p Policy) (Values, error) {
	policy, e := ValidateNotificationReviewPolicy(p)
	if e != nil {
		return nil, e
	}
	checked, e := ValidateNotificationReviewValues(patch, !initialized)
	if e != nil {
		return nil, e
	}
	if len(checked) == 0 {
		return nil, ErrInvalidValue
	}
	if !initialized {
		for id, v := range policy.Mandatory {
			if !bytes.Equal(checked[id], v) {
				return nil, ErrLockedField
			}
		}
		return checked, nil
	}
	old, e := ValidateNotificationReviewValues(current, true)
	if e != nil {
		return nil, e
	}
	for id, v := range checked {
		if _, locked := policy.Mandatory[id]; locked {
			return nil, ErrLockedField
		}
		old[id] = v
	}
	return old, nil
}

// Actual effective owner flags, with separate known revisions. Special mention
// current version1 text channel uses messenger+mentions and surface-specific
// allow; direct flag applies only to actual direct notification caller. No
// mandatory security, unread, badges, message persistence or voice policy.
func ResolveNotificationReview(explicit Values, preferenceVersion int64, p Policy, surface string, direct bool) (bool, error) {
	if preferenceVersion <= 0 {
		return false, ErrInvalidValue
	}
	values, e := ValidateNotificationReviewValues(explicit, true)
	if e != nil {
		return false, e
	}
	policy, e := ValidateNotificationReviewPolicy(p)
	if e != nil {
		return false, e
	}
	required := []string{"notifications.messenger", "notifications.mentions"}
	if direct {
		required = append(required, "notifications.direct")
	}
	switch surface {
	case "in-app":
	case "push":
		required = append(required, "notifications.push")
	case "sound":
		required = append(required, "notifications.sound")
	default:
		return false, ErrInvalidValue
	}
	for _, id := range required {
		effective, e := Resolve(id, values, policy)
		if e != nil || effective.Source == Builtin || effective.Source == ServerDefault {
			return false, ErrInvalidValue
		}
		var allow bool
		if json.Unmarshal(effective.Value, &allow) != nil || !allow {
			return false, nil
		}
	}
	return true, nil
}
