package main

import (
	"context"
	"phara/internal/messenger"
	"testing"
)

func TestPresenceDirectStartupRequiresReviewedRelease(t *testing.T) {
	if ordinaryPresenceDirectStartupApproved {
		t.Fatal("unreviewed private release enabled")
	}
	t.Setenv("PHARA_PRESENCE_DIRECT_ENABLED", "0")
	if e := configureOrdinaryPresenceDirect(context.Background(), &messenger.Server{}); e != nil {
		t.Fatal("OFF not inert", e)
	}
	t.Setenv("PHARA_PRESENCE_DIRECT_ENABLED", "1")
	if e := configureOrdinaryPresenceDirect(context.Background(), nil); e == nil {
		t.Fatal("unreviewed input/peer accepted")
	}
}

func TestPresenceMembersConsumerHardOff(t *testing.T) {
	if ordinaryPresenceMembersStartupApproved {
		t.Fatal("unapproved group consumer")
	}
	t.Setenv("PHARA_PRESENCE_DIRECT_ENABLED", "0")
	t.Setenv("PHARA_PRESENCE_MEMBERS_ENABLED", "1")
	if e := configureOrdinaryPresenceDirect(context.Background(), &messenger.Server{}); e == nil {
		t.Fatal("group consumer accepted while OFF")
	}
}
