// Package fencecommit is the shared owner transaction append boundary for
// exact durable quiet fence wire events. No worker, network, generic webhook
// allowlist, or callback can append without the actual owner transaction.
package fencecommit

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
)

var ErrCommit = errors.New("durable owner fence append rejected")

func Insert(ctx context.Context, tx pgx.Tx, scope, inc string, kind platform.QuietFenceKind, recipient, generation int64) (string, error) {
	if tx == nil || !platform.ValidID(scope) || !platform.ValidID(inc) || generation < 1 || !(kind == platform.QuietFenceGlobal && recipient == 0 || kind == platform.QuietFenceRecipient && recipient > 0) {
		return "", ErrCommit
	}
	id := platform.RandomID()
	row, e := tx.Exec(ctx, `INSERT INTO phara_draft_quiet_fence_outbox(event_id,server_scope,incarnation,kind,recipient_id,generation) VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5,$6)`, id, scope, inc, string(kind), recipient, generation)
	if e != nil {
		return "", e
	}
	if row.RowsAffected() != 1 {
		return "", ErrCommit
	}
	return id, nil
}

// LegacyAllowed is the exact read-only schema-mode predicate shared by old
// quiet-only mutations and tagged startup. The explicit effective mapping
// table alone prohibits legacy interpretation of the same generation wire.
// A missing/failed catalog read is a denial, not an optional feature guess.
func LegacyAllowed(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}) error {
	var absent bool
	if q == nil {
		return ErrCommit
	}
	if e := q.QueryRow(ctx, `SELECT to_regclass('public.phara_presence_review_effective_global') IS NULL`).Scan(&absent); e != nil || !absent {
		return ErrCommit
	}
	return nil
}
