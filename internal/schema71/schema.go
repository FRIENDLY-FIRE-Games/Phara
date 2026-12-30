// Package schema71 admits only the independently measured grouped M070/M071 schema.
package schema71

import (
	"context"
	_ "embed"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

const Version = 71
const VoicePin = "205c8fad7f4e5b34cd9db15911d817f8f464af6f990500f408a7233488b9cfd3"
const PresencePin = "86adf2faa62555a77d7671dc7d62b05257359ac11ce77529dd49b7be2ec24675"
const BoardPin = "41b8456c2aae0b83e1e65890efe65ad17fa8ef192039af5d8bb1cafce3621b01"
const MessengerPin = "67c59b82440cb163b54958454952a2401470826b98e2b9d0a58d3f8f520a4879"

//go:embed sql/voice-m069-catalog.query
var voiceCatalog string

//go:embed sql/voice-m069-owner-acl.query
var voiceACL69 string

//go:embed sql/workspace-voice-target-acl.query
var voiceACL71 string

//go:embed sql/workspace-historical-acl-69.query
var historical69 string

//go:embed sql/workspace-historical-acl-71.query
var historical71 string

//go:embed sql/presence-target-catalog.query
var presenceCatalog string

//go:embed sql/presence-target-acl.query
var presenceACL string

//go:embed sql/board-target-catalog.query
var boardCatalog string

//go:embed sql/board-target-acl.query
var boardACL string

// The exact measured read-only psql wrappers are embedded unchanged. Strip only
// their outer transaction and fixed search_path statements when already inside
// the existing migration or repeatable-read admission transaction.
func queryBody(raw string) string {
	lines := strings.Split(raw, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		switch strings.TrimSpace(line) {
		case "BEGIN READ ONLY;", "COMMIT;", "SET LOCAL search_path=pg_catalog;":
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}
func scope(ctx context.Context, tx pgx.Tx, public bool) error {
	sql := "SET LOCAL search_path=pg_catalog"
	if public {
		sql = "SET LOCAL search_path=public,pg_catalog"
	}
	if _, err := tx.Exec(ctx, sql); err != nil {
		return fmt.Errorf("schema catalog context unavailable")
	}
	return nil
}
func catalog(ctx context.Context, tx pgx.Tx, sql, pin, name string) error {
	var actual string
	if err := tx.QueryRow(ctx, queryBody(sql)).Scan(&actual); err != nil || actual != pin {
		return fmt.Errorf("%s catalog pin mismatch", name)
	}
	return nil
}
func acl(ctx context.Context, tx pgx.Tx, sql, name string) error {
	var ok bool
	if err := tx.QueryRow(ctx, queryBody(sql)).Scan(&ok); err != nil || !ok {
		return fmt.Errorf("%s owner ACL mismatch", name)
	}
	return nil
}
func history(ctx context.Context, tx pgx.Tx, sql string) error {
	if _, err := tx.Exec(ctx, queryBody(sql)); err != nil {
		return fmt.Errorf("historical M066/M068 ACL mismatch")
	}
	return nil
}
func CheckPredecessor(ctx context.Context, tx pgx.Tx) error {
	if err := scope(ctx, tx, true); err != nil {
		return err
	}
	if err := catalog(ctx, tx, voiceCatalog, VoicePin, "M069"); err != nil {
		return err
	}
	if err := acl(ctx, tx, voiceACL69, "M069"); err != nil {
		return err
	}
	if err := scope(ctx, tx, false); err != nil {
		return err
	}
	if err := history(ctx, tx, historical69); err != nil {
		return err
	}
	return scope(ctx, tx, true)
}
func CheckPresenceStep(ctx context.Context, tx pgx.Tx) error {
	if strings.Count(presenceACL, "generate_series(1,71)") != 1 {
		return fmt.Errorf("M070 ACL source drift")
	}
	if err := scope(ctx, tx, false); err != nil {
		return err
	}
	if err := catalog(ctx, tx, presenceCatalog, PresencePin, "M070"); err != nil {
		return err
	}
	if err := acl(ctx, tx, strings.Replace(presenceACL, "generate_series(1,71)", "generate_series(1,70)", 1), "M070"); err != nil {
		return err
	}
	return scope(ctx, tx, true)
}
func CheckTx(ctx context.Context, tx pgx.Tx) error {
	if err := scope(ctx, tx, true); err != nil {
		return err
	}
	if err := catalog(ctx, tx, voiceCatalog, VoicePin, "M069"); err != nil {
		return err
	}
	if err := acl(ctx, tx, voiceACL71, "M069"); err != nil {
		return err
	}
	if err := scope(ctx, tx, false); err != nil {
		return err
	}
	if err := history(ctx, tx, historical71); err != nil {
		return err
	}
	if err := catalog(ctx, tx, presenceCatalog, PresencePin, "M070"); err != nil {
		return err
	}
	if err := acl(ctx, tx, presenceACL, "M070"); err != nil {
		return err
	}
	if err := catalog(ctx, tx, boardCatalog, BoardPin, "M071"); err != nil {
		return err
	}
	if err := acl(ctx, tx, boardACL, "M071"); err != nil {
		return err
	}
	return scope(ctx, tx, true)
}
func Check(ctx context.Context, db interface{}) error {
	if tx, ok := db.(pgx.Tx); ok {
		return CheckTx(ctx, tx)
	}
	if conn, ok := db.(interface {
		BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error)
	}); ok {
		return pgx.BeginTxFunc(ctx, conn, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error { return CheckTx(ctx, tx) })
	}
	return fmt.Errorf("schema71 admission transaction unavailable")
}
