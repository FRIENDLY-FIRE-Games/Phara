package auth

import (
	"phara/internal/presence"
	"testing"
	"time"
)

func TestOrdinaryObservedPresenceUnknownAndCurrentBoundLease(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		mode                   presence.Mode
		bound, unbound, active bool
		checkpoint             *time.Time
		want                   presence.BaseStatus
	}{{presence.Available, true, false, true, &now, presence.Online}, {presence.Available, true, false, false, &now, presence.Away}, {presence.ManualAway, true, false, true, &now, presence.Away}, {presence.Available, false, false, false, &now, presence.Offline}, {presence.Available, false, false, false, nil, ""}, {presence.Available, true, true, true, &now, ""}, {presence.Available, false, true, false, &now, ""}, {presence.DoNotDisturb, true, false, true, &now, presence.DND}, {presence.DoNotDisturb, true, false, false, &now, presence.DND}, {presence.DoNotDisturb, false, false, false, &now, presence.Offline}, {presence.DoNotDisturb, false, false, false, nil, ""}} {
		if got := ordinaryObservedPresence(tc.mode, tc.bound, tc.unbound, tc.active, tc.checkpoint); got != tc.want {
			t.Fatalf("got %q want %q", got, tc.want)
		}
	}
}
