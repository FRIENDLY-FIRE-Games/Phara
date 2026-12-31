package auth

import (
	"context"
	"errors"
	"phara/internal/platform"
	"phara/internal/presence"
	"testing"
	"time"
)

func TestEffectiveRingOwnerDenyAndBoundary(t *testing.T) {
	for _, c := range []struct {
		m       presence.Mode
		q, want bool
	}{{presence.Available, false, true}, {presence.ManualAway, false, true}, {presence.DoNotDisturb, false, false}, {presence.Available, true, false}, {"", false, false}} {
		if effectiveRingOwnerAllows(c.m, c.q) != c.want {
			t.Fatal("wrong owner deny union")
		}
	}
	q := draftQuietSchedule{Enabled: true, Zone: "UTC", Start: 1320, End: 480}
	for _, c := range []struct {
		at   time.Time
		want bool
	}{{time.Date(2026, 1, 1, 21, 59, 58, 0, time.UTC), false}, {time.Date(2026, 1, 1, 21, 59, 59, 500000000, time.UTC), true}, {time.Date(2026, 1, 1, 22, 0, 0, 0, time.UTC), true}, {time.Date(2026, 1, 2, 8, 0, 0, 0, time.UTC), false}} {
		got, e := effectiveRingQuietWindow(q, c.at)
		if e != nil || got != c.want {
			t.Fatalf("boundary %v %v", got, e)
		}
	}
	if _, ok, e := (&Service{}).decideEffectiveRingPermit(context.Background(), platform.QuietPermitRequest{}, platform.Capability{}); ok || !errors.Is(e, errEffectiveFence) {
		t.Fatal("ordinary off admitted")
	}
}
