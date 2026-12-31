package main

import (
	"context"
	"testing"
)

func TestPresencePrivateStartupRequiresReviewedRelease(t *testing.T) {
	if !ordinaryPresencePrivateListenerApproved || !ordinaryPresenceMembersProviderApproved || ordinaryMentionAudienceStartupApproved {
		t.Fatal("only scoped read release may be approved")
	}
	t.Setenv("PHARA_PRESENCE_PRIVATE_ENABLED", "0")
	t.Setenv("PHARA_PRESENCE_MEMBERS_PROVIDER_ENABLED", "0")
	t.Setenv("PHARA_PRESENCE_DIRECT_PROVIDER_ENABLED", "0")
	t.Setenv("PHARA_PRESENCE_AUDIENCE_PROVIDER_ENABLED", "0")
	stop, e := startOrdinaryPresencePrivate(context.Background(), nil, nil)
	if e != nil || stop == nil {
		t.Fatal("OFF not inert", e)
	}
	stop()
	t.Setenv("PHARA_PRESENCE_PRIVATE_ENABLED", "1")
	t.Setenv("PHARA_PRESENCE_DIRECT_PROVIDER_ENABLED", "1")
	t.Setenv("PHARA_PRESENCE_MEMBERS_PROVIDER_ENABLED", "1")
	t.Setenv("PHARA_PRESENCE_CONTROL_LISTEN_IP", "")
	t.Setenv("PHARA_PRESENCE_CONTROL_SUBNET", "")
	if stop, e = startOrdinaryPresencePrivate(context.Background(), nil, nil); e == nil || stop != nil {
		t.Fatal("missing current private config accepted")
	}
	t.Setenv("PHARA_PRESENCE_AUDIENCE_PROVIDER_ENABLED", "1")
	if stop, e = startOrdinaryPresencePrivate(context.Background(), nil, nil); e == nil || stop != nil {
		t.Fatal("unapproved audience provider accepted")
	}
}

func TestPresenceMembersProviderRequiresDirect(t *testing.T) {
	t.Setenv("PHARA_PRESENCE_PRIVATE_ENABLED", "0")
	t.Setenv("PHARA_PRESENCE_DIRECT_PROVIDER_ENABLED", "0")
	t.Setenv("PHARA_PRESENCE_MEMBERS_PROVIDER_ENABLED", "1")
	if stop, e := startOrdinaryPresencePrivate(context.Background(), nil, nil); e == nil || stop != nil {
		t.Fatal("group provider accepted while OFF")
	}
	t.Setenv("PHARA_PRESENCE_PRIVATE_ENABLED", "1")
	if stop, e := startOrdinaryPresencePrivate(context.Background(), nil, nil); e == nil || stop != nil {
		t.Fatal("group provider accepted without direct")
	}
}
