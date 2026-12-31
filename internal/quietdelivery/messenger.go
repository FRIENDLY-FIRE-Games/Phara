package quietdelivery

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/platform"
)

type Messenger struct {
	DB      *pgxpool.Pool
	Context FenceContext
}
type targetState struct {
	generation   int64
	phase, event string
}
type FenceVersions struct{ Global, Own int64 }

// Trusted owner-side current-generation projection. A future restricted
// provider must authenticate this exact recipient/session/nonce/scope and
// current policy, never expose schedule. The local gate does not accept a
// browser-selected version or a projection for another authenticated socket.
type OwnerFenceSnapshot struct {
	Context      FenceContext
	RecipientID  int64
	SessionID    string
	SessionEpoch int64
	Versions     FenceVersions
	ObservedAt   time.Time
}

func (s OwnerFenceSnapshot) matches(c FenceContext, b ReceiverLease, now time.Time) bool {
	return c.valid() && s.Context == c && s.RecipientID == b.RecipientID && s.SessionID == b.SessionID && s.SessionEpoch == b.SessionEpoch && s.Versions == b.Versions && s.Versions.Global > 0 && s.Versions.Own >= 0 && !s.ObservedAt.IsZero() && !s.ObservedAt.After(now) && now.Sub(s.ObservedAt) < time.Second
}

// Pure version classification shared with unit tests. Gaps or unknown state
// cannot produce a confirmed drain, even if a later signed event arrives.
type generationDisposition uint8

const (
	fenceStale generationDisposition = iota
	fenceConflict
	fenceNext
	fenceUnknown
)

func classifyGeneration(current, incoming int64, phase string) generationDisposition {
	if current < 0 || incoming <= 0 {
		return fenceConflict
	}
	if incoming < current {
		return fenceStale
	}
	if incoming == current {
		return fenceConflict
	}
	if incoming-current != 1 || phase != "open" && phase != "pending" {
		return fenceUnknown
	}
	return fenceNext
}

