package presence

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"phara/internal/platform"
)

func fixture(t *testing.T) (*State, Binding, time.Time) {
	t.Helper()
	b := Binding{platform.RandomID(), platform.RandomID(), 13}
	now := time.Date(2026, 12, 30, 1, 0, 0, 0, time.UTC)
	s, e := New(b, DefaultSettings(), time.Time{})
	if e != nil {
		t.Fatal(e)
	}
	return s, b, now
}
func proof(b Binding, session string, epoch int64, now time.Time) HumanSession {
	return HumanSession{Binding: b, SessionID: session, Epoch: epoch, Human: true, CheckedAt: now, ValidUntil: now.Add(ProofLifetime)}
}
func register(t *testing.T, s *State, p HumanSession, now time.Time, activity bool) Lease {
	t.Helper()
	l, e := s.Register(now, p, platform.RandomID(), platform.RandomID(), activity)
	if e != nil {
		t.Fatal(e)
	}
	return l
}
func beat(t *testing.T, s *State, l Lease, now time.Time, seq int64, activity bool) Lease {
	t.Helper()
	x, e := s.Heartbeat(now, proof(s.Binding(), l.SessionID, l.Epoch, now), l.ID, l.ConnectionID, seq, activity)
	if e != nil {
		t.Fatal(e)
	}
	return x
}
func status(t *testing.T, s *State, now time.Time, want BaseStatus) {
	t.Helper()
	b := s.Binding()
	value, e := s.Project(now, Audience{b.Scope, b.Incarnation, b.AccountID, b.AccountID, Self, true}, nil)
	if e != nil || value.Status != want {
		t.Fatalf("status=%s expected %s err=%v", value.Status, want, e)
	}
}

func TestMultiDeviceAutomaticAwayAndPersistentVoluntaryChoice(t *testing.T) {
	s, b, start := fixture(t)
	sidA, sidB := platform.RandomID(), platform.RandomID()
	a := register(t, s, proof(b, sidA, 1, start), start, true)
	z := register(t, s, proof(b, sidB, 1, start), start, false)
	status(t, s, start, Online)
	for i := int64(1); i <= 20; i++ {
		now := start.Add(time.Duration(i) * RecommendedHeartbeat)
		a = beat(t, s, a, now, i, false)
		z = beat(t, s, z, now, i, false)
		if i < 20 {
			status(t, s, now, Online)
		} else {
			status(t, s, now, Away)
		}
	}
	now := start.Add(AwayAfter + time.Second)
	z = beat(t, s, z, now, 21, true)
	status(t, s, now, Online)
	// A disconnect does not synthesize activity; the recent action on the other
	// device is still valid account activity while another session is live.
	if e := s.Disconnect(now, z.ID, z.ConnectionID); e != nil {
		t.Fatal(e)
	}
	status(t, s, now, Online)
	before := s.Settings()
	away, e := s.SelectMode(now, proof(b, sidA, 1, now), before.Version, ManualAway)
	if e != nil || away.AvailabilityRevision != before.AvailabilityRevision {
		t.Fatal("manual away should not change DND policy", e)
	}
	now = now.Add(time.Second)
	a = beat(t, s, a, now, 21, true)
	status(t, s, now, Away)
	if e = s.Disconnect(now, a.ID, a.ConnectionID); e != nil {
		t.Fatal(e)
	}
	status(t, s, now, Offline)
	if s.Settings().Mode != ManualAway {
		t.Fatal("offline rewrote voluntary choice")
	}
	now = now.Add(time.Second)
	a = register(t, s, proof(b, platform.RandomID(), 1, now), now, true)
	status(t, s, now, Away)
	dnd, e := s.SelectMode(now, proof(b, a.SessionID, a.Epoch, now), away.Version, DoNotDisturb)
	if e != nil || dnd.AvailabilityRevision != away.AvailabilityRevision+1 {
		t.Fatal("DND availability revision mismatch", e)
	}
	status(t, s, now, DND)
	if e = s.Disconnect(now, a.ID, a.ConnectionID); e != nil {
		t.Fatal(e)
	}
	status(t, s, now, Offline)
	if s.Settings().Mode != DoNotDisturb {
		t.Fatal("offline erased DND")
	}
	now = now.Add(time.Second)
	a = register(t, s, proof(b, platform.RandomID(), 1, now), now, true)
	status(t, s, now, DND)
	if _, e = s.SelectMode(now, proof(b, a.SessionID, a.Epoch, now), away.Version, Available); !errors.Is(e, ErrConflict) {
		t.Fatal("stale CAS accepted", e)
	}
	online, e := s.SelectMode(now, proof(b, a.SessionID, a.Epoch, now), dnd.Version, Available)
	if e != nil || online.AvailabilityRevision != dnd.AvailabilityRevision+1 {
		t.Fatal("DND clear revision", e)
	}
	status(t, s, now, Online)
	if _, e = s.SelectMode(now, proof(b, a.SessionID, a.Epoch, now), online.Version, Mode("offline")); !errors.Is(e, ErrInvalid) {
		t.Fatal("offline selectable", e)
	}
}

