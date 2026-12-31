package quietdelivery

// REVIEW ONLY: bounded owner-side drain collection, not an ordinary worker.
import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
)

// A policy may have committed even if either direction disappears. A bounded
// owner deadline reports unconfirmed, never rewrites policy or pretends to
// stop a disconnected receiver. Terminal records are immutable.
const ownerDrainTimeout = 10 * time.Second

func (o Owner) pendingDrains(ctx context.Context) ([]platform.QuietFenceEvent, error) {
	if o.DB == nil || !o.Context.valid() {
		return nil, ErrFence
	}
	var events []platform.QuietFenceEvent
	e := pgx.BeginFunc(ctx, o.DB, func(tx pgx.Tx) error {
		if _, e := o.contextTx(ctx, tx, false); e != nil {
			return e
		}
		if _, e := tx.Exec(ctx, `UPDATE phara_draft_quiet_fence_outbox SET drain_state='unconfirmed',drain_terminal_at=clock_timestamp()
   WHERE server_scope=$1::uuid AND incarnation=$2::uuid AND drain_state='pending' AND occurred_at+make_interval(secs=>$3)<=clock_timestamp()`, o.Context.Scope, o.Context.Incarnation, ownerDrainTimeout.Seconds()); e != nil {
			return e
		}
		rows, e := tx.Query(ctx, `SELECT event_id::text,server_scope::text,incarnation::text,kind,recipient_id,generation,occurred_at FROM phara_draft_quiet_fence_outbox
   WHERE server_scope=$1::uuid AND incarnation=$2::uuid AND inbox_received_at IS NOT NULL AND drain_state='pending' ORDER BY inbox_received_at,event_id LIMIT 32`, o.Context.Scope, o.Context.Incarnation)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var v platform.QuietFenceEvent
			v.Version = 1
			v.Source = "identity-owner"
			v.Audience = "messenger"
			if e = rows.Scan(&v.EventID, &v.ServerScope, &v.Incarnation, &v.Kind, &v.RecipientID, &v.Generation, &v.OccurredAt); e != nil {
				return e
			}
			v.OccurredAt = v.OccurredAt.UTC()
			events = append(events, v)
		}
		return rows.Err()
	})
	if e != nil {
		return nil, e
	}
	return events, nil
}
