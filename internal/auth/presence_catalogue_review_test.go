package auth

import (
	"phara/internal/platform"
	"testing"
)

func TestPresenceCatalogueIntentBindsExactVersionAndPresentation(t *testing.T) {
	in := presenceCatalogueIntent{ID: platform.RandomID(), ExpectedCatalogue: 1, ExpectedTemplate: 1, Name: "Working", Emoji: "😀", Enabled: true}
	d, ok := presenceCatalogueDigest(in)
	if !ok {
		t.Fatal("valid intent")
	}
	for _, change := range []func(*presenceCatalogueIntent){func(v *presenceCatalogueIntent) { v.ID = platform.RandomID() }, func(v *presenceCatalogueIntent) { v.ExpectedCatalogue++ }, func(v *presenceCatalogueIntent) { v.ExpectedTemplate++ }, func(v *presenceCatalogueIntent) { v.Name = "Away" }, func(v *presenceCatalogueIntent) { v.Emoji = "🧠" }, func(v *presenceCatalogueIntent) { v.Enabled = false }} {
		other := in
		change(&other)
		got, ok := presenceCatalogueDigest(other)
		if !ok || got == d {
			t.Fatal("mutable intent")
		}
	}
	in.Name = "<bad>"
	if _, ok := presenceCatalogueDigest(in); ok {
		t.Fatal("invalid text")
	}
	audit, ok := freshOwnerPresenceCatalogue.auditAction()
	quiet, _ := freshOwnerMandatoryQuiet.auditAction()
	if !ok || audit == quiet || audit != "settings.presence-catalogue" {
		t.Fatal("purpose collision")
	}
	if _, ok := freshOwnerPurpose(255).auditAction(); ok {
		t.Fatal("unknown purpose valid")
	}
}
