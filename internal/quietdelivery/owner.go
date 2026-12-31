package quietdelivery

// REVIEW ONLY. This package has no runtime caller, route, registered migration,
// flag or service worker. It models durable owner commit -> authenticated
// inbox -> recipient drain separately, never claiming distributed atomicity.
import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/platform"
	"phara/internal/quietdelivery/fencecommit"
)

var ErrFence = errors.New("quiet delivery fence unavailable or obsolete")

const maxAttempts = 12

type FenceContext struct{ Scope, Incarnation string }

func (c FenceContext) valid() bool {
	return platform.ValidID(c.Scope) && platform.ValidID(c.Incarnation)
}

type Owner struct {
	DB      *pgxpool.Pool
	Context FenceContext
}
type Delivery struct {
	Event    platform.QuietFenceEvent
	LeaseID  string
	Attempts int
}

func (o Owner) contextTx(ctx context.Context, tx pgx.Tx, exclusive bool) (int64, error) {
	if !o.Context.valid() || tx == nil {
		return 0, ErrFence
	}
	query := `SELECT global_generation FROM phara_draft_quiet_fence_context WHERE singleton AND server_scope=$1::uuid AND incarnation=$2::uuid AND phase='open' AND EXISTS(SELECT 1 FROM phara_platform_config WHERE singleton AND server_scope=$1::uuid) FOR SHARE`
	if exclusive {
		query = `SELECT global_generation FROM phara_draft_quiet_fence_context WHERE singleton AND server_scope=$1::uuid AND incarnation=$2::uuid AND phase='open' AND EXISTS(SELECT 1 FROM phara_platform_config WHERE singleton AND server_scope=$1::uuid) FOR UPDATE`
	}
	var version int64
	if e := tx.QueryRow(ctx, query, o.Context.Scope, o.Context.Incarnation).Scan(&version); e != nil {
		return 0, e
	}
	if version <= 0 {
		return 0, ErrFence
	}
	return version, nil
}

// RecordGlobalTx is intended as the exact quietOwnerCommitFence adapter
// from reviewed 168f34e0: call AFTER the successful actual owner policy CAS,
// inside the SAME fresh-owner password/TOTP/action/audit transaction. Never
// call from an ordinary worker, HTTP callback, or before credential success.
// Failure must propagate and roll back the enclosing owner mutation.
func (o Owner) RecordGlobalTx(ctx context.Context, tx pgx.Tx, next int64) (string, error) {
	if next <= 1 || tx == nil {
		return "", ErrFence
	}
	if e := legacyQuietFenceReview(ctx, tx); e != nil {
		return "", e
	}
	// The existing owner mutation holds the policy row first. Keep that lock
	// order for both global and personal writes before the shared context row.
	var policy int64
	if e := tx.QueryRow(ctx, `SELECT version FROM phara_draft_notification_quiet_policy WHERE singleton FOR SHARE`).Scan(&policy); e != nil {
		return "", e
	}
	if policy != next {
		return "", ErrFence
	}
	current, e := o.contextTx(ctx, tx, true)
	if e != nil {
		return "", e
	}
	if current != next-1 {
		return "", ErrFence
	}
	row, e := tx.Exec(ctx, `UPDATE phara_draft_quiet_fence_context SET global_generation=$1 WHERE singleton AND server_scope=$2::uuid AND incarnation=$3::uuid AND global_generation=$1-1`, next, o.Context.Scope, o.Context.Incarnation)
	if e != nil {
		return "", e
	}
	if row.RowsAffected() != 1 {
		return "", ErrFence
	}
	return o.insertTx(ctx, tx, platform.QuietFenceGlobal, 0, next)
}

