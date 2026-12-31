package auth

// Review-only actual current owner app admission/ACK. Not a real notification
// sender. Uses the exact v2 socket proof, live signed recipient capability,
// current owner tuple and locally asserted durable receiver identity.
import (
	"bytes"
	"context"
	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
	"phara/internal/presence"
	"time"
)

func (o *ownerPresenceProductionReview) currentMentionAppReview(ctx context.Context, ticket string, body, mac []byte) ([]byte, []byte, error) {
	if o == nil || !o.mentionProviderReady(ctx) {
		return nil, nil, errPresenceOwnerProductionReview
	}
	return o.service.currentMentionAppOwnerReview(ctx, o.config.Worker, o.config.Verifier, o.config.Scope, o.config.Incarnation, ticket, body, mac)
}
func (s *Service) currentMentionAppOwnerReview(parent context.Context, keys presence.NotificationWorkerKeys, verifier platform.Verifier, scope, inc, ticket string, body, mac []byte) ([]byte, []byte, error) {
	if s == nil || s.db == nil || s.effectiveFenceReview == nil || s.effectiveFenceReview.scope != scope || s.effectiveFenceReview.incarnation != inc || verifier.Scope != scope || verifier.Audience != "messenger" {
		return nil, nil, presence.ErrProjection
	}
	ctx, cancel := context.WithTimeout(parent, presence.NotificationPermitTTL)
	defer cancel()
	var q presence.MentionCurrentAppRequest
	positive := false
	e := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var now time.Time
		if e := tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&now); e != nil {
			return e
		}
		var e error
		var p presence.MentionCurrentSocketProof
		q, p, e = presence.VerifyMentionCurrentAppRequest(keys, now, ticket, body, mac)
		if e != nil {
			return e
		}
		b := q.Binding.Socket
		i := b.Intent
		cap, e := verifier.Verify(ticket, now)
		if e != nil || !b.Matches(cap) || i.Scope != scope || i.Incarnation != inc {
			return presence.ErrProjection
		}
		authority, e := lockPresenceNotificationRevisionReview(ctx, tx, i)
		if e != nil {
			return e
		}
		quiet, e := lockNotificationQuietReviewMode(ctx, tx, i, true)
		if e != nil {
			return e
		}
		pref, e := lockNotificationPreferencesForPermitReview(ctx, tx, i)
		if e != nil {
			return e
		}
		var leaseEnd, sessionEnd, socketEnd time.Time
		var admin bool
		e = tx.QueryRow(ctx, `SELECT l.expires_at,w.expires_at,z.expires_at,a.is_first_admin AND w.mfa_verified FROM phara_presence_review_app_socket_bindings z JOIN phara_presence_review_connection_handles h ON h.handle_hash=z.handle_hash AND h.lease_id=z.lease_id JOIN phara_presence_review_leases l ON l.id=z.lease_id JOIN phara_web_sessions w ON w.account_id=l.account_id AND w.platform_session_id=l.session_id AND w.platform_session_epoch=l.session_epoch JOIN phara_accounts a ON a.id=l.account_id WHERE l.id=$1::uuid AND l.connection_id=$2::uuid AND l.session_id=$3::uuid AND l.session_epoch=$4 AND l.account_id=$5 AND l.incarnation=$6::uuid AND z.id=$7::uuid AND z.challenge=$8::uuid AND z.dispatch_id=$9::uuid AND z.worker_lease=$10::uuid AND z.permit_id=$11::uuid AND z.consume_request_id=$12::uuid AND a.activated_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id) FOR SHARE OF z,h,l,w,a`, p.PresenceLease, p.Connection, p.Session, p.SessionEpoch, i.Recipient, inc, p.SocketBinding, p.Challenge, i.DispatchID, b.WorkerLease, b.Permit.ID, b.ConsumeRequestID).Scan(&leaseEnd, &sessionEnd, &socketEnd, &admin)
		if e != nil || admin != cap.Has("platform:admin") || sessionEnd.Unix() < cap.ExpiresAt {
			return presence.ErrProjection
		}
		var hash []byte
		var state, permit, worker, consume string
		var saved presence.NotificationRevision
		var issued, expiry time.Time
		e = tx.QueryRow(ctx, `SELECT intent_hash,state,COALESCE(permit_id::text,''),worker_lease::text,COALESCE(consume_request_id::text,''),COALESCE(availability_revision,0),COALESCE(quiet_global,0),COALESCE(quiet_personal,0),COALESCE(authority_revision,0),COALESCE(preferences_revision,0),COALESCE(preference_policy_revision,0),issued_at,expires_at FROM phara_presence_review_notification_permits WHERE incarnation=$1::uuid AND dispatch_id=$2::uuid AND surface='in-app' FOR UPDATE`, inc, i.DispatchID).Scan(&hash, &state, &permit, &worker, &consume, &saved.Availability, &saved.QuietGlobal, &saved.QuietPersonal, &saved.Authority, &saved.Preferences, &saved.PreferencePolicy, &issued, &expiry)
		if e != nil {
			return e
		}
		if e = tx.QueryRow(ctx, `SELECT global_generation,recipient_generation FROM phara_presence_review_effective_permits WHERE incarnation=$1::uuid AND dispatch_id=$2::uuid AND surface='in-app' FOR SHARE`, inc, i.DispatchID).Scan(&saved.EffectiveGlobal, &saved.EffectiveRecipient); e != nil {
			return e
		}
		digest, valid := presence.NotificationIntentDigest(i)
		if !valid || !bytes.Equal(hash, digest[:]) || state != "consumed" || permit != b.Permit.ID || worker != b.WorkerLease || consume != b.ConsumeRequestID || saved != b.Permit.Revision || issued.UnixMilli() != b.Permit.IssuedAt || expiry.UnixMilli() != b.Permit.ExpiresAt {
			return presence.ErrProjection
		}
		authority, e = lockPresenceNotificationRevisionReview(ctx, tx, i)
		if e != nil {
			return e
		}
		if e = tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&now); e != nil {
			return e
		}
		exact, p2, e := presence.VerifyMentionCurrentAppRequest(keys, now, ticket, body, mac)
		if e != nil || exact.ID != q.ID || p2 != p {
			return presence.ErrProjection
		}
		req := presence.NotificationWorkerRequest{Intent: i, Access: q.Access, ExistingNotification: q.ExistingNotification}
		current, in, e := notificationOwnerReviewInput(authority, quiet, pref, req, now)
		if e == nil {
			e = s.bindEffectiveFenceRevisions(ctx, tx, i, &current)
		}
		if e != nil || current != saved || !notificationOwnerReviewAllows(req, in, authority.status) || !leaseEnd.After(now) || !sessionEnd.After(now) || !socketEnd.After(now) || !expiry.After(now) {
			if q.Operation == presence.MentionAppAck {
				_, e = tx.Exec(ctx, `UPDATE phara_presence_review_app_presentations SET state='obsolete' WHERE incarnation=$1::uuid AND dispatch_id=$2::uuid AND surface='in-app' AND challenge=$3::uuid AND state='admitted'`, inc, i.DispatchID, q.Binding.Challenge)
				return e
			}
			return presence.ErrProjection
		}
		binding, e := presence.MentionCurrentAppBindingDigest(q.Binding)
		if e != nil {
			return e
		}
		var tagCount int64
		if q.Operation == presence.MentionAppAdmit {
			tag, e := tx.Exec(ctx, `INSERT INTO phara_presence_review_app_presentations(incarnation,dispatch_id,surface,challenge,binding_hash,admit_request,state) VALUES($1::uuid,$2::uuid,'in-app',$3::uuid,$4,$5::uuid,'admitted') ON CONFLICT DO NOTHING`, inc, i.DispatchID, q.Binding.Challenge, binding[:], q.ID)
			if e != nil {
				return e
			}
			tagCount = tag.RowsAffected()
		} else {
			tag, e := tx.Exec(ctx, `UPDATE phara_presence_review_app_presentations SET state='accepted',ack_request=$5::uuid WHERE incarnation=$1::uuid AND dispatch_id=$2::uuid AND surface='in-app' AND challenge=$3::uuid AND binding_hash=$4 AND state='admitted' AND admit_request<>$5::uuid`, inc, i.DispatchID, q.Binding.Challenge, binding[:], q.ID)
			if e != nil {
				return e
			}
			tagCount = tag.RowsAffected()
		}
		positive = tagCount == 1
		return nil
	})
	if e != nil || !positive {
		return nil, nil, presence.ErrProjection
	}
	var now time.Time
	if e = s.db.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&now); e != nil {
		return nil, nil, presence.ErrProjection
	}
	return presence.SignMentionCurrentAppReceipt(keys, now, ticket, q, body)
}
