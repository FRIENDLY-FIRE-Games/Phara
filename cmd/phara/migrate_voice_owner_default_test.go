//go:build !phara_voice_m069_review

package main

import (
 "context"
 "crypto/sha256"
 "encoding/hex"
 "testing"
 "github.com/jackc/pgx/v5"
)
type voiceM069Row struct{exists bool}
func(r voiceM069Row)Scan(dest ...any)error{*(dest[0].(*bool))=r.exists;return nil}
type voiceM069FreshReader struct{}
func(voiceM069FreshReader)QueryRow(context.Context,string,...any)pgx.Row{return voiceM069Row{}}
func TestVoiceM069OrdinaryExactMigrationInterlock(t *testing.T){
 if schemaVersion!=69{t.Fatal("ordinary schema not exactly69")}
 sum:=sha256.Sum256([]byte(migration069VoiceOwner));if hex.EncodeToString(sum[:])!="52fc5d4d27361fa38c2892c3e8c6ba5c748233866d8f59c8399844ea18fbc42f"{t.Fatal("exact reviewed migration bytes changed")}
 t.Setenv("PHARA_WORKSPACE_M069_APPROVAL","");if e:=requireVoiceM069MigrationApproval(t.Context(),voiceM069FreshReader{});e==nil{t.Fatal("unapproved migrate command admitted")}
 t.Setenv("PHARA_WORKSPACE_M069_APPROVAL","true");if e:=requireVoiceM069MigrationApproval(t.Context(),voiceM069FreshReader{});e==nil{t.Fatal("generic flag admitted")}
 t.Setenv("PHARA_WORKSPACE_M069_APPROVAL",voiceM069CatalogPin);if e:=requireVoiceM069MigrationApproval(t.Context(),voiceM069FreshReader{});e!=nil{t.Fatal("exact maintenance pin refused",e)}
}