func TestExplicitAvailableExitsAutomaticAwayWithoutDNDRevision(t *testing.T) {
	s, b, start := fixture(t)
	l := register(t, s, proof(b, platform.RandomID(), 1, start), start, false)
	status(t, s, start, Away)
	prior := s.Settings()
	next, e := s.SelectMode(start, proof(b, l.SessionID, 1, start), prior.Version, Available)
	if e != nil || next != prior {
		t.Fatal("explicit same available should not rewrite durable choice", e)
	}
	status(t, s, start, Online)
}

func TestStaleDuplicateReorderedRevokedAndExpiredLeasesCannotResurrect(t *testing.T) {
	s, b, start := fixture(t)
	sid := platform.RandomID()
	a := register(t, s, proof(b, sid, 1, start), start, true)
	z := register(t, s, proof(b, sid, 1, start), start, false)
	now := start.Add(time.Second)
	a = beat(t, s, a, now, 2, false)
	seen := s.LastConfirmedCheckpoint()
	for _, seq := range []int64{1, 2} {
		if _, e := s.Heartbeat(now.Add(time.Second), proof(b, sid, 1, now.Add(time.Second)), a.ID, a.ConnectionID, seq, true); !errors.Is(e, ErrConflict) {
			t.Fatal("duplicate/reordered activity renewed", e)
		}
	}
	if !s.LastConfirmedCheckpoint().Equal(seen) {
		t.Fatal("replay advanced last seen")
	}
	other := proof(b, platform.RandomID(), 1, now)
	if _, e := s.Heartbeat(now, other, a.ID, a.ConnectionID, 3, true); !errors.Is(e, ErrDenied) {
		t.Fatal("foreign session renewed", e)
	}
	// Authoritative newer current epoch independently prevents stale old lease
	// renewal and old proof registration even if revocation event is delayed.
	fresh := register(t, s, proof(b, sid, 2, now), now, false)
	if _, e := s.Heartbeat(now, proof(b, sid, 1, now), z.ID, z.ConnectionID, 1, true); !errors.Is(e, ErrDenied) {
		t.Fatal("old epoch renewed", e)
	}
	if _, e := s.Register(now, proof(b, sid, 1, now), platform.RandomID(), platform.RandomID(), true); !errors.Is(e, ErrDenied) {
		t.Fatal("old epoch registered", e)
	}
	if e := s.Revoke(now, b, sid, 1); e != nil {
		t.Fatal(e)
	}
	status(t, s, now, Online) // delayed old revoke leaves current epoch.
	if e := s.Revoke(now, b, sid, 2); e != nil {
		t.Fatal(e)
	}
	status(t, s, now, Offline)
	if _, e := s.Heartbeat(now, proof(b, sid, 2, now), fresh.ID, fresh.ConnectionID, 1, true); !errors.Is(e, ErrDenied) {
		t.Fatal("revoked heartbeat revived", e)
	}
	// Another live device expires at the exact TTL; last seen is confirmed time,
	// not expiry wall clock or late unvalidated activity.
	l := register(t, s, proof(b, platform.RandomID(), 1, now), now, false)
	at := l.Until
	status(t, s, at, Offline)
	if _, e := s.Heartbeat(at, proof(b, l.SessionID, 1, at), l.ID, l.ConnectionID, 1, true); !errors.Is(e, ErrDenied) {
		t.Fatal("expired old connection revived", e)
	}
	if !s.LastConfirmedCheckpoint().Equal(now) {
		t.Fatal("expiry invented last seen")
	}
}

