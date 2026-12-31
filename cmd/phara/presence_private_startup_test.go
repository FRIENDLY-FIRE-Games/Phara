package main

import (
	"context"
	"testing"
)

func TestPresencePrivateStartupRequiresReviewedRelease(t *testing.T) {
	if ordinaryPresencePrivateListenerApproved {
		t.Fatal("unreviewed private release enabled")
	}
	t.Setenv("PHARA_PRESENCE_PRIVATE_ENABLED", "0")
	stop, e := startOrdinaryPresencePrivate(context.Background(), nil, nil)
	if e != nil || stop == nil {
		t.Fatal("OFF not inert", e)
	}
	stop()
	t.Setenv("PHARA_PRESENCE_PRIVATE_ENABLED", "1")
	if stop, e = startOrdinaryPresencePrivate(context.Background(), nil, nil); e == nil || stop != nil {
		t.Fatal("unreviewed input/listener accepted")
	}
}

func TestPresenceMembersProviderHardOff(t *testing.T) {
	if ordinaryPresenceMembersProviderApproved {
		t.Fatal("unapproved group provider")
	}
	t.Setenv("PHARA_PRESENCE_PRIVATE_ENABLED", "0")
	t.Setenv("PHARA_PRESENCE_MEMBERS_PROVIDER_ENABLED", "1")
	if stop, e := startOrdinaryPresencePrivate(context.Background(), nil, nil); e == nil || stop != nil {
		t.Fatal("group provider accepted while OFF")
	}
}
