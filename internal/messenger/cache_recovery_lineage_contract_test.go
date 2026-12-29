package messenger

import (
	"errors"
	"testing"

	"phara/internal/platform"
)

// Review-only model of an independently trusted, durably non-rollback
// recovery authority. The model is NOT an implementation of that authority:
// no storage, route, database schema, lease, or recovery integration exists.
var errRecoveryFence = errors.New("cache recovery fence unavailable")

const (
	recoveryPending = "pending"
	recoveryActive  = "active"
)

type recoveryAnchorDraft struct {
	Scope            string
	Generation       int64
	Phase            string
	WorkspaceLineage string
	MessengerLineage string
}

// Fixed service-specific echoes, not interchangeable with serverScope or
// permission/context epochs. A full permitted DB restore must rebind both.
type recoveryBindingDraft struct {
	Scope      string
	Generation int64
	Service    string
	Lineage    string
}

func (a recoveryAnchorDraft) valid() bool {
	return platform.ValidID(a.Scope) && a.Generation > 0 && a.Generation <= maxSafeSequence &&
		(a.Phase == recoveryPending || a.Phase == recoveryActive) && platform.ValidID(a.WorkspaceLineage) && platform.ValidID(a.MessengerLineage) &&
		a.WorkspaceLineage != a.MessengerLineage && a.Scope != a.WorkspaceLineage && a.Scope != a.MessengerLineage
}
func (a recoveryAnchorDraft) binding(service string) (recoveryBindingDraft, error) {
	if !a.valid() {
		return recoveryBindingDraft{}, errRecoveryFence
	}
	b := recoveryBindingDraft{Scope: a.Scope, Generation: a.Generation, Service: service}
	switch service {
	case "workspace":
		b.Lineage = a.WorkspaceLineage
	case "messenger":
		b.Lineage = a.MessengerLineage
	default:
		return recoveryBindingDraft{}, errRecoveryFence
	}
	return b, nil
}
func boundRecoveryDraft(a recoveryAnchorDraft, workspace, messenger recoveryBindingDraft) bool {
	w, e := a.binding("workspace")
	if e != nil {
		return false
	}
	m, e := a.binding("messenger")
	return e == nil && w == workspace && m == messenger
}

// Pure comparison of independently observed anchor reads/DB bindings only.
// Even true is NOT an access grant; the actual current identity, membership,
// object, digest, session, expiry and host checks must independently pass.
func sameActiveRecoveryDraft(before, after recoveryAnchorDraft, workspace, messenger recoveryBindingDraft) bool {
	return before == after && before.Phase == recoveryActive && boundRecoveryDraft(before, workspace, messenger)
}

// These transitions model external compare-and-swap only. A real trusted
// coordinator must durably commit pending before any destructive/recovery
// work, refuse old writers, and externally gate routes until completion.
type recoveryAuthorityModel struct{ current recoveryAnchorDraft }

func (a *recoveryAuthorityModel) begin(expected recoveryAnchorDraft) (recoveryAnchorDraft, error) {
	if !expected.valid() || a.current != expected || expected.Generation >= maxSafeSequence {
		return recoveryAnchorDraft{}, errRecoveryFence
	}
	next := recoveryAnchorDraft{Scope: expected.Scope, Generation: expected.Generation + 1, Phase: recoveryPending, WorkspaceLineage: platform.RandomID(), MessengerLineage: platform.RandomID()}
	if !next.valid() || next.WorkspaceLineage == expected.WorkspaceLineage || next.WorkspaceLineage == expected.MessengerLineage || next.MessengerLineage == expected.WorkspaceLineage || next.MessengerLineage == expected.MessengerLineage {
		return recoveryAnchorDraft{}, errRecoveryFence
	}
	a.current = next
	return next, nil
}

// Only a privileged recovery completion process that actually verified both
// restored target bindings and all operational recovery gates may call this
// transition. This pure fixture cannot verify such operational prerequisites.
func (a *recoveryAuthorityModel) complete(expected recoveryAnchorDraft, workspace, messenger recoveryBindingDraft) (recoveryAnchorDraft, error) {
	if expected != a.current || expected.Phase != recoveryPending || !boundRecoveryDraft(expected, workspace, messenger) {
		return recoveryAnchorDraft{}, errRecoveryFence
	}
	expected.Phase = recoveryActive
	a.current = expected
	return expected, nil
}

