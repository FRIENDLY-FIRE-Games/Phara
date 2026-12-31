package quietdelivery

import (
	"phara/internal/platform"
	"testing"
	"time"
)

func TestGenerationFenceAndExactAckProgress(t *testing.T) {
	for _, x := range []struct {
		current, incoming int64
		phase             string
		want              generationDisposition
	}{
		{0, 1, "open", fenceNext}, {7, 8, "open", fenceNext}, {7, 8, "pending", fenceNext}, {7, 8, "unknown", fenceUnknown}, {7, 9, "open", fenceUnknown}, {7, 6, "open", fenceStale}, {7, 7, "pending", fenceConflict}, {7, 0, "open", fenceConflict}, {-1, 1, "open", fenceConflict},
	} {
		if got := classifyGeneration(x.current, x.incoming, x.phase); got != x.want {
			t.Fatal("generation disposition", x, got)
		}
	}
	if complete, e := ackProgress(3, 0, 3, 1); e != nil || complete {
		t.Fatal("partial ack")
	}
	if complete, e := ackProgress(3, 2, 3, 3); e != nil || !complete {
		t.Fatal("all exact ack")
	}
	for _, v := range [][4]int{{0, 0, 0, 0}, {3, 0, 3, 0}, {3, 0, 3, 2}, {3, 2, 2, 3}, {3, 3, 3, 3}, {321, 320, 321, 321}} {
		if _, e := ackProgress(v[0], v[1], v[2], v[3]); e == nil {
			t.Fatal("invalid ACK progress", v)
		}
	}
}
func TestRecipientSnapshotAndLeaseBinding(t *testing.T) {
	now := time.Now().UTC()
	ctx := FenceContext{platform.RandomID(), platform.RandomID()}
	b := ReceiverLease{ConnectionID: platform.RandomID(), InstanceID: platform.RandomID(), LeaseID: platform.RandomID(), RecipientID: 8, SessionID: platform.RandomID(), SessionEpoch: 3, Versions: FenceVersions{5, 2}}
	cap := platform.Capability{Version: 1, Issuer: "identity", Audience: "messenger", ServerScope: ctx.Scope, Subject: b.RecipientID, SessionID: b.SessionID, SessionEpoch: b.SessionEpoch, ExpiresAt: now.Add(20 * time.Second).Unix(), Permissions: []string{"messenger:access"}}
	snapshot := OwnerFenceSnapshot{Context: ctx, RecipientID: b.RecipientID, SessionID: b.SessionID, SessionEpoch: b.SessionEpoch, Versions: b.Versions, ObservedAt: now.Add(-100 * time.Millisecond)}
	if !b.valid() || !snapshot.matches(ctx, b, now) || !capMatches(cap, ctx.Scope, b, now) {
		t.Fatal("valid current bound lease rejected")
	}
	for _, change := range []func(*OwnerFenceSnapshot){
		func(s *OwnerFenceSnapshot) { s.Context.Incarnation = platform.RandomID() },
		func(s *OwnerFenceSnapshot) { s.Context.Scope = platform.RandomID() },
		func(s *OwnerFenceSnapshot) { s.RecipientID++ },
		func(s *OwnerFenceSnapshot) { s.SessionID = platform.RandomID() },
		func(s *OwnerFenceSnapshot) { s.SessionEpoch++ },
		func(s *OwnerFenceSnapshot) { s.Versions.Global++ },
		func(s *OwnerFenceSnapshot) { s.Versions.Own++ },
		func(s *OwnerFenceSnapshot) { s.ObservedAt = now.Add(-time.Second) },
		func(s *OwnerFenceSnapshot) { s.ObservedAt = now.Add(time.Nanosecond) },
	} {
		bad := snapshot
		change(&bad)
		if bad.matches(ctx, b, now) {
			t.Fatal("foreign/stale owner projection accepted")
		}
	}
	stale := cap
	stale.SessionEpoch--
	if capMatches(stale, ctx.Scope, b, now) {
		t.Fatal("stale cap accepted")
	}
	stale = cap
	stale.ExpiresAt = now.Unix()
	if capMatches(stale, ctx.Scope, b, now) {
		t.Fatal("expired cap accepted")
	}
	foreign := b
	foreign.ConnectionID = ""
	if foreign.valid() {
		t.Fatal("missing connection binding accepted")
	}
}

func TestFreshSnapshotCannotBlessOldConsumedPermit(t *testing.T) {
	now := time.Now().UTC()
	ctx := FenceContext{platform.RandomID(), platform.RandomID()}
	b := ReceiverLease{ConnectionID: platform.RandomID(), InstanceID: platform.RandomID(), LeaseID: platform.RandomID(), RecipientID: 8, SessionID: platform.RandomID(), SessionEpoch: 3, Versions: FenceVersions{5, 2}}
	p := ConsumedPermitFence{Context: ctx, DispatchID: platform.RandomID(), RecipientID: b.RecipientID, SessionID: b.SessionID, SessionEpoch: b.SessionEpoch, Versions: b.Versions, AuthorizedAt: now.Add(-100 * time.Millisecond)}
	if !p.matches(ctx, b, now) {
		t.Fatal("current consumed permit binding rejected")
	}
	for _, change := range []func(*ConsumedPermitFence){
		func(p *ConsumedPermitFence) { p.Context.Incarnation = platform.RandomID() },
		func(p *ConsumedPermitFence) { p.RecipientID++ },
		func(p *ConsumedPermitFence) { p.SessionEpoch-- },
		func(p *ConsumedPermitFence) { p.Versions.Global-- },
		func(p *ConsumedPermitFence) { p.Versions.Own-- },
		func(p *ConsumedPermitFence) { p.AuthorizedAt = now.Add(-time.Second) },
		func(p *ConsumedPermitFence) { p.DispatchID = "" },
	} {
		old := p
		change(&old)
		if old.matches(ctx, b, now) {
			t.Fatal("old/foreign consumed permit survived current lease")
		}
	}
}