// RecordRecipientTx is the companion to the existing owner preference CAS,
// after actual recipient/account/mandatory-policy checks. No schedule is
// duplicated in the outbox or passed to the Messenger DB.
func (o Owner) RecordRecipientTx(ctx context.Context, tx pgx.Tx, recipient, next int64) (string, error) {
	if recipient <= 0 || next <= 0 || tx == nil {
		return "", ErrFence
	}
	if e := legacyQuietFenceReview(ctx, tx); e != nil {
		return "", e
	}
	var policy, own int64
	if e := tx.QueryRow(ctx, `SELECT version FROM phara_draft_notification_quiet_policy WHERE singleton FOR SHARE`).Scan(&policy); e != nil {
		return "", e
	}
	if e := tx.QueryRow(ctx, `SELECT version FROM phara_draft_notification_quiet_preferences WHERE account_id=$1 FOR SHARE`, recipient).Scan(&own); e != nil {
		return "", e
	}
	if own != next {
		return "", ErrFence
	}
	global, e := o.contextTx(ctx, tx, false)
	if e != nil {
		return "", e
	}
	if global != policy {
		return "", ErrFence
	}
	row, e := tx.Exec(ctx, `INSERT INTO phara_draft_quiet_fence_recipient(recipient_id,own_generation) SELECT $1::bigint,$2::bigint WHERE $2::bigint=1
 ON CONFLICT(recipient_id) DO NOTHING`, recipient, next)
	if e != nil {
		return "", e
	}
	if next == 1 {
		if row.RowsAffected() != 1 {
			return "", ErrFence
		}
	} else {
		row, e = tx.Exec(ctx, `UPDATE phara_draft_quiet_fence_recipient SET own_generation=$2 WHERE recipient_id=$1 AND own_generation=$2-1`, recipient, next)
		if e != nil {
			return "", e
		}
		if row.RowsAffected() != 1 {
			return "", ErrFence
		}
	}
	return o.insertTx(ctx, tx, platform.QuietFenceRecipient, recipient, next)
}
func (o Owner) insertTx(ctx context.Context, tx pgx.Tx, kind platform.QuietFenceKind, recipient, generation int64) (string, error) {
	id, e := fencecommit.Insert(ctx, tx, o.Context.Scope, o.Context.Incarnation, kind, recipient, generation)
	if errors.Is(e, fencecommit.ErrCommit) {
		return "", ErrFence
	}
	return id, e
}
func (o Owner) Claim(ctx context.Context) (Delivery, bool, error) {
	var d Delivery
	if o.DB == nil || !o.Context.valid() {
		return d, false, ErrFence
	}
	d.Event.Version = 1
	d.Event.Source = "identity-owner"
	d.Event.Audience = "messenger"
	found := false
	e := pgx.BeginFunc(ctx, o.DB, func(tx pgx.Tx) error {
		if _, e := o.contextTx(ctx, tx, false); e != nil {
			return e
		}
		claimErr := tx.QueryRow(ctx, `WITH exhausted AS(
 UPDATE phara_draft_quiet_fence_outbox SET lease_id=NULL,lease_until=NULL,dead_at=clock_timestamp(),drain_state=CASE WHEN drain_state='pending' THEN 'unconfirmed' ELSE drain_state END,drain_terminal_at=COALESCE(drain_terminal_at,clock_timestamp())
 WHERE server_scope=$1::uuid AND incarnation=$2::uuid AND inbox_received_at IS NULL AND dead_at IS NULL AND attempts>=$3
 AND (lease_until IS NULL OR lease_until<=clock_timestamp())
 AND EXISTS(SELECT 1 FROM phara_draft_quiet_fence_context WHERE singleton AND server_scope=$1::uuid AND incarnation=$2::uuid AND phase='open')
 ), candidate AS(
 SELECT event_id FROM phara_draft_quiet_fence_outbox WHERE server_scope=$1::uuid AND incarnation=$2::uuid
 AND inbox_received_at IS NULL AND dead_at IS NULL AND attempts<$3 AND next_attempt_at<=clock_timestamp()
 AND (lease_until IS NULL OR lease_until<=clock_timestamp())
 AND EXISTS(SELECT 1 FROM phara_draft_quiet_fence_context WHERE singleton AND server_scope=$1::uuid AND incarnation=$2::uuid AND phase='open')
 ORDER BY next_attempt_at,event_id FOR UPDATE SKIP LOCKED LIMIT 1
 )
 UPDATE phara_draft_quiet_fence_outbox o SET lease_id=gen_random_uuid(),lease_until=clock_timestamp()+interval '30 seconds',attempts=attempts+1
 FROM candidate c WHERE o.event_id=c.event_id
 RETURNING o.event_id::text,o.server_scope::text,o.incarnation::text,o.kind,o.recipient_id,o.generation,o.occurred_at,o.lease_id::text,o.attempts`, o.Context.Scope, o.Context.Incarnation, maxAttempts).
			Scan(&d.Event.EventID, &d.Event.ServerScope, &d.Event.Incarnation, &d.Event.Kind, &d.Event.RecipientID, &d.Event.Generation, &d.Event.OccurredAt, &d.LeaseID, &d.Attempts)
		if errors.Is(claimErr, pgx.ErrNoRows) {
			return nil
		}
		if claimErr != nil {
			return claimErr
		}
		found = true
		return nil
	})
	if e != nil {
		return d, false, e
	}
	if !found {
		return d, false, nil
	}
	d.Event.OccurredAt = d.Event.OccurredAt.UTC()
	if !d.Event.Valid(o.Context.Scope, o.Context.Incarnation, time.Now()) || !platform.ValidID(d.LeaseID) || d.Attempts < 1 || d.Attempts > maxAttempts {
		return Delivery{}, false, ErrFence
	}
	return d, true, nil
}

