package auth

import (
	"phara/internal/presence"
	"strings"
	"testing"
)

func TestPresenceConnectionReviewExactNoClientStatusTimeOrDevice(t *testing.T) {
	handle := strings.Repeat("A", 43)
	if _, e := parsePresenceConnectionReview(presenceConnectReviewRoute, []byte(`{}`)); e != nil {
		t.Fatal(e)
	}
	raw := `{"handle":"` + handle + `","sequence":1,"activity":true}`
	v, e := parsePresenceConnectionReview(presenceHeartbeatReviewRoute, []byte(raw))
	if e != nil || v.Sequence != 1 || !v.Activity {
		t.Fatal(e)
	}
	bad := []string{`{"handle":"` + handle + `","sequence":1,"activity":true,"status":"online"}`, `{"handle":"` + handle + `","sequence":1,"activity":true,"timestamp":123}`, `{"handle":"` + handle + `","sequence":1,"activity":true,"deviceId":"x"}`, `{"handle":"` + handle + `","sequence":0,"activity":true}`, `{"handle":"` + handle + `","sequence":1,"activity":null}`, `{"handle":"` + handle + `","sequence":1,"activity":false,"activity":true}`}
	for _, raw := range bad {
		if _, e = parsePresenceConnectionReview(presenceHeartbeatReviewRoute, []byte(raw)); e != presence.ErrInvalid {
			t.Fatal("bad input accepted", e)
		}
	}
	if _, e = parsePresenceConnectionReview(presenceConnectReviewRoute, []byte(`{"activity":true}`)); e != presence.ErrInvalid {
		t.Fatal("connect asserted interaction")
	}
	if _, e = parsePresenceConnectionReview(presenceCloseReviewRoute, []byte(`{"handle":"`+handle+`","sequence":1}`)); e != presence.ErrInvalid {
		t.Fatal("close accepts activity metadata")
	}
}
