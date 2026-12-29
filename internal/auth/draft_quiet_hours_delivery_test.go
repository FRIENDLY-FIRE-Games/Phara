package auth

// TEST ONLY. Selector of the prospective quiet-hours effect, not a delivery
// permission or a platform/Messenger transport. No snapshot issuance, storage,
// provider, dispatch, event mutation, production registration or UI exists here.
import (
	"testing"
	"time"
)

type draftQuietEffect string

const (
	draftQuietRingCandidate    draftQuietEffect = "ring-candidate-clear"
	draftQuietSuppressOptional draftQuietEffect = "suppress-optional-ring"
	draftQuietUnavailable      draftQuietEffect = "quiet-policy-unavailable"
	draftQuietNoChange         draftQuietEffect = "outside-interruption-scope"
	draftQuietUnsupported      draftQuietEffect = "unsupported-interruption"
)
const draftQuietMaxSnapshotAge = 5 * time.Second

// Trusted INTERNAL snapshot candidate for an independently reviewed future
// platform-to-Messenger projection. This structure is not an API/request.
// A real provider needs authenticated recipient binding and version freshness.
type draftQuietDeliverySnapshot struct {
	Server     [16]byte
	Recipient  int64
	ObservedAt time.Time
	Policy     draftQuietPolicy
	Own        draftQuietOwn
}
type draftQuietDeliveryContext struct {
	Server                    [16]byte
	Recipient                 int64
	PolicyVersion, OwnVersion int64
	Now                       time.Time
}

func draftQuietInterruptionEffect(kind string, ctx draftQuietDeliveryContext, snapshot *draftQuietDeliverySnapshot) draftQuietEffect {
	switch kind {
	case "voice.ring": // Only currently existing optional transient interruption.
	case "workspace-inbox-record", "workspace-inbox-read", "messenger-message-record", "messenger-delivery-receipt", "messenger-read-receipt", "unread-summary", "native-tab-badge", "voice.reaction", "mandatory-security-notice", "mandatory-screen-share-notice":
		// These are effect categories, not new wire event names. Existing producers
		// keep their own authorization, mute, receipts and count semantics.
		return draftQuietNoChange
	default: // No general push/sound provider is in this application.
		return draftQuietUnsupported
	}
	if snapshot == nil || ctx.Server == ([16]byte{}) || ctx.Recipient <= 0 || ctx.PolicyVersion <= 0 || ctx.OwnVersion < 0 || ctx.Now.IsZero() || snapshot.Server != ctx.Server || snapshot.Recipient != ctx.Recipient || snapshot.ObservedAt.IsZero() || ctx.Now.Before(snapshot.ObservedAt) || ctx.Now.Sub(snapshot.ObservedAt) >= draftQuietMaxSnapshotAge || snapshot.Policy.Version != ctx.PolicyVersion || snapshot.Own.Version != ctx.OwnVersion {
		return draftQuietUnavailable
	}
	effective, err := draftQuietEffective(ctx.Recipient, snapshot.Policy, snapshot.Own)
	if err != nil {
		return draftQuietUnavailable
	}
	quiet, err := effective.Effective.quietAt(ctx.Now)
	if err != nil {
		return draftQuietUnavailable
	}
	if quiet {
		return draftQuietSuppressOptional
	}
	return draftQuietRingCandidate
}

