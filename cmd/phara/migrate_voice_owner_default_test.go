//go:build !phara_voice_m069_review

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"github.com/jackc/pgx/v5"
	"testing"
	"phara/internal/schema73"
	"phara/internal/schema74"
	"phara/internal/schema75"
)

type voiceM069Row struct{ exists bool }

func (r voiceM069Row) Scan(dest ...any) error { *(dest[0].(*bool)) = r.exists; return nil }

type voiceM069FreshReader struct{}

func (voiceM069FreshReader) QueryRow(context.Context, string, ...any) pgx.Row { return voiceM069Row{} }
func TestVoiceM069OrdinaryExactMigrationInterlock(t *testing.T) {
	if schemaVersion != schema75.OwnerVersion {
		t.Fatal("ordinary schema not exactly75")
	}
	sum := sha256.Sum256([]byte(migration069VoiceOwner))
	if hex.EncodeToString(sum[:]) != "52fc5d4d27361fa38c2892c3e8c6ba5c748233866d8f59c8399844ea18fbc42f" {
		t.Fatal("exact reviewed migration bytes changed")
	}
	t.Setenv("PHARA_WORKSPACE_M075_APPROVAL", schema75.MigrationPin)
	t.Setenv("PHARA_WORKSPACE_M074_APPROVAL", schema74.MigrationPin)
	t.Setenv("PHARA_WORKSPACE_M069_APPROVAL", "")
	t.Setenv("PHARA_WORKSPACE_M073_APPROVAL", schema73.OwnerPin)
	if e := requireVoiceM069MigrationApproval(t.Context(), voiceM069FreshReader{}); e == nil {
		t.Fatal("unapproved migrate command admitted")
	}
	t.Setenv("PHARA_WORKSPACE_M069_APPROVAL", "true")
	if e := requireVoiceM069MigrationApproval(t.Context(), voiceM069FreshReader{}); e == nil {
		t.Fatal("generic flag admitted")
	}
	t.Setenv("PHARA_WORKSPACE_M069_APPROVAL", voiceM069CatalogPin)
	if e := requireVoiceM069MigrationApproval(t.Context(), voiceM069FreshReader{}); e == nil {
		t.Fatal("M069 alone admitted grouped migration")
	}
	t.Setenv("PHARA_WORKSPACE_M070_APPROVAL", "86adf2faa62555a77d7671dc7d62b05257359ac11ce77529dd49b7be2ec24675")
	t.Setenv("PHARA_WORKSPACE_M071_APPROVAL", "41b8456c2aae0b83e1e65890efe65ad17fa8ef192039af5d8bb1cafce3621b01")
	if e := requireVoiceM069MigrationApproval(t.Context(), voiceM069FreshReader{}); e == nil {
		t.Fatal("M069–71 pins alone admitted M072")
	}
	t.Setenv("PHARA_WORKSPACE_M072_APPROVAL", "31efc5fc5ad381626918c9e441429f1a5278702a377437ce55f1c92acbe3df02")
	t.Setenv("PHARA_WORKSPACE_M073_APPROVAL", "")
	if e := requireVoiceM069MigrationApproval(t.Context(), voiceM069FreshReader{}); e == nil {
		t.Fatal("M069-72 pins alone admitted M073")
	}
	t.Setenv("PHARA_WORKSPACE_M073_APPROVAL", "true")
	if e := requireVoiceM069MigrationApproval(t.Context(), voiceM069FreshReader{}); e == nil {
		t.Fatal("generic M073 flag admitted")
	}
	t.Setenv("PHARA_WORKSPACE_M073_APPROVAL", schema73.OwnerPin)
	for _, pin := range []string{"", "true", schema73.OwnerPin} {
		t.Setenv("PHARA_WORKSPACE_M074_APPROVAL", pin)
		if e := requireVoiceM069MigrationApproval(t.Context(), voiceM069FreshReader{}); e == nil {t.Fatal("unapproved M074 admitted")}
	}
	t.Setenv("PHARA_WORKSPACE_M074_APPROVAL", schema74.MigrationPin)
	for _, pin := range []string{"", "true", schema74.MigrationPin} {
		t.Setenv("PHARA_WORKSPACE_M075_APPROVAL", pin)
		if e := requireVoiceM069MigrationApproval(t.Context(), voiceM069FreshReader{}); e == nil {
			t.Fatal("unapproved M075 admitted")
		}
	}
	t.Setenv("PHARA_WORKSPACE_M075_APPROVAL", schema75.MigrationPin)
	if e := requireVoiceM069MigrationApproval(t.Context(), voiceM069FreshReader{}); e != nil {
		t.Fatal("exact grouped maintenance pins refused", e)
	}
}
