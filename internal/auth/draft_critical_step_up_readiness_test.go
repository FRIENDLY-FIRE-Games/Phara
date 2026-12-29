package auth

// TEST-ONLY readiness checks for an immutable action envelope. This file
// cannot authenticate credentials, issue a challenge/grant, consume a proof,
// modify a policy or be registered in a production HTTP mux. Structural
// matching is expressly NOT authorization, even when every check succeeds.
import (
	"crypto/sha256"
	"encoding/json"
	"testing"
	"time"
)

const draftMandatoryQuietPurpose = "phara.settings.quiet-hours.mandatory.v1"
const draftCriticalStepUpTTL = 2 * time.Minute

type draftCriticalAuthority struct {
	// Trusted server-side values ONLY. The session binding is an internal
	// opaque digest of the normal authenticated session, never sent to client.
	Server                        [16]byte
	Actor                         int64
	Session                       [32]byte
	ActiveHuman, GlobalAdmin, MFA bool
}

type draftMandatoryQuietIntent struct {
	ExpectedVersion   int64              `json:"expectedVersion"`
	ExpectedMandatory bool               `json:"expectedMandatory"`
	Mandatory         bool               `json:"mandatory"`
	Schedule          draftQuietSchedule `json:"schedule"`
}

func draftMandatoryQuietDigest(intent draftMandatoryQuietIntent) ([32]byte, bool) {
	// Ordinary nonmandatory defaults have their own distinct endpoint. The
	// critical action may change or relax an existing mandatory policy only.
	if intent.ExpectedVersion <= 0 || (!intent.ExpectedMandatory && !intent.Mandatory) || !intent.Schedule.valid() {
		return [32]byte{}, false
	}
	raw, err := json.Marshal(intent)
	if err != nil {
		return [32]byte{}, false
	}
	return sha256.Sum256(append([]byte(draftMandatoryQuietPurpose+"\x00"), raw...)), true
}

type draftCriticalEnvelope struct {
	Purpose string
	Server  [16]byte
	Actor   int64
	Session [32]byte
	// Internally server-generated challenge digest; client only gets an
	// opaque random handle for its single prepared action, never a proof token.
	Challenge           [32]byte
	Intent              [32]byte
	IssuedAt, ExpiresAt time.Time
	Consumed            bool
}

// This checks only binding and obsolescence prerequisites. The future real
// verifier, transaction lock, rate limits, atomic one-time credential replay
// check, challenge consumption, action write and audit are NOT implemented.
func draftCriticalEnvelopeMatches(envelope draftCriticalEnvelope, authority draftCriticalAuthority, intent draftMandatoryQuietIntent, policy draftQuietPolicy, now time.Time) bool {
	digest, ok := draftMandatoryQuietDigest(intent)
	if !ok || envelope.Purpose != draftMandatoryQuietPurpose || authority.Actor <= 0 || !authority.ActiveHuman || !authority.GlobalAdmin || !authority.MFA {
		return false
	}
	if authority.Server == ([16]byte{}) || authority.Session == ([32]byte{}) || envelope.Challenge == ([32]byte{}) || envelope.Server != authority.Server || envelope.Actor != authority.Actor || envelope.Session != authority.Session || envelope.Intent != digest {
		return false
	}
	if policy.Version != intent.ExpectedVersion || policy.Mandatory != intent.ExpectedMandatory || !policy.Schedule.valid() {
		return false
	}
	if now.IsZero() || envelope.IssuedAt.IsZero() || envelope.ExpiresAt.IsZero() || envelope.Consumed || !envelope.ExpiresAt.After(envelope.IssuedAt) || envelope.ExpiresAt.Sub(envelope.IssuedAt) > draftCriticalStepUpTTL {
		return false
	}
	return !now.Before(envelope.IssuedAt) && now.Before(envelope.ExpiresAt)
}

