package auth

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/schema71"
	"phara/internal/schema72"
	"phara/internal/schema73"
	"phara/internal/schema74"
	"phara/internal/schema75"
	"phara/internal/testfixture"
)

// Real public M068 domain regression with exact current ledger on a fresh
// marker-bound fixed synthetic Workspace, preserving the historical checks.
func newRankDomainFixture(t *testing.T, ctx context.Context, scope string) (*pgxpool.Pool, func()) {
	t.Helper()
	if scope != "rail" && scope != "tree" && scope != "kanban" {
		t.Fatal("wrong rank fixture scope")
	}
	dsn := os.Getenv("PHARA_TEST_TASKS_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires exact local PostgreSQL fixture")
	}
	cfg, e := pgxpool.ParseConfig(dsn)
	if e != nil {
		t.Fatal(e)
	}
	admin, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		t.Fatal(e)
	}
	db, release := testfixture.FixedWorkspace(t, ctx, admin, cfg, "rank_"+scope)
	cleanup := func() { release(); admin.Close() }
	files, e := filepath.Glob("../../cmd/phara/migrations/*.sql")
	if e != nil || len(files) != 72 {
		cleanup()
		t.Fatal("expected exact registered migration inventory", len(files), e)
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
	if rankFixtureSchemaVersion == 69 {
		if e = CheckRankedSchema(ctx, db); e != nil {
			t.Fatal("exact historical rank catalog on M069 not admitted", e)
		}
		return
	}
	if e = CheckRankedSchema(ctx, db); e == nil {
		t.Fatal("ordinary current rank admitted old69")
	}
	for _, name := range []string{"070_presence_status.sql", "071_visual_board_r0.sql"} {
		b, e = os.ReadFile("../../cmd/phara/migrations/" + name)
		if e != nil || bytes.Contains(b, []byte("\r\n")) {
			t.Fatal("exact grouped migration bytes", name, e)
		}
		// M071 uses SET LOCAL; the actual registered CLI and atomic transition are
		// independently tested by the fixed normal browser/paired migration gates.
		if e = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error { _, err := tx.Exec(ctx, string(b)); return err }); e != nil {
			t.Fatal("grouped current fixture", name, e)
		}
	}
	if e = schema71.Check(ctx, db); e != nil {
		t.Fatal("exact grouped schema not admitted", e)
	}
	if rankFixtureSchemaVersion != schema75.OwnerVersion {
		t.Fatal("unrecognized current rank fixture version")
	}
	if e = CheckRankedSchema(ctx, db); e == nil {
		t.Fatal("ordinary current rank admitted old71")
	}
	b, e = os.ReadFile("../../cmd/phara/migrations/072_quiet_authority.sql")
	if e != nil || bytes.Contains(b, []byte("\r\n")) {
		t.Fatal("exact M072 migration bytes", e)
	}
	// The fixed marker-bound fixture alone exercises the exact registered SQL.
	// The normal CLI approval interlock is independently tested, never bypassed.
	if e = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error { _, err := tx.Exec(ctx, string(b)); return err }); e != nil {
		t.Fatal("current fixture M072", e)
	}
	if e = schema72.CheckOwner(ctx, db); e != nil {
		t.Fatal("exact historical schema72 not admitted", e)
	}
	if e = CheckRankedSchema(ctx, db); e == nil {
		t.Fatal("ordinary current rank admitted old72")
	}
	if e = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error { return schema73.MigrateOwnerTx(ctx, tx, schema73.OwnerPin) }); e != nil {
		t.Fatal("marker-bound exact M073 fixture", e)
	}
	if e = CheckRankedSchema(ctx,db);e==nil{t.Fatal("ordinary current rank admitted old73")}
	if e = pgx.BeginFunc(ctx,db,func(tx pgx.Tx)error{return schema74.MigrateOwnerTx(ctx,tx,schema74.MigrationPin)});e!=nil{t.Fatal("marker-bound exact M074 fixture",e)}
	if e = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error { return schema75.MigrateOwnerTx(ctx, tx, schema75.MigrationPin) }); e != nil {
		t.Fatal("marker-bound exact M075 fixture", e)
	}
	if e = schema75.CheckOwner(ctx, db); e != nil {
		t.Fatal("exact current schema75 not admitted", e)
	}
	if e = CheckRankedSchema(ctx, db); e != nil {
		t.Fatal("exact rank catalog on M075 not admitted", e)
	}
}
