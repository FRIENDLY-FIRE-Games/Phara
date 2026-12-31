package quietdelivery

import (
	"context"
	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
	"time"
)

// Exact receiver lease and dispatch binding for current verified ring permits.
func RingPermitDispatch(b ReceiverLease, dispatch string) platform.QuietPermitDispatch {
	return platform.QuietPermitDispatch{DispatchID: dispatch, ConnectionID: b.ConnectionID, InstanceID: b.InstanceID, LeaseID: b.LeaseID, GlobalGeneration: b.Versions.Global, OwnGeneration: b.Versions.Own}
}

func (m Messenger) ClaimVerifiedActivity(ctx context.Context, b ReceiverLease, cap platform.Capability, snapshotReceipt platform.VerifiedQuietPermitReceipt, dispatch string, v platform.VerifiedQuietPermitReceipt, now time.Time) error {
	r := v.Receipt()
	sr := snapshotReceipt.Receipt()
	if !sr.Valid(m.Context.Scope, m.Context.Incarnation, now) || sr.Operation != platform.QuietPermitSnapshot || sr.QuietPermitTarget != r.QuietPermitTarget || sr.GlobalGeneration != r.GlobalGeneration || sr.OwnGeneration != r.OwnGeneration || sr.AuthorityRevision != r.AuthorityRevision || sr.ObservedAt.Before(r.ObservedAt) {
		return ErrFence
	}
	snapshot := OwnerFenceSnapshot{Context: m.Context, RecipientID: sr.RecipientID, SessionID: sr.SessionID, SessionEpoch: sr.SessionEpoch, Versions: FenceVersions{sr.GlobalGeneration, sr.OwnGeneration}, ObservedAt: sr.ObservedAt}
	if m.DB == nil || !r.Valid(m.Context.Scope, m.Context.Incarnation, now) || r.Operation != platform.QuietPermitConsume || r.QuietPermitTarget != (platform.QuietPermitTarget{RecipientID: b.RecipientID, SessionID: b.SessionID, SessionEpoch: b.SessionEpoch}) || r.QuietPermitDispatch != RingPermitDispatch(b, dispatch) {
		return ErrFence
	}
	return pgx.BeginFunc(ctx, m.DB, func(tx pgx.Tx) error {
		if e := m.leaseGate(ctx, tx, b, cap, snapshot, now, false); e != nil {
			return e
		}
		var valid bool
		e := tx.QueryRow(ctx, `SELECT true FROM messenger_draft_quiet_receiver_leases WHERE connection_id=$1::uuid AND instance_id=$2::uuid AND recipient_id=$3 AND session_id=$4::uuid AND session_epoch=$5 AND lease_id=$6::uuid AND global_generation=$7 AND own_generation=$8 AND state='active' AND lease_until>clock_timestamp() FOR UPDATE`, b.ConnectionID, b.InstanceID, b.RecipientID, b.SessionID, b.SessionEpoch, b.LeaseID, b.Versions.Global, b.Versions.Own).Scan(&valid)
		if e != nil || !valid {
			return ErrFence
		}
		// Recheck local DB time after a potentially blocking lock; the exact permit
		// must still be fresh, not merely fresh when the request began.
		var dbNow time.Time
		if e = tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&dbNow); e != nil {
			return e
		}
		if !r.Valid(m.Context.Scope, m.Context.Incarnation, dbNow) || !sr.Valid(m.Context.Scope, m.Context.Incarnation, dbNow) || !snapshot.matches(m.Context, b, dbNow) || cap.ExpiresAt <= dbNow.Unix() {
			return ErrFence
		}
		row, e := tx.Exec(ctx, `INSERT INTO messenger_draft_quiet_writer_claims(dispatch_id,server_scope,incarnation,recipient_id,session_id,session_epoch,connection_id,instance_id,lease_id,global_generation,own_generation) VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5::uuid,$6,$7::uuid,$8::uuid,$9::uuid,$10,$11) ON CONFLICT DO NOTHING`, dispatch, r.Scope, r.Incarnation, b.RecipientID, b.SessionID, b.SessionEpoch, b.ConnectionID, b.InstanceID, b.LeaseID, b.Versions.Global, b.Versions.Own)
		if e != nil {
			return e
		}
		if row.RowsAffected() != 1 {
			return ErrFence
		}
		return nil
	})
}