func TestCacheRecoveryFenceDraft(t *testing.T) {
	initial := recoveryAnchorDraft{platform.RandomID(), 1, recoveryActive, platform.RandomID(), platform.RandomID()}
	authority := recoveryAuthorityModel{current: initial}
	w, _ := initial.binding("workspace")
	m, _ := initial.binding("messenger")
	if !sameActiveRecoveryDraft(initial, initial, w, m) {
		t.Fatal("valid matching fence rejected")
	}
	// New process reads the independent authority, not a local random lineage.
	restartRead := func() recoveryAnchorDraft { return authority.current }
	if !sameActiveRecoveryDraft(restartRead(), restartRead(), w, m) {
		t.Fatal("ordinary restart changed valid fence")
	}
	next, e := authority.begin(initial)
	if e != nil {
		t.Fatal(e)
	}
	nw, _ := next.binding("workspace")
	nm, _ := next.binding("messenger")
	if sameActiveRecoveryDraft(initial, next, w, m) || sameActiveRecoveryDraft(next, next, nw, nm) {
		t.Fatal("pending or in-flight old generation permitted")
	}
	if _, e = authority.complete(next, nw, m); e == nil {
		t.Fatal("partial recovery completed")
	}
	if _, e = authority.complete(next, w, nm); e == nil {
		t.Fatal("identity rollback not fenced")
	}
	if _, e = authority.begin(initial); e == nil {
		t.Fatal("stale initiating operator won compare-and-swap")
	}
	// Crash/restart after writing one DB cannot make the authority active.
	if restartRead() != next || sameActiveRecoveryDraft(restartRead(), restartRead(), nw, m) {
		t.Fatal("pending state lost after simulated process restart")
	}
	// A new recovery attempt must supersede pending with another fresh stamp;
	// never resume clients with the obsolete generation or bindings.
	newer, e := authority.begin(next)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = authority.complete(next, nw, nm); e == nil {
		t.Fatal("obsolete completion won compare-and-swap")
	}
	ww, _ := newer.binding("workspace")
	mm, _ := newer.binding("messenger")
	ready, e := authority.complete(newer, ww, mm)
	if e != nil {
		t.Fatal(e)
	}
	if !sameActiveRecoveryDraft(restartRead(), restartRead(), ww, mm) {
		t.Fatal("completed binding unavailable")
	}
	for _, pair := range [][2]recoveryBindingDraft{{w, m}, {ww, m}, {w, mm}, {mm, ww}, {nw, nm}} {
		if sameActiveRecoveryDraft(ready, ready, pair[0], pair[1]) {
			t.Fatal("old/partial/swapped database binding admitted")
		}
	}
	// Stale DB or a mixed read observed at any point denies the fence, even
	// when the message version and all current ACL fields happen to match.
	if sameActiveRecoveryDraft(initial, ready, ww, mm) || sameActiveRecoveryDraft(ready, initial, w, m) {
		t.Fatal("old anchor accepted across rotation")
	}
	for _, bad := range []recoveryAnchorDraft{{}, {Scope: "../", Generation: 1, Phase: recoveryActive, WorkspaceLineage: ww.Lineage, MessengerLineage: mm.Lineage}, {Scope: ready.Scope, Generation: ready.Generation, Phase: "unknown", WorkspaceLineage: ww.Lineage, MessengerLineage: mm.Lineage}, {Scope: ready.Scope, Generation: ready.Generation, Phase: recoveryActive, WorkspaceLineage: ww.Lineage, MessengerLineage: ww.Lineage}} {
		if sameActiveRecoveryDraft(bad, bad, ww, mm) {
			t.Fatal("unavailable/malformed external anchor accepted")
		}
	}
	badDB := mm
	badDB.Scope = platform.RandomID()
	if sameActiveRecoveryDraft(ready, ready, ww, badDB) {
		t.Fatal("foreign server binding accepted")
	}
	exhausted := recoveryAuthorityModel{current: ready}
	exhausted.current.Generation = maxSafeSequence
	if _, e = exhausted.begin(exhausted.current); e == nil {
		t.Fatal("generation wrapped")
	}
	// Known hard boundary: an old database restored without its required
	// begin/rotation can contain the very same binding. Likewise rolling back
	// the external authority itself defeats a comparison. The protocol is a
	// sanctioned recovery fence, NOT a detector of those bypasses.
	if !sameActiveRecoveryDraft(ready, ready, ww, mm) {
		t.Fatal("proof-model changed")
	}
}
