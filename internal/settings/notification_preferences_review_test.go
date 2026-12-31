package settings

import (
	"encoding/json"
	"errors"
	"testing"
)

func reviewFlags() Values {
	return Values{"notifications.messenger": json.RawMessage("true"), "notifications.mentions": json.RawMessage("true"), "notifications.direct": json.RawMessage("true"), "notifications.sound": json.RawMessage("true"), "notifications.push": json.RawMessage("false")}
}
func TestNotificationReviewRequiresInitializedCompleteFlagsAndDenyOnlyPolicy(t *testing.T) {
	p := Policy{Version: 1, Mandatory: Values{}}
	flags := reviewFlags()
	if allow, e := ResolveNotificationReview(flags, 1, p, "in-app", false); e != nil || !allow {
		t.Fatal(e)
	}
	if allow, e := ResolveNotificationReview(flags, 1, p, "push", false); e != nil || allow {
		t.Fatal("push optout bypass", e)
	}
	if allow, e := ResolveNotificationReview(flags, 0, p, "in-app", false); e == nil || allow {
		t.Fatal("uninitialized account")
	}
	if allow, e := ResolveNotificationReview(flags, 1, Policy{Mandatory: Values{}}, "in-app", false); e == nil || allow {
		t.Fatal("uninitialized policy")
	}
	delete(flags, "notifications.mentions")
	if allow, e := ResolveNotificationReview(flags, 1, p, "in-app", false); e == nil || allow {
		t.Fatal("missing field defaulted")
	}
	flags = reviewFlags()
	p.Mandatory = Values{"notifications.sound": json.RawMessage("false")}
	if allow, e := ResolveNotificationReview(flags, 1, p, "sound", false); e != nil || allow {
		t.Fatal("mandatory disable bypass", e)
	}
	if _, e := PatchNotificationReviewValues(flags, Values{"notifications.sound": json.RawMessage("false")}, true, p); !errors.Is(e, ErrLockedField) {
		t.Fatal("locked patch accepted", e)
	}
	if _, e := PatchNotificationReviewValues(nil, flags, false, p); !errors.Is(e, ErrLockedField) {
		t.Fatal("initialized hidden locked allow", e)
	}
	p.Mandatory = Values{"notifications.push": json.RawMessage("true")}
	if _, e := ValidateNotificationReviewPolicy(p); !errors.Is(e, ErrPolicyField) {
		t.Fatal("force enable allowed", e)
	}
	p.Mandatory = Values{"notifications.dnd": json.RawMessage("false")}
	if _, e := ValidateNotificationReviewPolicy(p); e == nil {
		t.Fatal("competing DND policy allowed")
	}
}