// CompleteInbox consumes only an exact authenticated durable inbox receipt,
// never a bare HTTP 2xx or a client drain acknowledgement. An expired/replaced
// lease cannot mark delivery complete even if its old response arrives late.
func (o Owner) CompleteInbox(ctx context.Context, d Delivery, v platform.VerifiedQuietReceipt, now time.Time) error {
	r := v.Receipt()
	if o.DB == nil || !o.Context.valid() || !platform.ValidID(d.LeaseID) || !d.Event.Valid(o.Context.Scope, o.Context.Incarnation, now) || !r.Valid(o.Context.Scope, o.Context.Incarnation, now) || r.Status != platform.QuietFenceInbox || !r.Matches(d.Event) {
		return ErrFence
	}
	return pgx.BeginFunc(ctx, o.DB, func(tx pgx.Tx) error {
		if _, e := o.contextTx(ctx, tx, false); e != nil {
			return e
		}
		if e := ownerReceiptNonce(ctx, tx, v, now); e != nil {
			return e
		}
		row, e := tx.Exec(ctx, `UPDATE phara_draft_quiet_fence_outbox SET lease_id=NULL,lease_until=NULL,inbox_received_at=clock_timestamp()
 WHERE event_id=$1::uuid AND lease_id=$2::uuid AND lease_until>clock_timestamp() AND server_scope=$3::uuid AND incarnation=$4::uuid AND kind=$5 AND recipient_id=$6 AND generation=$7
 AND inbox_received_at IS NULL AND dead_at IS NULL`, r.EventID, d.LeaseID, r.ServerScope, r.Incarnation, string(r.Kind), r.RecipientID, r.Generation)
		if e != nil {
			return e
		}
		if row.RowsAffected() != 1 {
			return ErrFence
		}
		return nil
	})
}
func (o Owner) FailDelivery(ctx context.Context, d Delivery, permanent bool) error {
	if o.DB == nil || !d.Event.Valid(o.Context.Scope, o.Context.Incarnation, time.Now()) || !platform.ValidID(d.LeaseID) {
		return ErrFence
	}
	return pgx.BeginFunc(ctx, o.DB, func(tx pgx.Tx) error {
		if _, e := o.contextTx(ctx, tx, false); e != nil {
			return e
		}
		delay := 1 << min(max(d.Attempts-1, 0), 10)
		row, e := tx.Exec(ctx, `UPDATE phara_draft_quiet_fence_outbox SET lease_id=NULL,lease_until=NULL,
 dead_at=CASE WHEN $3::boolean OR attempts>=$4 THEN clock_timestamp() ELSE NULL END,
 drain_state=CASE WHEN drain_state='pending' AND ($3::boolean OR attempts>=$4) THEN 'unconfirmed' ELSE drain_state END,
 drain_terminal_at=CASE WHEN drain_state='pending' AND ($3::boolean OR attempts>=$4) THEN clock_timestamp() ELSE drain_terminal_at END,
 next_attempt_at=clock_timestamp()+make_interval(secs=>$5)
 WHERE event_id=$1::uuid AND lease_id=$2::uuid AND lease_until>clock_timestamp() AND server_scope=$6::uuid AND incarnation=$7::uuid AND inbox_received_at IS NULL AND dead_at IS NULL`, d.Event.EventID, d.LeaseID, permanent, maxAttempts, float64(delay), o.Context.Scope, o.Context.Incarnation)
		if e != nil {
			return e
		}
		if row.RowsAffected() != 1 {
			return ErrFence
		}
		return nil
	})
}
func ownerReceiptNonce(ctx context.Context, tx pgx.Tx, v platform.VerifiedQuietReceipt, now time.Time) error {
	hash, key, nonce, stamp := v.Proof()
	r := v.Receipt()
	if hash == ([32]byte{}) || !platform.ValidKeyID(key) || !platform.ValidID(nonce) || stamp.Before(now.Add(-platform.ReplayWindow)) || stamp.After(now.Add(platform.ReplayWindow)) {
		return ErrFence
	}
	row, e := tx.Exec(ctx, `INSERT INTO phara_draft_quiet_fence_receipt_nonces(key_id,nonce,event_id,body_hash,expires_at) VALUES($1,$2::uuid,$3::uuid,$4,$5) ON CONFLICT DO NOTHING`, key, nonce, r.EventID, hash[:], stamp.Add(platform.ReplayWindow+time.Second))
	if e != nil {
		return e
	}
	if row.RowsAffected() == 0 {
		var same bool
		e = tx.QueryRow(ctx, `SELECT event_id=$3::uuid AND body_hash=$4 FROM phara_draft_quiet_fence_receipt_nonces WHERE key_id=$1 AND nonce=$2::uuid`, key, nonce, r.EventID, hash[:]).Scan(&same)
		if e != nil || !same {
			return ErrFence
		}
	}
	return nil
}

