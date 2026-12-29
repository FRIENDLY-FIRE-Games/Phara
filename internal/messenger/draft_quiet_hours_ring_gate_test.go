package messenger

// TEST ONLY. Companion check at the future consumer boundary, deliberately
// using the real existing VoiceSocialPreferences.permits implementation. The
// quiet-hours side is only a typed prerequisite from a future trusted internal
// projection; these tests do not create or accept a real projection or dispatch.
import "testing"

type draftRingQuietGate string

const draftRingQuietClear draftRingQuietGate = "ring-candidate-clear"

func draftRingCandidateStillPermitted(p VoiceSocialPreferences, sender int64, existingDeliveryEligible bool, quiet draftRingQuietGate) bool {
	return existingDeliveryEligible && p.permits(sender) && quiet == draftRingQuietClear
}

func TestDraftQuietHoursRingPreservesActualVoicePreferences(t *testing.T) {
	enabled := defaultVoiceSocialPreferences()
	sender := int64(8)
	if !draftRingCandidateStillPermitted(enabled, sender, true, draftRingQuietClear) {
		t.Fatal("clear optional candidate unexpectedly rejected")
	}
	for _, gate := range []draftRingQuietGate{"suppress-optional-ring", "quiet-policy-unavailable", "unsupported-interruption", ""} {
		if draftRingCandidateStillPermitted(enabled, sender, true, gate) {
			t.Fatal("non-clear quiet gate allowed optional candidate")
		}
	}
	if draftRingCandidateStillPermitted(enabled, sender, false, draftRingQuietClear) {
		t.Fatal("quiet policy must not override existing delivery eligibility")
	}
	disabled := enabled
	disabled.RingEnabled = false
	dnd := enabled
	dnd.DoNotDisturb = true
	ignored := enabled
	ignored.IgnoredAccountIDs = []int64{sender}
	for _, p := range []VoiceSocialPreferences{disabled, dnd, ignored} {
		if draftRingCandidateStillPermitted(p, sender, true, draftRingQuietClear) {
			t.Fatal("quiet policy overrode actual ring preferences")
		}
	}
	// Candidate passed at admission, then the actual existing preference changed
	// or future quiet snapshot became stale before dispatch: re-evaluate, drop,
	// never queue a delayed retry or change an existing accepted HTTP response.
	if draftRingCandidateStillPermitted(dnd, sender, true, draftRingQuietClear) || draftRingCandidateStillPermitted(enabled, sender, true, "quiet-policy-unavailable") {
		t.Fatal("dispatch-time recheck did not reject candidate")
	}
}
