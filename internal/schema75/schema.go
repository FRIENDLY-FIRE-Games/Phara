// Package schema75 adds the calendar tables after the admitted schema74 owner.
// It does not authorize any live maintenance by itself.
package schema75

import (
	"context"
	"crypto/sha256"
	"embed"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"phara/internal/schema71"
	"phara/internal/schema73"
	"phara/internal/schema74"
)

const OwnerVersion = 75
const MigrationPin = "608fe516facfc63c2099f8f5aea195532e58029a8a4d96f6f6dc7d73cdc138df"

// CatalogPin comes from a reviewed isolated application. Empty never admits.
const CatalogPin = "780d8f5dffd8eca600ed5e45ca3ee40b4ae26ed4d848b8cdc2d1aefff878c477"

//go:embed sql/*.query sql/*.sql
var queries embed.FS

func query(name string) (string, error) {
	raw, err := queries.ReadFile("sql/" + name)
	if err != nil {
		return "", err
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

func digest(ctx context.Context, tx pgx.Tx, name, pin string) error {
	q, err := query(name)
	if err != nil {
		return err
	}
	var actual string
	if err = tx.QueryRow(ctx, q).Scan(&actual); err != nil {
		return fmt.Errorf("schema75 catalogue query %s: %w", name, err)
	}
	if actual != pin {
		return fmt.Errorf("schema75 catalogue mismatch: %s (actual %s)", name, actual)
	}
	return nil
}

func acl(ctx context.Context, tx pgx.Tx, name string) error {
	q, err := query(name)
	if err != nil {
		return err
	}
	var valid bool
	if err = tx.QueryRow(ctx, q).Scan(&valid); err != nil || !valid {
		return fmt.Errorf("schema75 ACL mismatch: %s", name)
	}
	return nil
}

// CheckOwnerTx repeats the schema74 admission for ledger 75 and checks the calendar tables.
func CheckOwnerTx(ctx context.Context, tx pgx.Tx) error {
	if tx == nil {
		return fmt.Errorf("schema75 owner transaction unavailable")
	}
	if _, err := tx.Exec(ctx, "SET LOCAL search_path=public,pg_catalog"); err != nil {
		return err
	}
	if err := digest(ctx, tx, "prior-voice-m069-catalog.query", schema71.VoicePin); err != nil {
		return err
	}
	if err := acl(ctx, tx, "voice-target75-acl.query"); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "SET LOCAL search_path=pg_catalog"); err != nil {
		return err
	}
	historical, err := query("historical-target75-acl.query")
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, historical); err != nil {
		return err
	}
	if err = digest(ctx, tx, "prior-board-target-catalog.query", schema71.BoardPin); err != nil {
		return err
	}
	if err = acl(ctx, tx, "board-target75-acl.query"); err != nil {
		return err
	}
	if err = digest(ctx, tx, "owner-catalog75.query", schema73.OwnerPin); err != nil {
		return err
	}
	if err = acl(ctx, tx, "auth-settings75.query"); err != nil {
		return err
	}
	if err = digest(ctx, tx, "calendar-catalog75.query", CatalogPin); err != nil {
		return err
	}
	if err = acl(ctx, tx, "calendar-sequences75.query"); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "SET LOCAL search_path=public,pg_catalog")
	return err
}

type beginner interface {
	BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error)
}

func CheckOwner(ctx context.Context, db beginner) error {
	if db == nil {
		return fmt.Errorf("schema75 owner DB unavailable")
	}
	options := pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}
	return pgx.BeginTxFunc(ctx, db, options, func(tx pgx.Tx) error { return CheckOwnerTx(ctx, tx) })
}

func MigrateOwnerTx(ctx context.Context, tx pgx.Tx, approval string) error {
	if tx == nil || approval != MigrationPin {
		return fmt.Errorf("M075 requires separately reviewed maintenance approval")
	}
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(719780326240143)"); err != nil {
		return err
	}
	if err := schema74.CheckOwnerTx(ctx, tx); err != nil {
		return err
	}
	raw, err := queries.ReadFile("sql/075_calendar.sql")
	if err != nil {
		return err
	}
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != MigrationPin {
		return fmt.Errorf("M075 migration bytes mismatch")
	}
	if _, err = tx.Exec(ctx, string(raw)); err != nil {
		return err
	}
	return CheckOwnerTx(ctx, tx)
}