// RecordDrain accepts only an independently authenticated terminal receiver
// receipt matching the already acknowledged durable inbox. Terminal outcomes
// are immutable. A timeout/dead/unknown is never rewritten into a later pass.
func (o Owner) RecordDrain(ctx context.Context, v platform.VerifiedQuietReceipt, now time.Time) error {
	r := v.Receipt()
	if o.DB == nil || !r.Valid(o.Context.Scope, o.Context.Incarnation, now) || r.Status == platform.QuietFenceInbox {
		return ErrFence
	}
	return pgx.BeginFunc(ctx, o.DB, func(tx pgx.Tx) error {
		if _, e := o.contextTx(ctx, tx, false); e != nil {
			return e
		}
		if e := ownerReceiptNonce(ctx, tx, v, now); e != nil {
			return e
		}
		var status string
		var required, acked int
		var inbox bool
		e := tx.QueryRow(ctx, `SELECT drain_state,drain_required,drain_acknowledged,inbox_received_at IS NOT NULL FROM phara_draft_quiet_fence_outbox
 WHERE event_id=$1::uuid AND server_scope=$2::uuid AND incarnation=$3::uuid AND kind=$4 AND recipient_id=$5 AND generation=$6 FOR UPDATE`, r.EventID, r.ServerScope, r.Incarnation, string(r.Kind), r.RecipientID, r.Generation).Scan(&status, &required, &acked, &inbox)
		if e != nil {
			return e
		}
		if !inbox {
			return ErrFence
		}
		if status != "pending" {
			if status == string(r.Status) && required == r.Required && acked == r.Acknowledged {
				return nil
			}
			return ErrFence
		}
		row, e := tx.Exec(ctx, `UPDATE phara_draft_quiet_fence_outbox SET drain_state=$2,drain_required=$3,drain_acknowledged=$4,drain_terminal_at=clock_timestamp() WHERE event_id=$1::uuid AND drain_state='pending' AND occurred_at+make_interval(secs=>$5)>clock_timestamp()`, r.EventID, string(r.Status), r.Required, r.Acknowledged, ownerDrainTimeout.Seconds())
		if e != nil {
			return e
		}
		if row.RowsAffected() != 1 {
			return ErrFence
		}
		return nil
	})
}