func TestDraftCriticalStepUpReadinessBinding(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	authority := draftCriticalAuthority{Server: [16]byte{1}, Actor: 7, Session: [32]byte{2}, ActiveHuman: true, GlobalAdmin: true, MFA: true}
	schedule := draftQuietSchedule{Enabled: true, Zone: "UTC", Start: 60, End: 120}
	intent := draftMandatoryQuietIntent{ExpectedVersion: 5, Mandatory: true, Schedule: schedule}
	policy := draftQuietPolicy{Version: 5, Schedule: draftQuietDisabled()}
	digest, ok := draftMandatoryQuietDigest(intent)
	if !ok {
		t.Fatal("valid typed critical intent rejected")
	}
	envelope := draftCriticalEnvelope{Purpose: draftMandatoryQuietPurpose, Server: authority.Server, Actor: authority.Actor, Session: authority.Session, Challenge: [32]byte{3}, Intent: digest, IssuedAt: now, ExpiresAt: now.Add(draftCriticalStepUpTTL)}
	// A valid structural match asserts only that the prepared immutable action
	// still describes the same current context, NOT that fresh auth occurred.
	if !draftCriticalEnvelopeMatches(envelope, authority, intent, policy, now) {
		t.Fatal("matching envelope rejected")
	}
	for _, tc := range []struct {
		name   string
		change func(*draftCriticalEnvelope, *draftCriticalAuthority, *draftMandatoryQuietIntent, *draftQuietPolicy, *time.Time)
	}{
		{"different server", func(_ *draftCriticalEnvelope, a *draftCriticalAuthority, _ *draftMandatoryQuietIntent, _ *draftQuietPolicy, _ *time.Time) {
			a.Server[1] = 1
		}},
		{"different actor", func(_ *draftCriticalEnvelope, a *draftCriticalAuthority, _ *draftMandatoryQuietIntent, _ *draftQuietPolicy, _ *time.Time) {
			a.Actor++
		}},
		{"different authenticated session", func(_ *draftCriticalEnvelope, a *draftCriticalAuthority, _ *draftMandatoryQuietIntent, _ *draftQuietPolicy, _ *time.Time) {
			a.Session[1] = 1
		}},
		{"not active human", func(_ *draftCriticalEnvelope, a *draftCriticalAuthority, _ *draftMandatoryQuietIntent, _ *draftQuietPolicy, _ *time.Time) {
			a.ActiveHuman = false
		}},
		{"not current global admin", func(_ *draftCriticalEnvelope, a *draftCriticalAuthority, _ *draftMandatoryQuietIntent, _ *draftQuietPolicy, _ *time.Time) {
			a.GlobalAdmin = false
		}},
		{"current session MFA unavailable", func(_ *draftCriticalEnvelope, a *draftCriticalAuthority, _ *draftMandatoryQuietIntent, _ *draftQuietPolicy, _ *time.Time) {
			a.MFA = false
		}},
		{"wrong purpose", func(e *draftCriticalEnvelope, _ *draftCriticalAuthority, _ *draftMandatoryQuietIntent, _ *draftQuietPolicy, _ *time.Time) {
			e.Purpose = "phara.settings.other"
		}},
		{"missing challenge", func(e *draftCriticalEnvelope, _ *draftCriticalAuthority, _ *draftMandatoryQuietIntent, _ *draftQuietPolicy, _ *time.Time) {
			e.Challenge = [32]byte{}
		}},
		{"different schedule", func(_ *draftCriticalEnvelope, _ *draftCriticalAuthority, i *draftMandatoryQuietIntent, _ *draftQuietPolicy, _ *time.Time) {
			i.Schedule.End++
		}},
		{"different mandatory choice", func(_ *draftCriticalEnvelope, _ *draftCriticalAuthority, i *draftMandatoryQuietIntent, _ *draftQuietPolicy, _ *time.Time) {
			i.Mandatory = false
		}},
		{"stale policy", func(_ *draftCriticalEnvelope, _ *draftCriticalAuthority, _ *draftMandatoryQuietIntent, p *draftQuietPolicy, _ *time.Time) {
			p.Version++
		}},
		{"wrong policy mandatory state", func(_ *draftCriticalEnvelope, _ *draftCriticalAuthority, _ *draftMandatoryQuietIntent, p *draftQuietPolicy, _ *time.Time) {
			p.Mandatory = true
		}},
		{"consumed", func(e *draftCriticalEnvelope, _ *draftCriticalAuthority, _ *draftMandatoryQuietIntent, _ *draftQuietPolicy, _ *time.Time) {
			e.Consumed = true
		}},
		{"expired exact boundary", func(e *draftCriticalEnvelope, _ *draftCriticalAuthority, _ *draftMandatoryQuietIntent, _ *draftQuietPolicy, n *time.Time) {
			*n = e.ExpiresAt
		}},
		{"future issued", func(e *draftCriticalEnvelope, _ *draftCriticalAuthority, _ *draftMandatoryQuietIntent, _ *draftQuietPolicy, n *time.Time) {
			e.IssuedAt = n.Add(time.Second)
		}},
		{"overlong lifetime", func(e *draftCriticalEnvelope, _ *draftCriticalAuthority, _ *draftMandatoryQuietIntent, _ *draftQuietPolicy, _ *time.Time) {
			e.ExpiresAt = e.IssuedAt.Add(draftCriticalStepUpTTL + time.Second)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, a, i, p, n := envelope, authority, intent, policy, now
			tc.change(&e, &a, &i, &p, &n)
			if draftCriticalEnvelopeMatches(e, a, i, p, n) {
				t.Fatal("obsolete or mismatched envelope matched")
			}
		})
	}
}
func TestDraftCriticalStepUpReadinessDigest(t *testing.T) {
	a := draftMandatoryQuietIntent{ExpectedVersion: 2, ExpectedMandatory: true, Mandatory: false, Schedule: draftQuietDisabled()}
	one, ok := draftMandatoryQuietDigest(a)
	if !ok {
		t.Fatal("typed mandatory relaxation intent rejected")
	}
	two, ok := draftMandatoryQuietDigest(a)
	if !ok || one != two {
		t.Fatal("digest not deterministic")
	}
	a.ExpectedVersion++
	changed, ok := draftMandatoryQuietDigest(a)
	if !ok || changed == one {
		t.Fatal("expected version not bound")
	}
	a.ExpectedVersion = 2
	a.ExpectedMandatory = false
	if _, ok := draftMandatoryQuietDigest(a); ok {
		t.Fatal("ordinary default action incorrectly allowed as critical purpose")
	}
	a.Mandatory = true
	a.Schedule.Zone = "Local"
	if _, ok := draftMandatoryQuietDigest(a); ok {
		t.Fatal("invalid typed schedule accepted")
	}
}
