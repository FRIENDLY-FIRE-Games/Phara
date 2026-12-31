//go:build phara_quiet_schema_fixture

package messenger

import (
	"context"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"os"
	"testing"
	"time"
)

func TestM010MessengerManifestSynthetic(t *testing.T) {
	if os.Getenv("PHARA_QUIET_SCHEMA_SYNTHETIC") != "1" {
		t.Skip("explicit isolated synthetic pair only")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	c, e := pgxpool.ParseConfig(os.Getenv("PHARA_M010_MESSENGER_DSN"))
	if e != nil || c.ConnConfig.Host != "quiet-m010-messenger" || c.ConnConfig.Database != "messenger" || c.ConnConfig.User != "phara_messenger" || len(c.ConnConfig.Fallbacks) != 0 {
		t.Fatal("wrong isolated Messenger address")
	}
	c.MaxConns = 1
	pool, e := pgxpool.NewWithConfig(ctx, c)
	if e != nil {
		t.Fatal("Messenger fixture pool failed")
	}
	defer pool.Close()
	const scope = "72727272-7272-4272-8272-727272727272"
	var ok bool
	if e = pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.messenger_platform_config WHERE singleton AND server_scope=$1::uuid) AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname=current_user AND rolcanlogin AND NOT(rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls)) AND EXISTS(SELECT 1 FROM pg_database d JOIN pg_roles r ON r.oid=d.datdba WHERE d.datname=current_database() AND r.rolname='phara_messenger_bootstrap')`, scope).Scan(&ok); e != nil || !ok {
		t.Fatal("fixture Messenger scope or role mismatch")
	}
	s := Store{DB: pool, Scope: scope}
	if s.Ready(ctx) == nil {
		t.Fatal("old ordinary9 binary accepted future schema")
	}
	tx, e := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if e != nil {
		t.Fatal("fixture readonly tx failed")
	}
	defer tx.Rollback(ctx)
	digest, e := s.mentionManifestInTxReview(ctx, tx, 10)
	if e != nil || len(digest) != 64 {
		t.Fatal("Messenger10 private manifest rejected")
	}
	if e = tx.Commit(ctx); e != nil {
		t.Fatal("fixture manifest commit failed")
	}
	t.Logf("MEASURED_MESSENGER10=%s", digest)
}