func (m Messenger) contextTx(ctx context.Context, tx pgx.Tx, exclusive bool) (targetState, error) {
	var s targetState
	if !m.Context.valid() || tx == nil {
		return s, ErrFence
	}
	q := `SELECT global_generation,phase,COALESCE(event_id::text,'') FROM messenger_draft_quiet_fence_context WHERE singleton AND server_scope=$1::uuid AND incarnation=$2::uuid AND EXISTS(SELECT 1 FROM messenger_platform_config WHERE singleton AND server_scope=$1::uuid) FOR SHARE`
	if exclusive {
		q = `SELECT global_generation,phase,COALESCE(event_id::text,'') FROM messenger_draft_quiet_fence_context WHERE singleton AND server_scope=$1::uuid AND incarnation=$2::uuid AND EXISTS(SELECT 1 FROM messenger_platform_config WHERE singleton AND server_scope=$1::uuid) FOR UPDATE`
	}
	e := tx.QueryRow(ctx, q, m.Context.Scope, m.Context.Incarnation).Scan(&s.generation, &s.phase, &s.event)
	if e != nil {
		return s, e
	}
	if s.generation <= 0 || s.phase != "open" && s.phase != "pending" && s.phase != "unknown" {
		return s, ErrFence
	}
	return s, nil
}
func (m Messenger) recipientTx(ctx context.Context, tx pgx.Tx, id int64) (targetState, error) {
	var s targetState
	if id <= 0 {
		return s, ErrFence
	}
	e := tx.QueryRow(ctx, `SELECT own_generation,phase,COALESCE(event_id::text,'') FROM messenger_draft_quiet_fence_recipient WHERE recipient_id=$1`, id).Scan(&s.generation, &s.phase, &s.event)
	if errors.Is(e, pgx.ErrNoRows) {
		return targetState{phase: "open"}, nil
	}
	if e != nil {
		return s, e
	}
	if s.generation < 0 || s.phase != "open" && s.phase != "pending" && s.phase != "unknown" {
		return s, ErrFence
	}
	return s, nil
}
func setTarget(ctx context.Context, tx pgx.Tx, e platform.QuietFenceEvent, current targetState, phase string) error {
	var n int64
	if e.Kind == platform.QuietFenceGlobal {
		row, err := tx.Exec(ctx, `UPDATE messenger_draft_quiet_fence_context SET global_generation=$1,phase=$2,event_id=$3::uuid WHERE singleton AND server_scope=$4::uuid AND incarnation=$5::uuid AND global_generation=$6`, e.Generation, phase, e.EventID, e.ServerScope, e.Incarnation, current.generation)
		if err != nil {
			return err
		}
		n = row.RowsAffected()
	} else {
		row, err := tx.Exec(ctx, `INSERT INTO messenger_draft_quiet_fence_recipient(recipient_id,own_generation,phase,event_id) VALUES($1,$2,$3,$4::uuid)
 ON CONFLICT(recipient_id) DO UPDATE SET own_generation=excluded.own_generation,phase=excluded.phase,event_id=excluded.event_id
 WHERE messenger_draft_quiet_fence_recipient.own_generation=$5`, e.RecipientID, e.Generation, phase, e.EventID, current.generation)
		if err != nil {
			return err
		}
		n = row.RowsAffected()
	}
	if n != 1 {
		return ErrFence
	}
	return nil
}
func setPhase(ctx context.Context, tx pgx.Tx, kind platform.QuietFenceKind, recipient, generation int64, event, phase string) error {
	var n int64
	if kind == platform.QuietFenceGlobal {
		row, e := tx.Exec(ctx, `UPDATE messenger_draft_quiet_fence_context SET phase=$3 WHERE singleton AND global_generation=$1 AND event_id=$2::uuid AND phase='pending'`, generation, event, phase)
		if e != nil {
			return e
		}
		n = row.RowsAffected()
	} else {
		row, e := tx.Exec(ctx, `UPDATE messenger_draft_quiet_fence_recipient SET phase=$4 WHERE recipient_id=$1 AND own_generation=$2 AND event_id=$3::uuid AND phase='pending'`, recipient, generation, event, phase)
		if e != nil {
			return e
		}
		n = row.RowsAffected()
	}
	if n != 1 {
		return ErrFence
	}
	return nil
}
func inboxReceipt(e platform.QuietFenceEvent, now time.Time) platform.QuietFenceReceipt {
	return platform.QuietFenceReceipt{EventID: e.EventID, Version: 1, Source: "messenger", Audience: "identity-owner", ServerScope: e.ServerScope, Incarnation: e.Incarnation, Kind: e.Kind, RecipientID: e.RecipientID, Generation: e.Generation, Status: platform.QuietFenceInbox, IssuedAt: now.UTC()}
}
func messengerNonce(ctx context.Context, tx pgx.Tx, v platform.VerifiedQuietFence, now time.Time) error {
	hash, key, nonce, stamp := v.Proof()
	event := v.Event()
	if hash == ([32]byte{}) || !platform.ValidKeyID(key) || !platform.ValidID(nonce) || stamp.Before(now.Add(-platform.ReplayWindow)) || stamp.After(now.Add(platform.ReplayWindow)) {
		return ErrFence
	}
	row, e := tx.Exec(ctx, `INSERT INTO messenger_draft_quiet_fence_nonces(key_id,nonce,event_id,body_hash,expires_at) VALUES($1,$2::uuid,$3::uuid,$4,$5) ON CONFLICT DO NOTHING`, key, nonce, event.EventID, hash[:], stamp.Add(platform.ReplayWindow+time.Second))
	if e != nil {
		return e
	}
	if row.RowsAffected() == 0 {
		var same bool
		e = tx.QueryRow(ctx, `SELECT event_id=$3::uuid AND body_hash=$4 FROM messenger_draft_quiet_fence_nonces WHERE key_id=$1 AND nonce=$2::uuid`, key, nonce, event.EventID, hash[:]).Scan(&same)
		if e != nil || !same {
			return ErrFence
		}
	}
	return nil
}

