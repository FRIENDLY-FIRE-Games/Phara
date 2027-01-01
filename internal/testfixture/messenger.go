package testfixture

import (
	"context"
	"fmt"
	"github.com/jackc/pgx/v5/pgxpool"
	"os"
	"sync"
	"testing"
	"time"
)

const messengerFixtureLock int64 = 719780326240200

func validMessengerConfig(cfg *pgxpool.Config, nonce, prefix string) bool {
	if cfg == nil || cfg.ConnConfig == nil {
		return false
	}
	c := cfg.ConnConfig
	return c.Host == "127.0.0.1" && c.Port == 55433 && c.Database == "phara_messenger_fixture" && c.User == "phara_messenger_bootstrap" && len(c.Fallbacks) == 0 && noncePattern.MatchString(nonce) && prefixPattern.MatchString(prefix)
}

// FixedMessenger allocates only an absent fixed `messenger` in the dedicated CI
// cluster. Exact admin DB, loopback port, runtime role and random marker must
// all be present. Cleanup is identity/marker/OID-bound; never force-drop.
func FixedMessenger(t *testing.T, ctx context.Context, admin *pgxpool.Pool, cfg *pgxpool.Config, prefix string) (*pgxpool.Pool, func()) {
	t.Helper()
	nonce := os.Getenv("PHARA_FIXED_MESSENGER_FIXTURE_NONCE")
	if !validMessengerConfig(cfg, nonce, prefix) {
		t.Fatal("wrong dedicated fixed Messenger synthetic fixture")
	}
	c := cfg.ConnConfig
	ac := admin.Config().ConnConfig
	if ac.Host != c.Host || ac.Port != c.Port || ac.Database != c.Database || ac.User != c.User || len(ac.Fallbacks) != 0 {
		t.Fatal("fixed Messenger fixture admin connection mismatch")
	}
	conn, err := admin.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	release := func() { conn.Release() }
	guard := func(check context.Context) bool {
		var ok bool
		err := conn.QueryRow(check, `SELECT current_database()='phara_messenger_fixture' AND current_user='phara_messenger_bootstrap' AND session_user=current_user AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname=current_user AND rolcanlogin AND rolsuper) AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname='phara_messenger' AND oid<>10 AND rolcanlogin AND NOT rolinherit AND NOT rolsuper AND NOT rolcreatedb AND NOT rolcreaterole AND NOT rolreplication AND NOT rolbypassrls) AND NOT EXISTS(SELECT 1 FROM pg_auth_members WHERE member='phara_messenger'::regrole OR roleid='phara_messenger'::regrole) AND (SELECT count(*) FROM public.phara_fixed_messenger_fixture_marker)=1 AND EXISTS(SELECT 1 FROM public.phara_fixed_messenger_fixture_marker WHERE singleton AND nonce=$1)`, nonce).Scan(&ok)
		return err == nil && ok
	}
	if !guard(ctx) {
		release()
		t.Fatal("dedicated fixed Messenger cluster marker or role refused")
	}
	var locked bool
	if err = conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, messengerFixtureLock).Scan(&locked); err != nil || !locked {
		release()
		t.Fatal("fixed Messenger fixture is already in use", err)
	}
	unlock := func() {
		final, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		var ok bool
		if err := conn.QueryRow(final, `SELECT pg_advisory_unlock($1)`, messengerFixtureLock).Scan(&ok); err != nil || !ok {
			t.Error("fixed Messenger fixture lock refused", err)
		}
		release()
	}
	var absent bool
	if err = conn.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM pg_database WHERE datname='messenger')`).Scan(&absent); err != nil || !absent {
		unlock()
		t.Fatal("refusing pre-existing fixed messenger database", err)
	}
	if _, err = conn.Exec(ctx, `CREATE DATABASE messenger OWNER phara_messenger_bootstrap TEMPLATE template0`); err != nil {
		unlock()
		t.Fatal("create exact synthetic messenger", err)
	}
	marker := "phara-fixed-messenger-fixture:" + nonce + ":" + prefix
	// Both components are strictly validated above. No untrusted SQL source.
	if _, err = conn.Exec(ctx, `COMMENT ON DATABASE messenger IS '`+marker+`'`); err != nil {
		unlock()
		t.Fatal("could not mark new synthetic messenger; leave for disposable cluster cleanup", err)
	}
	var oid uint32
	if err = conn.QueryRow(ctx, `SELECT oid FROM pg_database WHERE datname='messenger' AND datdba='phara_messenger_bootstrap'::regrole AND shobj_description(oid,'pg_database')=$1`, marker).Scan(&oid); err != nil || oid == 0 {
		unlock()
		t.Fatal("new synthetic messenger identity unavailable", err)
	}
	// PostgreSQL native admin owns the database, runtime owns only public tables.
	// Bootstrap target connection exists only after marker/OID verification.
	targetAdmin := cfg.Copy()
	targetAdmin.ConnConfig.Database = "messenger"
	setup, err := pgxpool.NewWithConfig(ctx, targetAdmin)
	if err != nil {
		unlock()
		t.Fatal("connect new synthetic Messenger bootstrap", err)
	}
	var setupExact bool
	err = setup.QueryRow(ctx, `SELECT current_database()='messenger' AND current_user='phara_messenger_bootstrap' AND session_user=current_user AND EXISTS(SELECT 1 FROM pg_database WHERE oid=$1 AND datname=current_database() AND datdba=current_user::regrole AND shobj_description(oid,'pg_database')=$2)`, oid, marker).Scan(&setupExact)
	if err != nil || !setupExact {
		setup.Close()
		unlock()
		t.Fatal("wrong new synthetic Messenger bootstrap")
	}
	_, err = setup.Exec(ctx, `REVOKE ALL ON DATABASE messenger FROM PUBLIC; GRANT CONNECT ON DATABASE messenger TO phara_messenger; REVOKE CREATE ON SCHEMA public FROM PUBLIC; GRANT USAGE,CREATE ON SCHEMA public TO phara_messenger;`)
	setup.Close()
	if err != nil {
		unlock()
		t.Fatal("verify new synthetic Messenger grants", err)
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
			if !guard(final) || conn.QueryRow(final, `SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname='messenger' AND oid=$1 AND datdba='phara_messenger_bootstrap'::regrole AND shobj_description(oid,'pg_database')=$2)`, oid, marker).Scan(&same) != nil || !same {
				t.Error("refused cleanup of unverified fixed Messenger fixture")
				return
			}
			if _, err := conn.Exec(final, `DROP DATABASE messenger`); err != nil {
				t.Error("cleanup exact synthetic messenger", err)
			}
		})
	}
	selected := cfg.Copy()
	selected.ConnConfig.Database = "messenger"
	selected.ConnConfig.User = "phara_messenger"
	selected.ConnConfig.Password = runtimePassword
	selected.ConnConfig.RuntimeParams["search_path"] = "public"
	db, err = pgxpool.NewWithConfig(ctx, selected)
	if err != nil {
		cleanup()
		t.Fatal(err)
	}
	var exact bool
	if err = db.QueryRow(ctx, `SELECT current_database()='messenger' AND current_schema()='public' AND current_user='phara_messenger' AND session_user=current_user AND EXISTS(SELECT 1 FROM pg_database WHERE oid=$1 AND datname=current_database() AND datdba='phara_messenger_bootstrap'::regrole AND shobj_description(oid,'pg_database')=$2)`, oid, marker).Scan(&exact); err != nil || !exact {
		cleanup()
		t.Fatal(fmt.Errorf("fixed Messenger owner identity mismatch: %w", err))
	}
	t.Setenv("PHARA_MESSENGER_M010_APPROVAL", "548dd9d324a8488550ebe447ea35180020fbc6faf33693fe03f89af3040cefec")
	t.Setenv("PHARA_MESSENGER_M011_APPROVAL", "7ec3c13c692eea579dc85d47ed715b7b79893502ced8cbfde7efe5c1ee640882")
	t.Setenv("PHARA_MESSENGER_M012_APPROVAL", "3ed7f0cb1394091b119568eeb7d6512fd94fc56a6960c55b3c2e325e7e714f85")
	t.Setenv("PHARA_MESSENGER_M013_APPROVAL", "247bf7cf436f70b45f22f029f5a27ae59af1c4e3c0222213aefc6070ada714dd")
	return db, cleanup
}
