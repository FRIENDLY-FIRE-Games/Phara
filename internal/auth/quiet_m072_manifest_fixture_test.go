//go:build phara_quiet_schema_fixture

package auth

import (
	"context"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"os"
	"phara/internal/schema71"
	"testing"
	"time"
)

// Read-only measurement only, never an approved compiled pin. Target fixture
// uses exact canonical DB/schema names but internal-only unique hostname and scope.
func TestM072OwnerManifestSynthetic(t *testing.T) {
	if os.Getenv("PHARA_QUIET_SCHEMA_SYNTHETIC") != "1" {
		t.Skip("explicit isolated synthetic pair only")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	c, e := pgxpool.ParseConfig(os.Getenv("PHARA_M072_OWNER_DSN"))
	if e != nil || c.ConnConfig.Host != "quiet-m072-owner" || c.ConnConfig.Database != "phara" || c.ConnConfig.User != "phara" || len(c.ConnConfig.Fallbacks) != 0 {
		t.Fatal("wrong isolated owner address")
	}
	c.MaxConns = 1
	pool, e := pgxpool.NewWithConfig(ctx, c)
	if e != nil {
		t.Fatal("owner fixture pool failed")
	}
	defer pool.Close()
	const scope = "72727272-7272-4272-8272-727272727272"
	var ok bool
	if e = pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.phara_platform_config WHERE singleton AND server_scope=$1::uuid) AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname=current_user AND oid<>10 AND rolcanlogin AND NOT(rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls)) AND NOT EXISTS(SELECT 1 FROM pg_auth_members WHERE member=current_user::regrole OR roleid=current_user::regrole)`, scope).Scan(&ok); e != nil || !ok {
		t.Fatal("fixture owner scope or role mismatch")
	}
	if schema71.Check(ctx, pool) == nil {
		t.Fatal("old ordinary71 binary accepted future schema")
	}
	tx, e := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if e != nil {
		t.Fatal("fixture readonly tx failed")
	}
	defer tx.Rollback(ctx)
	digest, e := ownerPresenceManifestInTxReview(ctx, tx, 72, scope, "phara")
	if e != nil || len(digest) != 64 {
		t.Fatal("owner72 private manifest rejected")
	}
	if e = tx.Commit(ctx); e != nil {
		t.Fatal("fixture manifest commit failed")
	}
	t.Logf("MEASURED_OWNER72=%s", digest)
}
