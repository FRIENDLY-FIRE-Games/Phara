package main

import (
	"context"
	"phara/internal/messenger"
	"testing"
)

func TestPresenceDirectStartupRequiresReviewedRelease(t *testing.T) {
	if !ordinaryPresenceDirectStartupApproved || !ordinaryPresenceMembersStartupApproved {
		t.Fatal("reviewed scoped read approval missing")
	}
	t.Setenv("PHARA_PRESENCE_DIRECT_ENABLED", "0")
	t.Setenv("PHARA_PRESENCE_MEMBERS_ENABLED", "0")
	if e := configureOrdinaryPresenceDirect(context.Background(), &messenger.Server{}); e != nil {
		t.Fatal("OFF not inert", e)
	}
	t.Setenv("PHARA_PRESENCE_DIRECT_ENABLED", "1")
	t.Setenv("PHARA_PRESENCE_MEMBERS_ENABLED", "1")
	t.Setenv("PHARA_PRESENCE_CONTROL_INCARNATION", "")
	if e := configureOrdinaryPresenceDirect(context.Background(), &messenger.Server{}); e == nil {
		t.Fatal("missing current incarnation accepted")
	}
}

func TestPresenceMembersConsumerRequiresDirect(t *testing.T) {
	t.Setenv("PHARA_PRESENCE_DIRECT_ENABLED", "0")
	t.Setenv("PHARA_PRESENCE_MEMBERS_ENABLED", "1")
	if e := configureOrdinaryPresenceDirect(context.Background(), &messenger.Server{}); e == nil {
		t.Fatal("group consumer accepted while OFF")
	}
}