func TestBoundedLeaseAndRevocationOverflowFailClosed(t *testing.T) {
	s, b, now := fixture(t)
	for i := 0; i < MaxLiveLeases; i++ {
		register(t, s, proof(b, platform.RandomID(), 1, now), now, false)
	}
	if _, e := s.Register(now, proof(b, platform.RandomID(), 1, now), platform.RandomID(), platform.RandomID(), true); !errors.Is(e, ErrCapacity) {
		t.Fatal("unbounded leases", e)
	}
	for i := 0; i <= MaxRevocations; i++ {
		if e := s.Revoke(now, b, platform.RandomID(), 1); e != nil {
			t.Fatal(e)
		}
	}
	status(t, s, now, Offline)
	if _, e := s.Register(now, proof(b, platform.RandomID(), 1, now), platform.RandomID(), platform.RandomID(), true); !errors.Is(e, ErrDenied) {
		t.Fatal("revocation overflow should seal admission", e)
	}
	now = now.Add(ProofLifetime)
	register(t, s, proof(b, platform.RandomID(), 1, now), now, true)
	status(t, s, now, Online)
}

func TestCatalogIndependentLabelAndAuthorizedOnlyDMTime(t *testing.T) {
	s, b, now := fixture(t)
	l := register(t, s, proof(b, platform.RandomID(), 1, now), now, true)
	catalog, e := NewCatalog(b.Scope, b.Incarnation)
	if e != nil {
		t.Fatal(e)
	}
	id := platform.RandomID()
	emojiOK := func(v string) bool { return v == "🟢" }
	adminBinding := b
	adminBinding.AccountID = 99
	administrator := ServerAdmin{Session: proof(adminBinding, platform.RandomID(), 1, now), ServerAdmin: true, MFA: true}
	member := ServerAdmin{Session: proof(b, l.SessionID, 1, now)}
	if _, e = catalog.Upsert(now, member, 1, 0, id, "Working", "🟢", true, emojiOK); !errors.Is(e, ErrDenied) {
		t.Fatal("member wrote catalog", e)
	}
	template, e := catalog.Upsert(now, administrator, 1, 0, id, "Working", "🟢", true, emojiOK)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.SelectLabel(now, administrator.Session, 1, id, catalog); !errors.Is(e, ErrDenied) {
		t.Fatal("admin assigned other user's label", e)
	}
	sel, e := s.SelectLabel(now, proof(b, l.SessionID, 1, now), 1, id, catalog)
	if e != nil || sel.AvailabilityRevision != 1 {
		t.Fatal("label changed DND policy", e)
	}
	if _, e = s.SelectLabel(now, proof(b, l.SessionID, 1, now), sel.Version, platform.RandomID(), catalog); !errors.Is(e, ErrInvalid) {
		t.Fatal("arbitrary user label accepted", e)
	}
	if e = s.Disconnect(now, l.ID, l.ConnectionID); e != nil {
		t.Fatal(e)
	}
	now = now.Add(time.Second)
	person := Audience{b.Scope, b.Incarnation, 99, b.AccountID, VisiblePerson, true}
	v, e := s.Project(now, person, catalog)
	if e != nil || v.Status != Offline || v.Label == nil || v.Label.Name != "Working" || v.LastConfirmedOnline != nil {
		t.Fatal("visible person leaked last seen or lost offline label", e)
	}
	raw, _ := json.Marshal(v)
	if strings.Contains(string(raw), "lastConfirmedOnline") || strings.Contains(string(raw), l.SessionID) || strings.Contains(string(raw), l.ConnectionID) {
		t.Fatal("public projection leaked private telemetry")
	}
	dm := person
	dm.Surface = DirectMessageHeader
	v, e = s.Project(now, dm, catalog)
	if e != nil || v.LastConfirmedOnline == nil || !v.LastConfirmedOnline.Equal(l.LastConfirmed) {
		t.Fatal("authorized DM missing exact confirmed time", e)
	}
	dm.Authorized = false
	if _, e = s.Project(now, dm, catalog); !errors.Is(e, ErrDenied) {
		t.Fatal("unauthorized DM exposed", e)
	}
	person.Scope = platform.RandomID()
	if _, e = s.Project(now, person, catalog); !errors.Is(e, ErrDenied) {
		t.Fatal("foreign scope exposed", e)
	}
	person.Scope = b.Scope
	administrator.Session = proof(adminBinding, administrator.Session.SessionID, 1, now)
	if _, e = catalog.Upsert(now, administrator, 1, template.Version, id, "Working", "🟢", false, emojiOK); !errors.Is(e, ErrConflict) {
		t.Fatal("stale catalog CAS", e)
	}
	if _, e = catalog.Upsert(now, administrator, catalog.Version(), template.Version, id, "Working", "🟢", false, emojiOK); e != nil {
		t.Fatal(e)
	}
	v, e = s.Project(now, person, catalog)
	if e != nil || v.Label != nil || s.Settings().LabelID != id {
		t.Fatal("disabled label leaked or destroyed user choice", e)
	}
}

