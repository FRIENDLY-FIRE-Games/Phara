//go:build !phara_voice_m069_review

package main

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/schema75"
)

// Only the existing fixed nonce-bound, local disposable Workspace fixture.
func TestCalendarSequencePinPG(t *testing.T) {
	dsn := os.Getenv("PHARA_TEST_TASKS_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires dedicated local Workspace synthetic fixture")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	admin, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	db, cleanup := newMigrationFixtureDB(t, ctx, admin, cfg.Copy(), "calendar_seq")
	defer cleanup()
	if err := migrate(ctx, db); err != nil {
		t.Fatal("actual M075 migration", err)
	}
	if err := schema75.CheckOwner(ctx, db); err != nil {
		t.Fatal("actual identity sequence admission", err)
	}
	for _, ddl := range []string{
		"ALTER SEQUENCE public.phara_calendar_categories_id_seq INCREMENT BY 2",
		"ALTER SEQUENCE public.phara_calendar_items_id_seq CACHE 2",
		"ALTER SEQUENCE public.phara_calendar_blocks_id_seq CYCLE",
	} {
		tx, err := db.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = tx.Exec(ctx, ddl); err != nil {
			_ = tx.Rollback(ctx)
			t.Fatal("synthetic sequence drift mutation", err)
		}
		err = schema75.CheckOwnerTx(ctx, tx)
		if rollbackErr := tx.Rollback(ctx); rollbackErr != nil {
			t.Fatal(rollbackErr)
		}
		if err == nil || !strings.Contains(err.Error(), "calendar-sequences75.query") {
			t.Fatalf("semantic sequence pin did not independently refuse %s: %v", ddl, err)
		}
		if err := schema75.CheckOwner(ctx, db); err != nil {
			t.Fatal("clean exact schema no longer admitted after fixture rollback", err)
		}
	}
	// A real identity state advance is durable data, not a schema drift.
	if _, err := db.Exec(ctx, "INSERT INTO public.phara_calendar_categories(name,color) VALUES('Synthetic sequence proof','#123456')"); err != nil {
		t.Fatal(err)
	}
	if err := schema75.CheckOwner(ctx, db); err != nil {
		t.Fatal("legitimate sequence state advance refused", err)
	}
}