// Isolated recovery only: revoke all old outbox leases, preserve terminal
// records, turn unresolved delivery/drain into unconfirmed and prevent any
// further claims or owner mutation adapter use until reviewed new
// incarnation and authoritative versions are explicitly coordinated.
func (o Owner) MarkRecoveryUnknown(ctx context.Context) error {
	if o.DB == nil || !o.Context.valid() {
		return ErrFence
	}
	return pgx.BeginFunc(ctx, o.DB, func(tx pgx.Tx) error {
		var phase string
		if e := tx.QueryRow(ctx, `SELECT phase FROM phara_draft_quiet_fence_context WHERE singleton AND server_scope=$1::uuid AND incarnation=$2::uuid AND EXISTS(SELECT 1 FROM phara_platform_config WHERE singleton AND server_scope=$1::uuid) FOR UPDATE`, o.Context.Scope, o.Context.Incarnation).Scan(&phase); e != nil {
			return e
		}
		// A later review-only permit table may be present. In the same owner
		// recovery transaction, burn all old reserved permits before closing
		// the incarnation; historical consumed/denied entries remain immutable.
		var permits bool
		if e := tx.QueryRow(ctx, `SELECT to_regclass('phara_draft_quiet_durable_permits') IS NOT NULL`).Scan(&permits); e != nil {
			return e
		}
		if permits {
			if _, e := tx.Exec(ctx, `UPDATE phara_draft_quiet_durable_permits SET state='denied',terminal_at=clock_timestamp() WHERE server_scope=$1::uuid AND incarnation=$2::uuid AND state='reserved'`, o.Context.Scope, o.Context.Incarnation); e != nil {
				return e
			}
		}
		if phase != "open" && phase != "unknown" {
			return ErrFence
		}
		if _, e := tx.Exec(ctx, `UPDATE phara_draft_quiet_fence_outbox SET lease_id=NULL,lease_until=NULL,
 dead_at=CASE WHEN inbox_received_at IS NULL THEN COALESCE(dead_at,clock_timestamp()) ELSE NULL END,
 drain_state=CASE WHEN drain_state='pending' THEN 'unconfirmed' ELSE drain_state END,
 drain_terminal_at=CASE WHEN drain_state='pending' THEN clock_timestamp() ELSE drain_terminal_at END
 WHERE server_scope=$1::uuid AND incarnation=$2::uuid`, o.Context.Scope, o.Context.Incarnation); e != nil {
			return e
		}
		row, e := tx.Exec(ctx, `UPDATE phara_draft_quiet_fence_context SET phase='unknown' WHERE singleton AND server_scope=$1::uuid AND incarnation=$2::uuid`, o.Context.Scope, o.Context.Incarnation)
		if e != nil {
			return e
		}
		if row.RowsAffected() != 1 {
			return ErrFence
		}
		return nil
	})
}

// Legacy writer cannot share generation space with explicit effective mapping.
func legacyQuietFenceReview(ctx context.Context, tx pgx.Tx) error {
	if e := fencecommit.LegacyAllowed(ctx, tx); e != nil {
		return ErrFence
	}
	return nil
}