func TestDraftQuietDeliveryRingEffect(t *testing.T) {
	now := time.Date(2026, 1, 1, 22, 0, 0, 0, time.UTC)
	ctx := draftQuietDeliveryContext{Server: [16]byte{1}, Recipient: 7, PolicyVersion: 3, OwnVersion: 2, Now: now}
	schedule := draftQuietSchedule{Enabled: true, Zone: "UTC", Start: 1320, End: 420}
	snapshot := draftQuietDeliverySnapshot{Server: ctx.Server, Recipient: ctx.Recipient, ObservedAt: now, Policy: draftQuietPolicy{Version: 3, Schedule: schedule}, Own: draftQuietOwn{Version: 2}}
	if got := draftQuietInterruptionEffect("voice.ring", ctx, &snapshot); got != draftQuietSuppressOptional {
		t.Fatal("default quiet interval did not suppress optional ring")
	}
	explicitDisabled := draftQuietDisabled()
	snapshot.Own.Schedule = &explicitDisabled
	if got := draftQuietInterruptionEffect("voice.ring", ctx, &snapshot); got != draftQuietRingCandidate {
		t.Fatal("explicit personal disabled should override ordinary default")
	}
	snapshot.Policy.Mandatory = true
	if got := draftQuietInterruptionEffect("voice.ring", ctx, &snapshot); got != draftQuietSuppressOptional {
		t.Fatal("mandatory quiet policy must take precedence")
	}
	snapshot.Policy.Schedule = draftQuietDisabled()
	if got := draftQuietInterruptionEffect("voice.ring", ctx, &snapshot); got != draftQuietRingCandidate {
		t.Fatal("mandatory disabled clears only quiet-hours gate, not ring permission")
	}
	for _, tc := range []struct {
		name   string
		change func(*draftQuietDeliveryContext, *draftQuietDeliverySnapshot)
	}{
		{"wrong server", func(_ *draftQuietDeliveryContext, s *draftQuietDeliverySnapshot) { s.Server[1] = 1 }},
		{"wrong recipient", func(_ *draftQuietDeliveryContext, s *draftQuietDeliverySnapshot) { s.Recipient++ }},
		{"changed policy", func(c *draftQuietDeliveryContext, _ *draftQuietDeliverySnapshot) { c.PolicyVersion++ }},
		{"changed own choice", func(c *draftQuietDeliveryContext, _ *draftQuietDeliverySnapshot) { c.OwnVersion++ }},
		{"expired observation exact boundary", func(c *draftQuietDeliveryContext, _ *draftQuietDeliverySnapshot) {
			c.Now = c.Now.Add(draftQuietMaxSnapshotAge)
		}},
		{"future observation", func(_ *draftQuietDeliveryContext, s *draftQuietDeliverySnapshot) {
			s.ObservedAt = s.ObservedAt.Add(time.Second)
		}},
		{"corrupt policy", func(_ *draftQuietDeliveryContext, s *draftQuietDeliverySnapshot) { s.Policy.Schedule.Zone = "Local" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, s := ctx, snapshot
			tc.change(&c, &s)
			if got := draftQuietInterruptionEffect("voice.ring", c, &s); got != draftQuietUnavailable {
				t.Fatal("invalid snapshot must not clear optional ring gate")
			}
		})
	}
	if got := draftQuietInterruptionEffect("voice.ring", ctx, nil); got != draftQuietUnavailable {
		t.Fatal("missing projection cannot clear optional ring gate")
	}
}

func TestDraftQuietDeliveryRecheckAndNoPersistentEffects(t *testing.T) {
	now := time.Date(2026, 1, 1, 21, 59, 59, 0, time.UTC)
	ctx := draftQuietDeliveryContext{Server: [16]byte{1}, Recipient: 7, PolicyVersion: 1, OwnVersion: 0, Now: now}
	snapshot := draftQuietDeliverySnapshot{Server: ctx.Server, Recipient: 7, ObservedAt: now, Policy: draftQuietPolicy{Version: 1, Schedule: draftQuietSchedule{Enabled: true, Zone: "UTC", Start: 1320, End: 420}}}
	if got := draftQuietInterruptionEffect("voice.ring", ctx, &snapshot); got != draftQuietRingCandidate {
		t.Fatal("pre-quiet candidate rejected")
	}
	ctx.Now = now.Add(time.Second)
	if got := draftQuietInterruptionEffect("voice.ring", ctx, &snapshot); got != draftQuietSuppressOptional {
		t.Fatal("dispatch-time reevaluation must honor new quiet boundary")
	}
	for _, kind := range []string{"workspace-inbox-record", "workspace-inbox-read", "messenger-message-record", "messenger-delivery-receipt", "messenger-read-receipt", "unread-summary", "native-tab-badge", "voice.reaction", "mandatory-security-notice", "mandatory-screen-share-notice"} {
		for _, candidate := range []*draftQuietDeliverySnapshot{&snapshot, nil} {
			if got := draftQuietInterruptionEffect(kind, ctx, candidate); got != draftQuietNoChange {
				t.Fatalf("quiet hours touched out-of-scope effect %s", kind)
			}
		}
	}
	for _, kind := range []string{"push", "general-alert-sound", "unrecognized"} {
		if got := draftQuietInterruptionEffect(kind, ctx, &snapshot); got != draftQuietUnsupported {
			t.Fatal("unsupported provider incorrectly became a candidate")
		}
	}
}