// Receive authenticates only previously verified quiet wire (not ordinary
// identity Event). A single short Messenger DB transaction advances the
// monotonic fence, blocks applicable receiver leases, and snapshots all
// currently registered peers as required ACKs. No owner DB lock or network
// call is held. Returned inbox receipt is NOT receiver completion.
func (m Messenger) Receive(ctx context.Context, v platform.VerifiedQuietFence, now time.Time) (platform.QuietFenceReceipt, error) {
	e := v.Event()
	if m.DB == nil || !e.Valid(m.Context.Scope, m.Context.Incarnation, now) {
		return platform.QuietFenceReceipt{}, ErrFence
	}
	hash, _, _, _ := v.Proof()
	err := pgx.BeginFunc(ctx, m.DB, func(tx pgx.Tx) error {
		global, err := m.contextTx(ctx, tx, true)
		if err != nil {
			return err
		}
		if err = messengerNonce(ctx, tx, v, now); err != nil {
			return err
		}
		var priorHash []byte
		err = tx.QueryRow(ctx, `SELECT body_hash FROM messenger_draft_quiet_fence_inbox WHERE event_id=$1::uuid`, e.EventID).Scan(&priorHash)
		if err == nil {
			if len(priorHash) != len(hash) || string(priorHash) != string(hash[:]) {
				return ErrFence
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		current := global
		if e.Kind == platform.QuietFenceRecipient {
			current, err = m.recipientTx(ctx, tx, e.RecipientID)
			if err != nil {
				return err
			}
		}
		// One database timestamp fixes membership snapshot and drain deadline.
		// Expiration during the SQL statements cannot silently remove a peer
		// that was registered when this fence was received.
		var fenceAt time.Time
		if err = tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&fenceAt); err != nil {
			return err
		}
		disposition := classifyGeneration(current.generation, e.Generation, current.phase)
		if disposition == fenceConflict {
			return ErrFence
		}
		// A stale event may be recorded only as superseded; unique generation
		// protects conflicting IDs. It must not move any version or lease.
		status := "pending"
		if disposition == fenceStale {
			status = "superseded"
		} else if disposition == fenceUnknown {
			status = "unconfirmed"
		}
		row, err := tx.Exec(ctx, `INSERT INTO messenger_draft_quiet_fence_inbox(event_id,server_scope,incarnation,kind,recipient_id,generation,body_hash,received_at,deadline,drain_state,terminal_at)
 VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5,$6,$7,$8::timestamptz,$8::timestamptz+interval '2 seconds',$9,CASE WHEN $9='pending' THEN NULL ELSE $8::timestamptz END)
 ON CONFLICT DO NOTHING`, e.EventID, e.ServerScope, e.Incarnation, string(e.Kind), e.RecipientID, e.Generation, hash[:], fenceAt, status)
		if err != nil {
			return err
		}
		if row.RowsAffected() != 1 {
			return ErrFence
		}
		if disposition == fenceStale {
			return nil
		}
		// A newer event of the exact scope supersedes earlier pending drain, not
		// a successful receipt. Global and personal scopes remain independent.
		if _, err = tx.Exec(ctx, `UPDATE messenger_draft_quiet_fence_inbox SET drain_state='superseded',terminal_at=clock_timestamp()
 WHERE incarnation=$1::uuid AND kind=$2 AND recipient_id=$3 AND event_id<>$4::uuid AND drain_state='pending'`, e.Incarnation, string(e.Kind), e.RecipientID, e.EventID); err != nil {
			return err
		}
		targetAll := e.Kind == platform.QuietFenceGlobal
		if _, err = tx.Exec(ctx, `UPDATE messenger_draft_quiet_receiver_leases SET state='blocked' WHERE state IN ('active','blocked') AND ($1::boolean OR recipient_id=$2)`, targetAll, e.RecipientID); err != nil {
			return err
		}
		count := int64(0)
		if disposition == fenceNext {
			var registered int
			if err = tx.QueryRow(ctx, `SELECT count(*) FROM messenger_draft_quiet_receiver_leases WHERE state='blocked' AND lease_until>$3::timestamptz AND ($1::boolean OR recipient_id=$2)`, targetAll, e.RecipientID, fenceAt).Scan(&registered); err != nil {
				return err
			}
			if registered > 0 && registered <= platform.QuietFenceMaxReceivers {
				row, err = tx.Exec(ctx, `INSERT INTO messenger_draft_quiet_fence_expected(event_id,connection_id,instance_id,recipient_id,session_id,session_epoch,lease_id,fence_nonce)
 SELECT $1::uuid,connection_id,instance_id,recipient_id,session_id,session_epoch,lease_id,gen_random_uuid()
 FROM messenger_draft_quiet_receiver_leases WHERE state='blocked' AND lease_until>$4::timestamptz AND ($2::boolean OR recipient_id=$3)`, e.EventID, targetAll, e.RecipientID, fenceAt)
				if err != nil {
					return err
				}
				count = row.RowsAffected()
				if count != int64(registered) {
					return ErrFence
				}
			}
		}
		phase := "pending"
		// No covered live peer, missed generation, or prior unknown is not a
		// confirmed global absence. Suppress optional dispatch until reviewed
		// authoritative reconciliation; do not silently reopen on timeout.
		if count == 0 || disposition == fenceUnknown {
			phase = "unknown"
			row, err = tx.Exec(ctx, `UPDATE messenger_draft_quiet_fence_inbox SET drain_state='unconfirmed',terminal_at=clock_timestamp() WHERE event_id=$1::uuid`, e.EventID)
		} else {
			row, err = tx.Exec(ctx, `UPDATE messenger_draft_quiet_fence_inbox SET required=$2 WHERE event_id=$1::uuid AND drain_state='pending'`, e.EventID, count)
		}
		if err != nil {
			return err
		}
		if row.RowsAffected() != 1 {
			return ErrFence
		}
		return setTarget(ctx, tx, e, current, phase)
	})
	if err != nil {
		return platform.QuietFenceReceipt{}, err
	}
	return inboxReceipt(e, now), nil
}

// Server-generated binding selected only by an authenticated current socket;
// never deserialize from user/body/ACK fields. Upstream must actually verify
// the signed capability, session introspection and current owner generation.
type ReceiverLease struct {
	ConnectionID, InstanceID, LeaseID string
	RecipientID                       int64
	SessionID                         string
	SessionEpoch                      int64
	Versions                          FenceVersions
}

func (b ReceiverLease) valid() bool {
	return platform.ValidID(b.ConnectionID) && platform.ValidID(b.InstanceID) && platform.ValidID(b.LeaseID) && b.RecipientID > 0 && platform.ValidID(b.SessionID) && b.SessionEpoch > 0 && b.Versions.Global > 0 && b.Versions.Own >= 0
}
func capMatches(c platform.Capability, scope string, b ReceiverLease, now time.Time) bool {
	return c.Version == 1 && c.Issuer == "identity" && c.Audience == "messenger" && c.ServerScope == scope && c.Subject == b.RecipientID && c.SessionID == b.SessionID && c.SessionEpoch == b.SessionEpoch && c.ExpiresAt > now.Unix() && c.Has("messenger:access")
}

// ownerVersions is an authenticated owner current-generation projection, not
// a browser field or a cached webhook. This method is an extra local fence
// prerequisite ONLY; actual recipient-bound one-use owner permit and real
// voice session/membership/DND checks must still happen before optional ring.
func (m Messenger) leaseGate(ctx context.Context, tx pgx.Tx, b ReceiverLease, cap platform.Capability, snapshot OwnerFenceSnapshot, now time.Time, exclusive bool) error {
	if !b.valid() || !capMatches(cap, m.Context.Scope, b, now) || !snapshot.matches(m.Context, b, now) {
		return ErrFence
	}
	global, e := m.contextTx(ctx, tx, exclusive)
	if e != nil {
		return e
	}
	own, e := m.recipientTx(ctx, tx, b.RecipientID)
	if e != nil {
		return e
	}
	if global.phase != "open" || own.phase != "open" || global.generation != b.Versions.Global || own.generation != b.Versions.Own {
		return ErrFence
	}
	var revoked bool
	e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM messenger_session_revocations WHERE session_id=$1::uuid AND (account_id<>$2 OR session_epoch >=$3))
 OR EXISTS(SELECT 1 FROM messenger_identity_projection WHERE aggregate_id='account:'||$2::bigint::text AND event_type='identity.account.disabled')`, b.SessionID, b.RecipientID, b.SessionEpoch).Scan(&revoked)
	if e != nil {
		return e
	}
	if revoked {
		return ErrFence
	}
	return nil
}
func (m Messenger) RegisterReceiver(ctx context.Context, cap platform.Capability, instance, connection string, snapshot OwnerFenceSnapshot, now time.Time) (ReceiverLease, error) {
	if m.DB == nil {
		return ReceiverLease{}, ErrFence
	}
	b := ReceiverLease{ConnectionID: connection, InstanceID: instance, LeaseID: platform.RandomID(), RecipientID: cap.Subject, SessionID: cap.SessionID, SessionEpoch: cap.SessionEpoch, Versions: snapshot.Versions}
	err := pgx.BeginFunc(ctx, m.DB, func(tx pgx.Tx) error {
		if e := m.leaseGate(ctx, tx, b, cap, snapshot, now, true); e != nil {
			return e
		}
		var count int
		if e := tx.QueryRow(ctx, `SELECT count(*) FROM messenger_draft_quiet_receiver_leases WHERE state IN ('active','blocked') AND lease_until>clock_timestamp()`).Scan(&count); e != nil {
			return e
		}
		if count >= platform.QuietFenceMaxReceivers {
			return ErrFence
		}
		row, e := tx.Exec(ctx, `INSERT INTO messenger_draft_quiet_receiver_leases(connection_id,instance_id,recipient_id,session_id,session_epoch,lease_id,lease_until,global_generation,own_generation,state)
 SELECT $1::uuid,$2::uuid,$3,$4::uuid,$5,$6::uuid,LEAST(clock_timestamp()+interval '10 seconds',to_timestamp($7)), $8,$9,'active'
 WHERE to_timestamp($7)>clock_timestamp() ON CONFLICT DO NOTHING`, b.ConnectionID, b.InstanceID, b.RecipientID, b.SessionID, b.SessionEpoch, b.LeaseID, cap.ExpiresAt, b.Versions.Global, b.Versions.Own)
		if e != nil {
			return e
		}
		if row.RowsAffected() != 1 {
			return ErrFence
		}
		return nil
	})
	if err != nil {
		return ReceiverLease{}, err
	}
	return b, nil
}
func (m Messenger) RenewReceiver(ctx context.Context, b ReceiverLease, cap platform.Capability, snapshot OwnerFenceSnapshot, now time.Time) error {
	if m.DB == nil {
		return ErrFence
	}
	return pgx.BeginFunc(ctx, m.DB, func(tx pgx.Tx) error {
		if e := m.leaseGate(ctx, tx, b, cap, snapshot, now, true); e != nil {
			return e
		}
		row, e := tx.Exec(ctx, `UPDATE messenger_draft_quiet_receiver_leases SET lease_until=LEAST(clock_timestamp()+interval '10 seconds',to_timestamp($7))
 WHERE connection_id=$1::uuid AND instance_id=$2::uuid AND recipient_id=$3 AND session_id=$4::uuid AND session_epoch=$5 AND lease_id=$6::uuid AND lease_until>clock_timestamp()
 AND state='active' AND global_generation=$8 AND own_generation=$9 AND to_timestamp($7)>clock_timestamp()`, b.ConnectionID, b.InstanceID, b.RecipientID, b.SessionID, b.SessionEpoch, b.LeaseID, cap.ExpiresAt, b.Versions.Global, b.Versions.Own)
		if e != nil {
			return e
		}
		if row.RowsAffected() != 1 {
			return ErrFence
		}
		return nil
	})
}

// ConsumedPermitFence is the future trusted owner consume response's
// minimal generation envelope. It is not a reusable grant, not accepted
// from a browser and not a substitute for actually consuming the exact
// one-use owner permission. Its authenticated provider remains unregistered.
// Never let a fresh projection bless an old independently queued permit.
type ConsumedPermitFence struct {
	Context      FenceContext
	DispatchID   string
	RecipientID  int64
	SessionID    string
	SessionEpoch int64
	Versions     FenceVersions
	AuthorizedAt time.Time
}

func (p ConsumedPermitFence) matches(c FenceContext, b ReceiverLease, now time.Time) bool {
	return c.valid() && p.Context == c && platform.ValidID(p.DispatchID) && p.RecipientID == b.RecipientID && p.SessionID == b.SessionID && p.SessionEpoch == b.SessionEpoch && p.Versions == b.Versions && !p.AuthorizedAt.IsZero() && !p.AuthorizedAt.After(now) && now.Sub(p.AuthorizedAt) < time.Second
}
func (m Messenger) CheckActivityFence(ctx context.Context, b ReceiverLease, cap platform.Capability, snapshot OwnerFenceSnapshot, permit ConsumedPermitFence, now time.Time) error {
	if m.DB == nil {
		return ErrFence
	}
	return pgx.BeginFunc(ctx, m.DB, func(tx pgx.Tx) error { return m.CheckActivityFenceTx(ctx, tx, b, cap, snapshot, permit, now) })
}

// Same existing fence under the caller's final local acceptance transaction.
// This retains the context share lock through the local CAS, so an actual
// Receive/CloseReceiver cannot interleave with a positive app acceptance.
// This is an extra local guard, not an owner authorization or physical ACK.
func (m Messenger) CheckActivityFenceTx(ctx context.Context, tx pgx.Tx, b ReceiverLease, cap platform.Capability, snapshot OwnerFenceSnapshot, permit ConsumedPermitFence, now time.Time) error {
	if m.DB == nil || tx == nil || !permit.matches(m.Context, b, now) {
		return ErrFence
	}
	if e := m.leaseGate(ctx, tx, b, cap, snapshot, now, false); e != nil {
		return e
	}
	var current bool
	e := tx.QueryRow(ctx, `SELECT true FROM messenger_draft_quiet_receiver_leases WHERE connection_id=$1::uuid AND instance_id=$2::uuid AND recipient_id=$3 AND session_id=$4::uuid AND session_epoch=$5 AND lease_id=$6::uuid AND global_generation=$7 AND own_generation=$8 AND state='active' AND lease_until>clock_timestamp() FOR SHARE`, b.ConnectionID, b.InstanceID, b.RecipientID, b.SessionID, b.SessionEpoch, b.LeaseID, b.Versions.Global, b.Versions.Own).Scan(&current)
	if e != nil || !current {
		return ErrFence
	}
	// A lock wait must not extend owner snapshot or consume freshness. Use
	// actual DB time again while the same receiver/context locks are held.
	var fresh time.Time
	if e = tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&fresh); e != nil || !capMatches(cap, m.Context.Scope, b, fresh) || !snapshot.matches(m.Context, b, fresh) || !permit.matches(m.Context, b, fresh) {
		return ErrFence
	}
	return nil
}

// Disconnect does not delete the persisted expected row; an unacknowledged
// disconnected peer remains required until the bounded drain is unconfirmed.
func (m Messenger) CloseReceiver(ctx context.Context, b ReceiverLease) error {
	if m.DB == nil || !b.valid() {
		return ErrFence
	}
	return pgx.BeginFunc(ctx, m.DB, func(tx pgx.Tx) error {
		if _, e := m.contextTx(ctx, tx, true); e != nil {
			return e
		}
		_, e := tx.Exec(ctx, `UPDATE messenger_draft_quiet_receiver_leases SET state='closed',lease_until=LEAST(lease_until,clock_timestamp()) WHERE connection_id=$1::uuid AND instance_id=$2::uuid AND recipient_id=$3 AND session_id=$4::uuid AND session_epoch=$5 AND lease_id=$6::uuid`, b.ConnectionID, b.InstanceID, b.RecipientID, b.SessionID, b.SessionEpoch, b.LeaseID)
		return e
	})
}
