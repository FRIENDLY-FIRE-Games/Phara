//go:build phara_presence_m072_fixture

package main

import (
	"context"
	"github.com/jackc/pgx/v5/pgxpool"
	"os"
	"phara/internal/auth"
	"phara/internal/messenger"
	"phara/internal/schema71"
	"phara/internal/schema72"
	"strings"
	"testing"
	"time"
)

// Exact empty disposable PG roles and no default route. Current normal
// migrations, not the old unnumbered presence/DND fixture or live data.
func TestPresenceM072PrivateTransport(t *testing.T) {
	if os.Getenv("PHARA_TEST_PRESENCE_OWNER_URL") == "" {
		t.Skip("requires exact disposable M072/10 databases")
	}
	if os.Getenv("PHARA_LOCAL_SYNTHETIC") != "1" || os.Getenv("PHARA_PRESENCE_M072_FIXTURE") != "1" {
		t.Fatal("not disposable fixture")
	}
	route, e := os.ReadFile("/proc/net/route")
	if e != nil {
		t.Fatal("isolated Linux fixture only", e)
	}
	for _, line := range strings.Split(string(route), "\n") {
		f := strings.Fields(line)
		if len(f) > 1 && f[1] == "00000000" {
			t.Fatal("unexpected default IPv4 route")
		}
	}
	if raw, e := os.ReadFile("/proc/net/ipv6_route"); e == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			f := strings.Fields(line)
			if len(f) >= 10 && f[0] == strings.Repeat("0", 32) && f[1] == "00" && f[9] != "lo" {
				t.Fatal("unexpected default IPv6 route")
			}
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 70*time.Second)
	defer cancel()
	pool := func(env, host, name, user string) *pgxpool.Pool {
		t.Helper()
		cfg, e := pgxpool.ParseConfig(os.Getenv(env))
		if e != nil || cfg.ConnConfig.Host != host || cfg.ConnConfig.Port != 5432 || cfg.ConnConfig.Database != name || cfg.ConnConfig.User != user || len(cfg.ConnConfig.Fallbacks) != 0 {
			t.Fatal("wrong synthetic role/database")
		}
		p, e := pgxpool.NewWithConfig(ctx, cfg)
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(p.Close)
		var n, u, schema string
		var empty, ordinary bool
		if e = p.QueryRow(ctx, `SELECT current_database(),current_user,current_schema(),NOT EXISTS(SELECT 1 FROM pg_tables WHERE schemaname='public'),EXISTS(SELECT 1 FROM pg_roles WHERE rolname=current_user AND NOT rolsuper AND NOT rolcreatedb AND NOT rolcreaterole AND NOT rolreplication AND NOT rolbypassrls)`).Scan(&n, &u, &schema, &empty, &ordinary); e != nil || n != name || u != user || schema != "public" || !empty || !ordinary {
			t.Fatal("wrong empty ordinary fixture", e)
		}
		return p
	}
	owner := pool("PHARA_TEST_PRESENCE_OWNER_URL", "owner-postgres", "phara", "phara")
	msg := pool("PHARA_TEST_PRESENCE_MESSENGER_URL", "messenger-postgres", "messenger", "phara_messenger")
	t.Setenv("PHARA_WORKSPACE_M069_APPROVAL", schema71.VoicePin)
	t.Setenv("PHARA_WORKSPACE_M070_APPROVAL", schema71.PresencePin)
	t.Setenv("PHARA_WORKSPACE_M071_APPROVAL", schema71.BoardPin)
	t.Setenv("PHARA_WORKSPACE_M072_APPROVAL", schema72.OwnerPin)
	t.Setenv("PHARA_MESSENGER_M010_APPROVAL", schema72.MessengerPin)
	if e = requireVoiceM069MigrationApproval(ctx, owner); e != nil {
		t.Fatal(e)
	}
	if e = migrate(ctx, owner); e != nil {
		t.Fatal(e)
	}
	if e = checkSchema(ctx, owner); e != nil {
		t.Fatal(e)
	}
	var scope string
	if e = owner.QueryRow(ctx, `SELECT server_scope::text FROM phara_platform_config WHERE singleton`).Scan(&scope); e != nil {
		t.Fatal(e)
	}
	store := messenger.Store{DB: msg, Scope: scope}
	if e = store.Migrate(ctx); e != nil {
		t.Fatal(e)
	}
	var exact bool
	if e = msg.QueryRow(ctx, `SELECT array_agg(version ORDER BY version)=ARRAY(SELECT generate_series(1,10)) FROM messenger_schema_migrations`).Scan(&exact); e != nil || !exact {
		t.Fatal("Messenger exact ledger", e)
	}
	f := auth.NewPresenceM072Fixture(t, ctx, owner, scope)
	messenger.RunPresenceM072TransportFixture(t, ctx, store, f)
	if e = checkSchema(ctx, owner); e != nil {
		t.Fatal(e)
	}
	if e = store.Ready(ctx); e != nil {
		t.Fatal(e)
	}
}
