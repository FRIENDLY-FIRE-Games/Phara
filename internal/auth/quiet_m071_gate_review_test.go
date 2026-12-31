package auth

import (
	"context"
	"testing"
)

func TestM071EffectiveQuietPrivateGateRemainsInert(t *testing.T) {
	if reviewedPresenceOwnerSchema != 0 || reviewedPresenceOwnerManifest != "" || reviewedPresenceOwnerLifecycle {
		t.Fatal("unapproved owner release pin")
	}
	s := &Service{}
	if got, e := s.newOwnerPresenceProductionReview(context.Background(), ownerPresenceProductionConfig{}); e != nil || got != nil {
		t.Fatal("default off not inert")
	}
	if got, e := s.newOwnerPresenceProductionReview(context.Background(), ownerPresenceProductionConfig{Enabled: true, SchemaVersion: 71, PrivateHost: "app:8443"}); e == nil || got != nil {
		t.Fatal("current M071 admitted future owner authority")
	}
	if srv, e := s.PrepareOrdinaryPresencePrivateServer(context.Background(), OrdinaryPresencePrivateConfig{effective: &ownerPresenceProductionReview{service: s}}); e == nil || srv != nil {
		t.Fatal("unapproved private ring route mounted")
	}
	if s.effectiveFenceReview != nil {
		t.Fatal("ordinary service acquired policy authority")
	}
}
