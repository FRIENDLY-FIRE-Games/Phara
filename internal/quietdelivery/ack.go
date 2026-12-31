package quietdelivery

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
)

// Minimal bound receiver command, never displayed to the sender. The
// WebSocket writer receives this only through the server-held lease.
type FenceCommand struct {
	EventID    string                  `json:"eventId"`
	Nonce      string                  `json:"nonce"`
	Kind       platform.QuietFenceKind `json:"kind"`
	Generation int64                   `json:"generation"`
}

func (m Messenger) PendingCommands(ctx context.Context, b ReceiverLease) ([]FenceCommand, error) {
	if m.DB == nil || !b.valid() {
		return nil, ErrFence
	}
	var result []FenceCommand
	err := pgx.BeginFunc(ctx, m.DB, func(tx pgx.Tx) error {
		if _, e := m.contextTx(ctx, tx, false); e != nil {
			return e
		}
		rows, e := tx.Query(ctx, `SELECT i.event_id::text,x.fence_nonce::text,i.kind,i.generation FROM messenger_draft_quiet_fence_expected x
 JOIN messenger_draft_quiet_fence_inbox i ON i.event_id=x.event_id
 JOIN messenger_draft_quiet_receiver_leases l ON l.connection_id=x.connection_id AND l.instance_id=x.instance_id AND l.recipient_id=x.recipient_id AND l.session_id=x.session_id AND l.session_epoch=x.session_epoch AND l.lease_id=x.lease_id
 WHERE x.connection_id=$1::uuid AND x.instance_id=$2::uuid AND x.recipient_id=$3 AND x.session_id=$4::uuid AND x.session_epoch=$5 AND x.lease_id=$6::uuid
 AND x.acknowledged_at IS NULL AND l.state='blocked' AND l.lease_until>clock_timestamp() AND i.drain_state='pending' AND i.deadline>clock_timestamp()
 AND i.server_scope=$7::uuid AND i.incarnation=$8::uuid ORDER BY i.received_at,i.event_id LIMIT 9`, b.ConnectionID, b.InstanceID, b.RecipientID, b.SessionID, b.SessionEpoch, b.LeaseID, m.Context.Scope, m.Context.Incarnation)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var c FenceCommand
			if e = rows.Scan(&c.EventID, &c.Nonce, &c.Kind, &c.Generation); e != nil {
				return e
			}
			if !platform.ValidID(c.EventID) || !platform.ValidID(c.Nonce) || c.Generation <= 0 {
				return ErrFence
			}
			result = append(result, c)
		}
		if len(result) > 8 {
			return ErrFence
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// ACK is received only from the actual socket's server-held binding after
// the receiver completes its local stop callback. It cannot authorize
// activity, satisfy another recipient/tab/instance/session or reopen an
// expired/closed lease. Duplicate ACK cannot increase the durable count.
func (m Messenger) Acknowledge(ctx context.Context, b ReceiverLease, event, nonce string) error {
	if m.DB == nil || !b.valid() || !platform.ValidID(event) || !platform.ValidID(nonce) {
		return ErrFence
	}
	return pgx.BeginFunc(ctx, m.DB, func(tx pgx.Tx) error {
		if _, e := m.contextTx(ctx, tx, true); e != nil {
			return e
		}
		var kind platform.QuietFenceKind
		var recipient, generation int64
		var required, acked int
		var status string
		var already, within bool
		e := tx.QueryRow(ctx, `SELECT i.kind,i.recipient_id,i.generation,i.required,i.acknowledged,i.drain_state,x.acknowledged_at IS NOT NULL,i.deadline>clock_timestamp()
 FROM messenger_draft_quiet_fence_expected x JOIN messenger_draft_quiet_fence_inbox i ON i.event_id=x.event_id
 JOIN messenger_draft_quiet_receiver_leases l ON l.connection_id=x.connection_id AND l.instance_id=x.instance_id AND l.recipient_id=x.recipient_id AND l.session_id=x.session_id AND l.session_epoch=x.session_epoch AND l.lease_id=x.lease_id
 WHERE x.event_id=$1::uuid AND x.fence_nonce=$2::uuid AND x.connection_id=$3::uuid AND x.instance_id=$4::uuid AND x.recipient_id=$5 AND x.session_id=$6::uuid AND x.session_epoch=$7 AND x.lease_id=$8::uuid
 AND i.server_scope=$9::uuid AND i.incarnation=$10::uuid AND l.state='blocked' AND l.lease_until>clock_timestamp()
 FOR UPDATE OF i,x`, event, nonce, b.ConnectionID, b.InstanceID, b.RecipientID, b.SessionID, b.SessionEpoch, b.LeaseID, m.Context.Scope, m.Context.Incarnation).Scan(&kind, &recipient, &generation, &required, &acked, &status, &already, &within)
		if e != nil {
			return e
		}
		if already && (status == "pending" || status == "acked") {
			return nil
		}
		if status != "pending" || !within || required < 1 || required > platform.QuietFenceMaxReceivers || acked < 0 || acked >= required {
			return ErrFence
		}
		row, e := tx.Exec(ctx, `UPDATE messenger_draft_quiet_fence_expected SET acknowledged_at=clock_timestamp() WHERE event_id=$1::uuid AND connection_id=$2::uuid AND acknowledged_at IS NULL`, event, b.ConnectionID)
		if e != nil {
			return e
		}
		if row.RowsAffected() != 1 {
			return ErrFence
		}
		// Count exact expected rows rather than trusting caller-provided count.
		var actualRequired, actualAcked int
		if e = tx.QueryRow(ctx, `SELECT count(*),count(*) FILTER(WHERE acknowledged_at IS NOT NULL) FROM messenger_draft_quiet_fence_expected WHERE event_id=$1::uuid`, event).Scan(&actualRequired, &actualAcked); e != nil {
			return e
		}
		complete, err := ackProgress(required, acked, actualRequired, actualAcked)
		if err != nil {
			return err
		}
		row, e = tx.Exec(ctx, `UPDATE messenger_draft_quiet_fence_inbox SET acknowledged=$2,
 drain_state=CASE WHEN $3::boolean THEN 'acked' ELSE 'pending' END,
 terminal_at=CASE WHEN $3::boolean THEN clock_timestamp() ELSE NULL END
 WHERE event_id=$1::uuid AND drain_state='pending' AND deadline>clock_timestamp() AND acknowledged=$2-1`, event, actualAcked, complete)
		if e != nil {
			return e
		}
		if row.RowsAffected() != 1 {
			return ErrFence
		}
		if complete {
			// Open admits only fresh, correct-generation leases. Existing peers stay
			// blocked; a later generation/unknown recovery cannot be overwritten.
			return setPhase(ctx, tx, kind, recipient, generation, event, "open")
		}
		return nil
	})
}

// Bound the drain independent of recipient availability. A disconnected,
// expired, or silent receiver remains in the immutable expected set. Sweep
// uses DB time, never an untrusted browser clock.
func (m Messenger) SweepExpired(ctx context.Context) (int, error) {
	if m.DB == nil {
		return 0, ErrFence
	}
	var total int
	err := pgx.BeginFunc(ctx, m.DB, func(tx pgx.Tx) error {
		if _, e := m.contextTx(ctx, tx, true); e != nil {
			return e
		}
		rows, e := tx.Query(ctx, `SELECT event_id::text,kind,recipient_id,generation FROM messenger_draft_quiet_fence_inbox WHERE server_scope=$1::uuid AND incarnation=$2::uuid AND drain_state='pending' AND deadline<=clock_timestamp()
 ORDER BY deadline,event_id LIMIT 32 FOR UPDATE`, m.Context.Scope, m.Context.Incarnation)
		if e != nil {
			return e
		}
		type due struct {
			id                    string
			kind                  platform.QuietFenceKind
			recipient, generation int64
		}
		var list []due
		for rows.Next() {
			var d due
			if e = rows.Scan(&d.id, &d.kind, &d.recipient, &d.generation); e != nil {
				rows.Close()
				return e
			}
			list = append(list, d)
		}
		rows.Close()
		if e = rows.Err(); e != nil {
			return e
		}
		for _, d := range list {
			row, e := tx.Exec(ctx, `UPDATE messenger_draft_quiet_fence_inbox SET drain_state='unconfirmed',terminal_at=clock_timestamp() WHERE event_id=$1::uuid AND drain_state='pending' AND deadline<=clock_timestamp()`, d.id)
			if e != nil {
				return e
			}
			if row.RowsAffected() != 1 {
				return ErrFence
			}
			if e = setPhase(ctx, tx, d.kind, d.recipient, d.generation, d.id, "unknown"); e != nil {
				return e
			}
			total++
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return total, nil
}

// ReadTerminalReceipt is called only by a future authenticated restricted
// service route; no ordinary gateway registration exists. Sign it using a
// distinct Messenger->owner key. No raw receiver IDs, schedule or state leaks.
func (m Messenger) ReadTerminalReceipt(ctx context.Context, event string, now time.Time) (platform.QuietFenceReceipt, error) {
	var r platform.QuietFenceReceipt
	if m.DB == nil || !m.Context.valid() || !platform.ValidID(event) {
		return r, ErrFence
	}
	err := pgx.BeginFunc(ctx, m.DB, func(tx pgx.Tx) error {
		if _, e := m.contextTx(ctx, tx, false); e != nil {
			return e
		}
		r.Version = 1
		r.Source = "messenger"
		r.Audience = "identity-owner"
		r.IssuedAt = now.UTC()
		e := tx.QueryRow(ctx, `SELECT event_id::text,server_scope::text,incarnation::text,kind,recipient_id,generation,drain_state,required,acknowledged FROM messenger_draft_quiet_fence_inbox
 WHERE event_id=$1::uuid AND server_scope=$2::uuid AND incarnation=$3::uuid AND drain_state<>'pending'`, event, m.Context.Scope, m.Context.Incarnation).Scan(&r.EventID, &r.ServerScope, &r.Incarnation, &r.Kind, &r.RecipientID, &r.Generation, &r.Status, &r.Required, &r.Acknowledged)
		if e != nil {
			return e
		}
		if !r.Valid(m.Context.Scope, m.Context.Incarnation, now) || r.Status == platform.QuietFenceInbox {
			return ErrFence
		}
		return nil
	})
	if err != nil {
		return platform.QuietFenceReceipt{}, err
	}
	return r, nil
}

// Recovery fence is deliberately only one-way: an isolated restored target
// must invalidate all leases, pending drains and open generations before
// any admission. This function does not install a new incarnation, reconcile
// authoritative owner data, sign a receipt or reopen. Those require a
// separately authorized coordinated recovery procedure/write barrier.
func (m Messenger) MarkRecoveryUnknown(ctx context.Context) error {
	if m.DB == nil {
		return ErrFence
	}
	return pgx.BeginFunc(ctx, m.DB, func(tx pgx.Tx) error {
		if _, e := m.contextTx(ctx, tx, true); e != nil {
			return e
		}
		for _, q := range []string{
			`UPDATE messenger_draft_quiet_receiver_leases SET state='closed',lease_until=LEAST(lease_until,clock_timestamp()) WHERE state<>'closed'`,
			`UPDATE messenger_draft_quiet_fence_inbox SET drain_state='unconfirmed',terminal_at=clock_timestamp() WHERE drain_state='pending'`,
			`UPDATE messenger_draft_quiet_fence_context SET phase='unknown',event_id=NULL WHERE singleton`,
			`UPDATE messenger_draft_quiet_fence_recipient SET phase='unknown',event_id=NULL`,
		} {
			if _, e := tx.Exec(ctx, q); e != nil {
				return e
			}
		}
		return nil
	})
}

// No caller-supplied count is authoritative: compare before/after durable
// expected rows and require exactly one new ACK, never zero-peer success.
func ackProgress(required, previous, actualRequired, actualAcked int) (bool, error) {
	if required < 1 || required > platform.QuietFenceMaxReceivers || previous < 0 || previous >= required || actualRequired != required || actualAcked != previous+1 || actualAcked > required {
		return false, ErrFence
	}
	return actualAcked == required, nil
}
