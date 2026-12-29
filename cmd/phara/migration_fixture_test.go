package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var migrationFixturePrefix = regexp.MustCompile(`^[a-z][a-z0-9_]{0,24}$`)
var migrationFixtureName = regexp.MustCompile(`^phara_test_[a-z][a-z0-9_]{0,24}_[0-9a-f]{16}$`)

// Rank M068 pins function search_path to public and exact ACL signatures.
// Legacy domain/migration fixtures consequently require a distinct disposable
// public database rather than a sibling schema. Never grant CREATEDB or change
// role privileges; the explicitly named local synthetic fixture role must
// already be authorized. Cleanup targets only the database created here.
func newMigrationFixtureDB(t *testing.T, ctx context.Context, admin *pgxpool.Pool, cfg *pgxpool.Config, prefix string) (*pgxpool.Pool, func()) {
	t.Helper()
	if cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.Database != "phara_tasks_fixture" || len(cfg.ConnConfig.Fallbacks) != 0 || !migrationFixturePrefix.MatchString(prefix) {
		t.Fatal("not exact local migration fixture")
	}
	var database string
	var allowed bool
	if err := admin.QueryRow(ctx, `SELECT current_database(), (rolsuper OR rolcreatedb) FROM pg_roles WHERE rolname=current_user`).Scan(&database, &allowed); err != nil || database != "phara_tasks_fixture" || !allowed {
		t.Fatal("isolated fixture role must already have database creation privilege", err)
	}
	var nonce [8]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	name := "phara_test_" + prefix + "_" + hex.EncodeToString(nonce[:])
	if !migrationFixtureName.MatchString(name) {
		t.Fatal("invalid fixture database name")
	}
	ident := pgx.Identifier{name}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+ident+" TEMPLATE template0"); err != nil {
		t.Fatal("create isolated fixture database", err)
	}
	var db *pgxpool.Pool
	cleanup := func() {
		if db != nil {
			db.Close()
		}
		stopCtx, stop := context.WithTimeout(context.Background(), 8*time.Second)
		defer stop()
		var current string
		if err := admin.QueryRow(stopCtx, `SELECT current_database()`).Scan(&current); err != nil || current != "phara_tasks_fixture" || !migrationFixtureName.MatchString(name) {
			t.Error("refused fixture database cleanup", err)
			return
		}
		if _, err := admin.Exec(stopCtx, "DROP DATABASE "+ident); err != nil {
			t.Error("drop exact isolated fixture database", err)
		}
	}
	selected := cfg.Copy()
	selected.ConnConfig.Database = name
	selected.ConnConfig.RuntimeParams["search_path"] = "public"
	var err error
	db, err = pgxpool.NewWithConfig(ctx, selected)
	if err != nil {
		cleanup()
		t.Fatal(err)
	}
	var actual, schema string
	if err = db.QueryRow(ctx, `SELECT current_database(), current_schema()`).Scan(&actual, &schema); err != nil || actual != name || schema != "public" {
		cleanup()
		t.Fatal(fmt.Errorf("isolated public fixture identity mismatch: %w", err))
	}
	return db, cleanup
}

func isTaskMigrationFixture(database, schema string) bool {
	return schema == "public" && strings.HasPrefix(database, "phara_test_task_cards_") && migrationFixtureName.MatchString(database)
}
