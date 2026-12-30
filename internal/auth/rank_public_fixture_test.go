package auth

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var rankTestDBName = regexp.MustCompile(`^phara_test_rank_(rail|tree|kanban)_[0-9a-f]{16}$`)

// Run the actual domain regression assertions against the real public M068
// definitions plus exact additive M069, sharing the explicit local synthetic fixture DSN. The
// fixture role must already have database creation privilege; never grant it.
func newRankDomainFixture(t *testing.T, ctx context.Context, scope string) (*pgxpool.Pool, func()) {
	t.Helper()
	dsn := os.Getenv("PHARA_TEST_TASKS_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires exact local PostgreSQL fixture")
	}
	cfg, e := pgxpool.ParseConfig(dsn)
	if e != nil {
		t.Fatal(e)
	}
	if cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.Database != "phara_tasks_fixture" || len(cfg.ConnConfig.Fallbacks) != 0 {
		t.Fatal("wrong local migration fixture")
	}
	admin, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		t.Fatal(e)
	}
	var database string
	var allowed bool
	if e = admin.QueryRow(ctx, `SELECT current_database(), (rolsuper OR rolcreatedb) FROM pg_roles WHERE rolname=current_user`).Scan(&database, &allowed); e != nil || database != "phara_tasks_fixture" || !allowed {
		admin.Close()
		t.Fatal("isolated fixture role must already have database creation privilege", e)
	}
	var nonce [8]byte
	if _, e = rand.Read(nonce[:]); e != nil {
		admin.Close()
		t.Fatal(e)
	}
	name := "phara_test_rank_" + scope + "_" + hex.EncodeToString(nonce[:])
	if !rankTestDBName.MatchString(name) {
		admin.Close()
		t.Fatal("invalid fixture database name")
	}
	ident := pgx.Identifier{name}.Sanitize()
	if _, e = admin.Exec(ctx, "CREATE DATABASE "+ident+" TEMPLATE template0"); e != nil {
		admin.Close()
		t.Fatal(e)
	}
	var db *pgxpool.Pool
	cleanup := func() {
		if db != nil {
			db.Close()
		}
		defer admin.Close()
		final, stop := context.WithTimeout(context.Background(), 8*time.Second)
		defer stop()
		var current string
		if e := admin.QueryRow(final, `SELECT current_database()`).Scan(&current); e != nil || current != "phara_tasks_fixture" || !rankTestDBName.MatchString(name) {
			t.Error("refused isolated fixture cleanup", e)
			return
		}
		if _, e := admin.Exec(final, "DROP DATABASE "+ident); e != nil {
			t.Error("drop exact isolated fixture database", e)
		}
	}
	selected := cfg.Copy()
	selected.ConnConfig.Database = name
	selected.ConnConfig.RuntimeParams["search_path"] = "public"
	db, e = pgxpool.NewWithConfig(ctx, selected)
	if e != nil {
		cleanup()
		t.Fatal(e)
	}
	var actual, schema string
	if e = db.QueryRow(ctx, `SELECT current_database(),current_schema()`).Scan(&actual, &schema); e != nil || actual != name || schema != "public" {
		cleanup()
		t.Fatal("wrong public migration fixture identity", e)
	}
	files, e := filepath.Glob("../../cmd/phara/migrations/*.sql")
	if e != nil || len(files) != 69 {
		cleanup()
		t.Fatal("expected exact numbered M069 inventory", len(files), e)
	}
	for i, file := range files[:67] {
		if !strings.HasPrefix(filepath.Base(file), fmt.Sprintf("%03d_", i+1)) {
			cleanup()
			t.Fatal("migration order", file)
		}
		b, e := os.ReadFile(file)
		if e != nil {
			cleanup()
			t.Fatal(e)
		}
		if i == 65 && bytes.Contains(b, []byte("\r\n")) {
			cleanup()
			t.Fatal("M066 must use exact committed LF body")
		}
		if _, e = db.Exec(ctx, string(b)); e != nil {
			cleanup()
			t.Fatal("historical migration", file, e)
		}
	}
	return db, cleanup
}

func applyRankM068Fixture(t *testing.T, ctx context.Context, db *pgxpool.Pool) {
	t.Helper()
	b, e := os.ReadFile("../../cmd/phara/migrations/068_workspace_ranked_order.sql")
	if e != nil {
		t.Fatal(e)
	}
	if bytes.Contains(b, []byte("\r\n")) {
		t.Fatal("M068 must use exact committed LF body")
	}
	if _, e = db.Exec(ctx, string(b)); e != nil {
		t.Fatal(e)
	}
	// Preserve the exact historical schema68 guard before adding voice tables.
	if e = pgx.BeginTxFunc(ctx, db, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SET LOCAL search_path=pg_catalog`); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, rankSchemaGuard)
		return err
	}); e != nil {
		t.Fatal("historical exact M068 rank catalog", e)
	}
	if e = CheckRankedSchema(ctx, db); e == nil {
		t.Fatal("ordinary M069 rank admitted old68")
	}
	b, e = os.ReadFile("../../cmd/phara/migrations/069_voice_owner_review.sql")
	if e != nil || bytes.Contains(b, []byte("\r\n")) {
		t.Fatal("exact M069 migration bytes", e)
	}
	if _, e = db.Exec(ctx, string(b)); e != nil {
		t.Fatal(e)
	}
	if e = CheckRankedSchema(ctx, db); e != nil {
		t.Fatal("exact rank catalog on M069 not admitted", e)
	}
}
