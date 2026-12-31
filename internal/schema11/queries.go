// Package schema11 holds exact, separately versioned Messenger11 catalogue queries.
package schema11

import (
	"context"
	"embed"
	"fmt"
	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
	"phara/internal/schema72"
	"strings"
)

//go:embed sql/*.query
var queries embed.FS

func Query(name string) (string, error) {
	raw, e := queries.ReadFile("sql/" + name)
	if e != nil {
		return "", e
	}
	var lines []string
	for _, line := range strings.Split(string(raw), "\n") {
		switch strings.TrimSpace(line) {
		case "BEGIN READ ONLY;", "COMMIT;", "SET LOCAL search_path=pg_catalog;":
			continue
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n"), nil
}

const MessengerVersion = 11

// Filled only from an independently isolated actual PostgreSQL measurement.
const CatalogPin = "7ec3c13c692eea579dc85d47ed715b7b79893502ced8cbfde7efe5c1ee640882"

func CheckTx(ctx context.Context, tx pgx.Tx, expected string) error {
	if tx == nil || len(CatalogPin) != 64 || !platform.ValidID(expected) {
		return fmt.Errorf("schema11 exact admission unavailable")
	}
	if _, e := tx.Exec(ctx, "SET LOCAL search_path=pg_catalog"); e != nil {
		return fmt.Errorf("schema11 catalogue context unavailable")
	}
	var ok bool
	if tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.messenger_platform_config WHERE singleton AND server_scope=$1::uuid)`, expected).Scan(&ok) != nil || !ok {
		return fmt.Errorf("schema11 current scope mismatch")
	}
	for _, x := range []struct{ name, pin string }{{"messenger-catalog11.query", CatalogPin}, {"messenger-quiet-catalog11.query", schema72.MessengerPin}} {
		q, e := Query(x.name)
		if e != nil {
			return e
		}
		var actual string
		if tx.QueryRow(ctx, q).Scan(&actual) != nil || actual != x.pin {
			return fmt.Errorf("schema11 exact catalogue mismatch")
		}
	}
	q, e := Query("messenger-acl11.query")
	if e != nil {
		return e
	}
	if tx.QueryRow(ctx, q).Scan(&ok) != nil || !ok {
		return fmt.Errorf("schema11 exact owner ACL mismatch")
	}
	if _, e = tx.Exec(ctx, "SET LOCAL search_path=public,pg_catalog"); e != nil {
		return fmt.Errorf("schema11 catalogue context unavailable")
	}
	return nil
}
func Check(ctx context.Context, db interface{}, expected string) error {
	if tx, ok := db.(pgx.Tx); ok {
		return CheckTx(ctx, tx, expected)
	}
	if conn, ok := db.(interface {
		BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error)
	}); ok {
		return pgx.BeginTxFunc(ctx, conn, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error { return CheckTx(ctx, tx, expected) })
	}
	return fmt.Errorf("schema11 admission transaction unavailable")
}

// RetirementSQL returns the exact reviewed recovery operation, not a catalog query body.
// This is used only by the isolated recovery test; ordinary admission never retires live state.
func RetirementSQL() (string, error) {
	raw, e := queries.ReadFile("sql/messenger-quiet-retire11.query")
	return string(raw), e
}
