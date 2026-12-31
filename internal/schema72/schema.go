// Package schema72 is the proposed exact ordinary 72/10 measured catalogue boundary.
// This does not start the new quiet runtime or advertise a DND capability.
package schema72

import (
	"context"
	"embed"
	"fmt"
	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
	"phara/internal/schema71"
	"strings"
)

const OwnerVersion = 72
const MessengerVersion = 10
const OwnerPin = "31efc5fc5ad381626918c9e441429f1a5278702a377437ce55f1c92acbe3df02"
const MessengerPin = "548dd9d324a8488550ebe447ea35180020fbc6faf33693fe03f89af3040cefec"

//go:embed sql/*.query
var queries embed.FS

func body(name string) (string, error) {
	raw, e := queries.ReadFile("sql/" + name)
	if e != nil {
		return "", fmt.Errorf("exact schema72 query unavailable")
	}
	lines := strings.Split(string(raw), "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		switch strings.TrimSpace(line) {
		case "BEGIN READ ONLY;", "COMMIT;", "SET LOCAL search_path=pg_catalog;":
			continue
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n"), nil
}
func scope(ctx context.Context, tx pgx.Tx, public bool) error {
	sql := "SET LOCAL search_path=pg_catalog"
	if public {
		sql = "SET LOCAL search_path=public,pg_catalog"
	}
	if _, e := tx.Exec(ctx, sql); e != nil {
		return fmt.Errorf("schema72 catalogue context unavailable")
	}
	return nil
}
func digest(ctx context.Context, tx pgx.Tx, name, pin string) error {
	sql, e := body(name)
	if e != nil {
		return e
	}
	var actual string
	if tx.QueryRow(ctx, sql).Scan(&actual) != nil || actual != pin {
		return fmt.Errorf("schema72 exact catalogue mismatch")
	}
	return nil
}
func acl(ctx context.Context, tx pgx.Tx, name string) error {
	sql, e := body(name)
	if e != nil {
		return e
	}
	var ok bool
	if tx.QueryRow(ctx, sql).Scan(&ok) != nil || !ok {
		return fmt.Errorf("schema72 exact owner ACL mismatch")
	}
	return nil
}
func hist(ctx context.Context, tx pgx.Tx, name string) error {
	sql, e := body(name)
	if e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, sql); e != nil {
		return fmt.Errorf("schema72 historical ACL mismatch")
	}
	return nil
}
func CheckOwnerPredecessor(ctx context.Context, tx pgx.Tx) error { return schema71.CheckTx(ctx, tx) }
func CheckOwnerTx(ctx context.Context, tx pgx.Tx) error {
	if tx == nil {
		return fmt.Errorf("schema72 transaction unavailable")
	}
	if e := scope(ctx, tx, true); e != nil {
		return e
	}
	if e := digest(ctx, tx, "prior-voice-m069-catalog.query", schema71.VoicePin); e != nil {
		return e
	}
	if e := acl(ctx, tx, "voice-target72-acl.query"); e != nil {
		return e
	}
	if e := scope(ctx, tx, false); e != nil {
		return e
	}
	if e := hist(ctx, tx, "historical-target72-acl.query"); e != nil {
		return e
	}
	if e := digest(ctx, tx, "prior-board-target-catalog.query", schema71.BoardPin); e != nil {
		return e
	}
	if e := acl(ctx, tx, "board-target72-acl.query"); e != nil {
		return e
	}
	if e := digest(ctx, tx, "owner-catalog.query", OwnerPin); e != nil {
		return e
	}
	return scope(ctx, tx, true)
}
func CheckOwner(ctx context.Context, db interface{}) error { return check(ctx, db, CheckOwnerTx) }
func check(ctx context.Context, db interface{}, fn func(context.Context, pgx.Tx) error) error {
	if tx, ok := db.(pgx.Tx); ok {
		return fn(ctx, tx)
	}
	if conn, ok := db.(interface {
		BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error)
	}); ok {
		return pgx.BeginTxFunc(ctx, conn, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error { return fn(ctx, tx) })
	}
	return fmt.Errorf("schema72 admission transaction unavailable")
}
func messengerScope(ctx context.Context, tx pgx.Tx, expected string) error {
	var ok bool
	if !platform.ValidID(expected) || tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.messenger_platform_config WHERE singleton AND server_scope=$1::uuid)`, expected).Scan(&ok) != nil || !ok {
		return fmt.Errorf("schema10 current scope mismatch")
	}
	return nil
}
func CheckMessengerPredecessor(ctx context.Context, tx pgx.Tx, expected string) error {
	if e := scope(ctx, tx, false); e != nil {
		return e
	}
	if e := messengerScope(ctx, tx, expected); e != nil {
		return e
	}
	if e := digest(ctx, tx, "prior-messenger-nine-catalog.query", schema71.MessengerPin); e != nil {
		return e
	}
	if e := acl(ctx, tx, "prior-messenger-nine-acl.query"); e != nil {
		return e
	}
	return scope(ctx, tx, true)
}
func CheckMessengerTx(ctx context.Context, tx pgx.Tx, expected string) error {
	if tx == nil {
		return fmt.Errorf("schema10 transaction unavailable")
	}
	if e := scope(ctx, tx, false); e != nil {
		return e
	}
	if e := messengerScope(ctx, tx, expected); e != nil {
		return e
	}
	if e := digest(ctx, tx, "messenger-prior-shape10.query", schema71.MessengerPin); e != nil {
		return e
	}
	if e := acl(ctx, tx, "messenger-prior-acl10.query"); e != nil {
		return e
	}
	if e := digest(ctx, tx, "messenger-catalog.query", MessengerPin); e != nil {
		return e
	}
	return scope(ctx, tx, true)
}
func CheckMessenger(ctx context.Context, db interface{}, expected string) error {
	return check(ctx, db, func(ctx context.Context, tx pgx.Tx) error { return CheckMessengerTx(ctx, tx, expected) })
}
