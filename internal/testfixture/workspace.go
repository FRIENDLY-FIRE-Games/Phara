// Package testfixture is used only by the protected synthetic PostgreSQL tests.
// It never changes application admission or accepts a production connection.
package testfixture

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

var noncePattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
var prefixPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,24}$`)

const fixtureLock int64 = 719780326240199
const runtimePassword = "fixture"

func validConfig(cfg *pgxpool.Config, nonce, prefix string) bool {
	if cfg == nil || cfg.ConnConfig == nil {
		return false
	}
	c := cfg.ConnConfig
	return c.Host == "127.0.0.1" && c.Port == 55432 && c.Database == "phara_tasks_fixture" && c.User == "phara_cluster_admin" && len(c.Fallbacks) == 0 && noncePattern.MatchString(nonce) && prefixPattern.MatchString(prefix)
}

// FixedWorkspace allocates only an absent fixed `phara` in the dedicated CI
// cluster. Exact admin DB, loopback port, runtime role and random marker must
// all be present. Cleanup is identity/marker/OID-bound; never force-drop.
func FixedWorkspace(t *testing.T, ctx context.Context, admin *pgxpool.Pool, cfg *pgxpool.Config, prefix string) (*pgxpool.Pool, func()) {
	t.Helper()
	nonce := os.Getenv("PHARA_FIXED_WORKSPACE_FIXTURE_NONCE")
	if !validConfig(cfg, nonce, prefix) {
		t.Fatal("wrong dedicated fixed Workspace synthetic fixture")
	}
	c := cfg.ConnConfig
	ac := admin.Config().ConnConfig
	if ac.Host != c.Host || ac.Port != c.Port || ac.Database != c.Database || ac.User != c.User || len(ac.Fallbacks) != 0 {
		t.Fatal("fixed Workspace fixture admin connection mismatch")
	}
	conn, err := admin.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	release := func() { conn.Release() }
	guard := func(check context.Context) bool {
		var ok bool
		err := conn.QueryRow(check, `SELECT current_database()='phara_tasks_fixture' AND current_user='phara_cluster_admin' AND session_user=current_user AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname=current_user AND rolcanlogin AND rolsuper) AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname='phara' AND rolcanlogin AND NOT rolsuper AND NOT rolcreatedb AND NOT rolcreaterole AND NOT rolreplication AND NOT rolbypassrls) AND NOT EXISTS(SELECT 1 FROM pg_auth_members WHERE member='phara'::regrole) AND (SELECT count(*) FROM public.phara_fixed_fixture_marker)=1 AND EXISTS(SELECT 1 FROM public.phara_fixed_fixture_marker WHERE singleton AND nonce=$1)`, nonce).Scan(&ok)
		return err == nil && ok
	}
	if !guard(ctx) {
		release()
		t.Fatal("dedicated fixed Workspace cluster marker or role refused")
	}
	var locked bool
	if err = conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, fixtureLock).Scan(&locked); err != nil || !locked {
		release()
		t.Fatal("fixed Workspace fixture is already in use", err)
	}
	unlock := func() {
		final, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		var ok bool
		if err := conn.QueryRow(final, `SELECT pg_advisory_unlock($1)`, fixtureLock).Scan(&ok); err != nil || !ok {
			t.Error("fixed Workspace fixture lock refused", err)
		}
		release()
	}
	var absent bool
	if err = conn.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM pg_database WHERE datname='phara')`).Scan(&absent); err != nil || !absent {
		unlock()
		t.Fatal("refusing pre-existing fixed phara database", err)
	}
	if _, err = conn.Exec(ctx, `CREATE DATABASE phara OWNER phara TEMPLATE template0`); err != nil {
		unlock()
		t.Fatal("create exact synthetic phara", err)
	}
	marker := "phara-fixed-fixture:" + nonce + ":" + prefix
	// Both components are strictly validated above. No untrusted SQL source.
	if _, err = conn.Exec(ctx, `COMMENT ON DATABASE phara IS '`+marker+`'`); err != nil {
		unlock()
		t.Fatal("could not mark new synthetic phara; leave for disposable cluster cleanup", err)
	}
	var oid uint32
	if err = conn.QueryRow(ctx, `SELECT oid FROM pg_database WHERE datname='phara' AND datdba='phara'::regrole AND shobj_description(oid,'pg_database')=$1`, marker).Scan(&oid); err != nil || oid == 0 {
		unlock()
		t.Fatal("new synthetic phara identity unavailable", err)
	}
	var db *pgxpool.Pool
	var once sync.Once
	cleanup := func() {
		once.Do(func() {
			defer unlock()
			if db != nil {
				db.Close()
			}
			final, stop := context.WithTimeout(context.Background(), 8*time.Second)
			defer stop()
			var same bool
			if !guard(final) || conn.QueryRow(final, `SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname='phara' AND oid=$1 AND datdba='phara'::regrole AND shobj_description(oid,'pg_database')=$2)`, oid, marker).Scan(&same) != nil || !same {
				t.Error("refused cleanup of unverified fixed Workspace fixture")
				return
			}
			if _, err := conn.Exec(final, `DROP DATABASE phara`); err != nil {
				t.Error("cleanup exact synthetic phara", err)
			}
		})
	}
	selected := cfg.Copy()
	selected.ConnConfig.Database = "phara"
	selected.ConnConfig.User = "phara"
	selected.ConnConfig.Password = runtimePassword
	selected.ConnConfig.RuntimeParams["search_path"] = "public"
	db, err = pgxpool.NewWithConfig(ctx, selected)
	if err != nil {
		cleanup()
		t.Fatal(err)
	}
	var exact bool
	if err = db.QueryRow(ctx, `SELECT current_database()='phara' AND current_schema()='public' AND current_user='phara' AND session_user=current_user AND EXISTS(SELECT 1 FROM pg_database WHERE oid=$1 AND datname=current_database() AND datdba=current_user::regrole AND shobj_description(oid,'pg_database')=$2)`, oid, marker).Scan(&exact); err != nil || !exact {
		cleanup()
		t.Fatal(fmt.Errorf("fixed Workspace owner identity mismatch: %w", err))
	}
	t.Setenv("PHARA_WORKSPACE_M072_APPROVAL", "31efc5fc5ad381626918c9e441429f1a5278702a377437ce55f1c92acbe3df02")
	t.Setenv("PHARA_WORKSPACE_M073_APPROVAL", "be31089e4528cadb32e32f4ade38bbe1215e8b8ad0bd01afa23720c26d36aa78")
	t.Setenv("PHARA_WORKSPACE_M074_APPROVAL", "f99ed3ede4cff15890fb6576f29ca1abd47ea9ffb7f85c2e5620fc01e0fc3149")
	t.Setenv("PHARA_WORKSPACE_M075_APPROVAL", "608fe516facfc63c2099f8f5aea195532e58029a8a4d96f6f6dc7d73cdc138df")
	return db, cleanup
}