func TestRecoveryInvalidatesOldIncarnationAndUnknownCheckpoint(t *testing.T) {
	s, b, now := fixture(t)
	p := proof(b, platform.RandomID(), 1, now)
	l := register(t, s, p, now, true)
	selected, e := s.SelectMode(now, p, 1, DoNotDisturb)
	if e != nil {
		t.Fatal(e)
	}
	next := b
	next.Incarnation = platform.RandomID()
	restored, e := s.RestoreUnknown(next, time.Time{})
	if e != nil {
		t.Fatal(e)
	}
	if restored.Settings() != selected {
		t.Fatal("recovery altered voluntary setting")
	}
	status(t, restored, now, Offline)
	if _, e = restored.Heartbeat(now, p, l.ID, l.ConnectionID, 1, true); !errors.Is(e, ErrDenied) {
		t.Fatal("old incarnation heartbeat accepted", e)
	}
	if _, e = restored.Register(now, p, platform.RandomID(), platform.RandomID(), true); !errors.Is(e, ErrDenied) {
		t.Fatal("old incarnation registration accepted", e)
	}
	v, e := restored.Project(now, Audience{b.Scope, next.Incarnation, 99, b.AccountID, DirectMessageHeader, true}, nil)
	if e != nil || v.LastConfirmedOnline != nil {
		t.Fatal("unknown recovery fabricated last seen", e)
	}
}

func TestEffectiveDNDAndQuietUnionNeverGrantsExistingDeniedOrUnknown(t *testing.T) {
	for _, mode := range []Mode{Available, ManualAway, DoNotDisturb} {
		for _, known := range []bool{false, true} {
			for _, quiet := range []Decision{Unknown, Allow, Deny} {
				for _, access := range []Decision{Unknown, Allow, Deny} {
					for _, existing := range []Decision{Unknown, Allow, Deny} {
						in := EffectiveInput{Mode: mode, ModeKnown: known, Quiet: quiet, Access: access, ExistingNotification: existing, ExistingRing: existing}
						want := known && mode != DoNotDisturb && quiet == Allow && access == Allow && existing == Allow
						for _, kind := range []OptionalKind{OptionalNotification, IncomingCall} {
							if PermitsOptional(kind, in) != want {
								t.Fatal("optional union weakened existing restriction", in, kind)
							}
						}
					}
				}
			}
		}
	}
	in := EffectiveInput{Mode: Available, ModeKnown: true, Quiet: Allow, Access: Allow, ExistingNotification: Allow, ExistingRing: Deny}
	if !PermitsOptional(OptionalNotification, in) || PermitsOptional(IncomingCall, in) {
		t.Fatal("operation-specific existing prefs lost")
	}
	if PermitsOptional(OptionalKind(99), in) {
		t.Fatal("unknown action granted")
	}
}

func TestExpiredProofOldIncarnationAudienceAndAdminRejected(t *testing.T) {
	s, b, now := fixture(t)
	p := proof(b, platform.RandomID(), 1, now)
	p.CheckedAt = now.Add(-ProofFreshness)
	if _, e := s.Register(now, p, platform.RandomID(), platform.RandomID(), true); !errors.Is(e, ErrDenied) {
		t.Fatal("stale authentication proof accepted", e)
	}
	p = proof(b, platform.RandomID(), 1, now)
	p.Human = false
	if _, e := s.Register(now, p, platform.RandomID(), platform.RandomID(), true); !errors.Is(e, ErrDenied) {
		t.Fatal("service account presence accepted", e)
	}
	c, e := NewCatalog(b.Scope, b.Incarnation)
	if e != nil {
		t.Fatal(e)
	}
	old := b
	old.Incarnation = platform.RandomID()
	old.AccountID = 99
	administrator := ServerAdmin{Session: proof(old, platform.RandomID(), 1, now), ServerAdmin: true, MFA: true}
	if _, e = c.Upsert(now, administrator, 1, 0, platform.RandomID(), "Working", "🟢", true, func(string) bool { return true }); !errors.Is(e, ErrDenied) {
		t.Fatal("old incarnation admin accepted", e)
	}
	if _, e = s.Project(now, Audience{b.Scope, old.Incarnation, 99, b.AccountID, DirectMessageHeader, true}, c); !errors.Is(e, ErrDenied) {
		t.Fatal("old incarnation viewer exposed", e)
	}
}
