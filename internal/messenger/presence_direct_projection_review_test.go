package messenger

import (
	"phara/internal/presence"
	"testing"
)

func TestHerePresenceReviewNeverAllowsUnknownOfflineOrDND(t *testing.T) {
	in := presence.EffectiveInput{Mode: presence.Available, ModeKnown: true, Quiet: presence.Allow, Access: presence.Allow, ExistingNotification: presence.Allow}
	if !herePresenceReviewPermits(true, presence.Online, in) {
		t.Fatal("known online permitted account denied")
	}
	if herePresenceReviewPermits(false, presence.Online, in) {
		t.Fatal("unknown grants")
	}
	for _, state := range []presence.BaseStatus{presence.Offline, presence.Away, presence.DND, ""} {
		if herePresenceReviewPermits(true, state, in) {
			t.Fatalf("non-online state %s grants", state)
		}
	}
	in.Mode = presence.DoNotDisturb
	if herePresenceReviewPermits(true, presence.Online, in) {
		t.Fatal("DND grants even if inconsistent status")
	}
	in.Mode = presence.ManualAway
	if herePresenceReviewPermits(true, presence.Online, in) {
		t.Fatal("inconsistent away/online grants")
	}
	in.Mode = presence.Available
	in.Quiet = presence.Unknown
	if herePresenceReviewPermits(true, presence.Online, in) {
		t.Fatal("unknown quiet grants")
	}
	in.Quiet = presence.Allow
	in.ExistingNotification = presence.Deny
	if herePresenceReviewPermits(true, presence.Online, in) {
		t.Fatal("existing deny grants")
	}
}
