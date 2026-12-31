package auth

import "testing"

func TestEffectiveFenceSeparateRevisions(t *testing.T) {
	global := effectiveGlobalRevisions{quiet: 5, prefs: 3, generation: 99}
	old, e := previousEffectiveGlobal(global, effectivePreferenceGlobal, 3)
	if e != nil || old.quiet != 5 || old.prefs != 2 || old.generation != 99 {
		t.Fatal("preference mixed with quiet generation")
	}
	old, e = previousEffectiveGlobal(global, effectiveQuietGlobal, 5)
	if e != nil || old.quiet != 4 || old.prefs != 3 {
		t.Fatal("quiet mixed with preference")
	}
	if _, e = previousEffectiveGlobal(global, effectivePreferenceGlobal, 2); e == nil {
		t.Fatal("stale intent")
	}
	recipient := effectiveRecipientRevisions{quiet: 3, availability: 7, prefs: 4, generation: 31}
	prior, e := previousEffectiveRecipient(recipient, effectiveAvailability, 7)
	if e != nil || prior.availability != 6 || prior.quiet != 3 || prior.prefs != 4 || prior.generation != 31 {
		t.Fatal("DND mixed with quiet/preference")
	}
	prior, e = previousEffectiveRecipient(recipient, effectivePreferenceRecipient, 4)
	if e != nil || prior.prefs != 3 || prior.availability != 7 || prior.quiet != 3 {
		t.Fatal("preference mixed with availability")
	}
	if _, e = previousEffectiveRecipient(recipient, effectiveQuietRecipient, 2); e == nil {
		t.Fatal("stale recipient revision")
	}
}
