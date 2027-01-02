//go:build !phara_voice_m069_review

package main

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/messenger"
	"phara/internal/platform"
	"phara/internal/schema11"
	"phara/internal/schema72"
	"phara/internal/schema73"
	"phara/internal/schema74"
	"phara/internal/schema75"
	"phara/internal/schema13"
)

// Separate invocation from schema73.TestProspectiveRegisteredMigrationPair:
// both need their own fresh synthetic predecessor pair. This proves the
// actual ordinary command/store wiring, not a maintenance approval or activation.
func TestOrdinaryProspectiveRegistryPair(t *testing.T) {
	if os.Getenv("PHARA_QUIET_ORDINARY_REGISTRY_FIXTURE") != "1" {
		t.Skip("requires separately provisioned hosted disposable 72/11 pair")
	}
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" {
		t.Fatal("not hosted fixture")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	open := func(host, name, user, env string) *pgxpool.Pool {
		t.Helper()
		cfg, e := pgxpool.ParseConfig("postgresql://" + user + "@" + host + "/" + name + "?sslmode=disable")
		if e != nil || cfg.ConnConfig.Host != host || cfg.ConnConfig.Database != name || cfg.ConnConfig.User != user || len(cfg.ConnConfig.Fallbacks) != 0 {
			t.Fatal("fixture config mismatch", e)
		}
		cfg.ConnConfig.Password = os.Getenv(env)
		if len(cfg.ConnConfig.Password) != 64 {
			t.Fatal("fixture restricted role credential missing")
		}
		db, e := pgxpool.NewWithConfig(ctx, cfg)
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(db.Close)
		return db
	}
	owner := open("postgres", "phara", "phara", "PHARA_PAIR_OWNER_PASSWORD")
	writer := open("messenger-postgres", "messenger", "phara_messenger", "PHARA_PAIR_WRITER_PASSWORD")
	scope := os.Getenv("PHARA_QUIET_WRITER_SCOPE")
	if !platform.ValidID(scope) {
		t.Fatal("scope missing")
	}
	store := messenger.Store{DB: writer, Scope: scope}
	var fresh bool
	if e := owner.QueryRow(ctx, "SELECT current_user='phara' AND current_database()='phara' AND NOT EXISTS(SELECT 1 FROM phara_accounts) AND to_regclass('public.phara_quiet_prospective_epochs') IS NULL").Scan(&fresh); e != nil || !fresh {
		t.Fatal("fresh synthetic owner required", e)
	}
	if e := writer.QueryRow(ctx, "SELECT current_user='phara_messenger' AND current_database()='messenger' AND NOT EXISTS(SELECT 1 FROM messenger_channels) AND NOT EXISTS(SELECT 1 FROM messenger_messages) AND to_regclass('public.messenger_quiet_prospective_epochs') IS NULL").Scan(&fresh); e != nil || !fresh {
		t.Fatal("fresh synthetic writer required", e)
	}
	exactPredecessors := func() {
		t.Helper()
		if e := schema72.CheckOwner(ctx, owner); e != nil {
			t.Fatal("exact owner predecessor", e)
		}
		if e := schema11.Check(ctx, writer, scope); e != nil {
			t.Fatal("exact writer predecessor", e)
		}
		if checkSchema(ctx, owner) == nil || store.Ready(ctx) == nil {
			t.Fatal("ordinary current readiness admitted predecessor")
		}
	}
	exactPredecessors()
	// Prove no dependency on old approvals once the exact predecessor is present.
	t.Setenv("PHARA_WORKSPACE_M072_APPROVAL", "")
	t.Setenv("PHARA_WORKSPACE_M074_APPROVAL", schema74.MigrationPin)
	t.Setenv("PHARA_WORKSPACE_M075_APPROVAL", schema75.MigrationPin)
	t.Setenv("PHARA_MESSENGER_M011_APPROVAL", "")
	for _, pair := range [][2]string{{"", ""}, {schema73.MessengerPin, schema73.OwnerPin}, {"true", "true"}} {
		t.Setenv("PHARA_WORKSPACE_M073_APPROVAL", pair[0])
		t.Setenv("PHARA_MESSENGER_M012_APPROVAL", pair[1])
		if requireVoiceM069MigrationApproval(ctx, owner) == nil || migrate(ctx, owner) == nil || store.Migrate(ctx) == nil {
			t.Fatal("unapproved ordinary successor admitted")
		}
		exactPredecessors()
	}
	t.Setenv("PHARA_WORKSPACE_M073_APPROVAL", schema73.OwnerPin)
	t.Setenv("PHARA_MESSENGER_M012_APPROVAL", schema73.MessengerPin)
	t.Setenv("PHARA_MESSENGER_M013_APPROVAL", schema13.CatalogPin)
	if e := requireVoiceM069MigrationApproval(ctx, owner); e != nil {
		t.Fatal("exact ordinary owner preflight", e)
	}
	if e := migrate(ctx, owner); e != nil {
		t.Fatal("exact ordinary owner migrate", e)
	}
	if e := store.Migrate(ctx); e != nil {
		t.Fatal("exact ordinary writer migrate", e)
	}
	t.Setenv("PHARA_WORKSPACE_M073_APPROVAL", "")
	t.Setenv("PHARA_WORKSPACE_M074_APPROVAL", "")
	t.Setenv("PHARA_WORKSPACE_M075_APPROVAL", "")
	t.Setenv("PHARA_MESSENGER_M012_APPROVAL", "")
	t.Setenv("PHARA_MESSENGER_M013_APPROVAL", "")
	if e := requireVoiceM069MigrationApproval(ctx, owner); e != nil {
		t.Fatal("exact current preflight without approval", e)
	}
	if e := migrate(ctx, owner); e != nil {
		t.Fatal("idempotent owner migration", e)
	}
	if e := store.Migrate(ctx); e != nil {
		t.Fatal("idempotent writer migration", e)
	}
	if e := checkSchema(ctx, owner); e != nil {
		t.Fatal("ordinary owner ready", e)
	}
	if e := store.Ready(ctx); e != nil {
		t.Fatal("ordinary writer ready", e)
	}
	if schema72.CheckOwner(ctx, owner) == nil || schema11.Check(ctx, writer, scope) == nil {
		t.Fatal("historical readiness admitted successor")
	}
	if (messenger.Store{DB: writer, Scope: platform.RandomID()}).Ready(ctx) == nil {
		t.Fatal("foreign writer scope admitted")
	}
}
