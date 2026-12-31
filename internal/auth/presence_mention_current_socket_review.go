package auth

// Review-only actual current owner socket transaction. No route, listener,
// ordinary startup or credential provisioning. The prior tagged fixture is
// deliberately unchanged; this production-shaped seam must receive its own
// isolated PG/HTTP proof before any positive readiness is permitted.
import (
	"bytes"
	"context"
	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
	"phara/internal/presence"
	"time"
)

func (o *ownerPresenceProductionReview) negotiateCurrentMentionSocketReview(ctx context.Context, ticket, handle string, body, mac []byte) ([]byte, []byte, error) {
	// The ordinary approved current manifest/owner binding remains an absolute
	// prerequisite; no test flag, token, or successful TLS shape lifts it.
	if o == nil || !o.mentionProviderReady(ctx) {
		return nil, nil, errPresenceOwnerProductionReview
	}
	return o.service.currentMentionSocketReview(ctx, o.config.Worker, o.config.Verifier, o.config.Scope, o.config.Incarnation, ticket, handle, body, mac)
}

func (s *Service) currentMentionSocketReview(parent context.Context, keys presence.NotificationWorkerKeys, verifier platform.Verifier, scope, inc, ticket, handle string, body, mac []byte) ([]byte, []byte, error) {
	if s == nil || s.db == nil || s.effectiveFenceReview == nil || s.effectiveFenceReview.scope != scope || s.effectiveFenceReview.incarnation != inc || verifier.Scope != scope || verifier.Audience != "messenger" || !validToken(handle) {
		return nil, nil, presence.ErrProjection
	}
	ctx, cancel := context.WithTimeout(parent, presence.NotificationPermitTTL)
	defer cancel()
	var q presence.MentionCurrentSocketRequest
	var socket, lease, connection string
	var observed time.Time
	e := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var now time.Time
		if e := tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&now); e != nil {
			return e
		}
		var e error
		q, e = presence.VerifyMentionCurrentSocketRequest(keys, now, ticket, handle, body, mac)
		if e != nil || q.Intent.Scope != scope || q.Intent.Incarnation != inc {
			return presence.ErrProjection
		}
		cap, e := verifier.Verify(ticket, now)
		if e != nil || !q.Matches(cap) {
			return presence.ErrProjection
		}
		// Reuse actual owner current human recipient, preference/quiet and current
		// effective revision locks before exact consumed permit validation.
		authority, e := lockPresenceNotificationRevisionReview(ctx, tx, q.Intent)
		if e != nil {
			return e
		}
		quiet, e := lockNotificationQuietReviewMode(ctx, tx, q.Intent, true)
		if e != nil {
			return e
		}
		pref, e := lockNotificationPreferencesForPermitReview(ctx, tx, q.Intent)
		if e != nil {
			return e
		}
		var sessionEnd, leaseEnd time.Time
		var admin bool
		// No raw cookie or caller-selected connection/lease identifier. Opaque
		// handle was created under current authenticated owner session. Require the
		// same signed recipient capability, current DB session epoch, actual role
		// and MFA capability match, exact scope and recovery incarnation, human.
		e = tx.QueryRow(ctx, `SELECT l.id::text,l.connection_id::text,l.expires_at,w.expires_at,a.is_first_admin AND w.mfa_verified FROM phara_presence_review_connection_handles h JOIN phara_presence_review_leases l ON l.id=h.lease_id JOIN phara_web_sessions w ON w.account_id=l.account_id AND w.platform_session_id=l.session_id AND w.platform_session_epoch=l.session_epoch JOIN phara_accounts a ON a.id=l.account_id CROSS JOIN phara_platform_config p CROSS JOIN phara_presence_review_epoch e WHERE h.handle_hash=$1 AND l.account_id=$2 AND l.session_id=$3::uuid AND l.session_epoch=$4 AND l.incarnation=$5::uuid AND p.singleton AND p.server_scope=$6::uuid AND e.singleton AND e.phase='open' AND e.incarnation=l.incarnation AND a.activated_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id) FOR SHARE OF h,l,w,a,p,e`, hashToken(handle), q.Intent.Recipient, q.Session, q.SessionEpoch, inc, scope).Scan(&lease, &connection, &leaseEnd, &sessionEnd, &admin)
		if e != nil || admin != cap.Has("platform:admin") || sessionEnd.Unix() < cap.ExpiresAt {
			return presence.ErrProjection
		}
		// Lock the canonical consumed row, not just its UUID. Exact stored intent
		// hash protects recipient/channel/membership substitution even if different
		// accounts happen to share the same effective generation pair.
		var digest []byte
		var state, permit, worker, consume string
		var rev presence.NotificationRevision
		var issued, expiry time.Time
		e = tx.QueryRow(ctx, `SELECT intent_hash,state,COALESCE(permit_id::text,''),worker_lease::text,COALESCE(consume_request_id::text,''),COALESCE(availability_revision,0),COALESCE(quiet_global,0),COALESCE(quiet_personal,0),COALESCE(authority_revision,0),COALESCE(preferences_revision,0),COALESCE(preference_policy_revision,0),issued_at,expires_at FROM phara_presence_review_notification_permits WHERE incarnation=$1::uuid AND dispatch_id=$2::uuid AND surface='in-app' FOR UPDATE`, inc, q.Intent.DispatchID).Scan(&digest, &state, &permit, &worker, &consume, &rev.Availability, &rev.QuietGlobal, &rev.QuietPersonal, &rev.Authority, &rev.Preferences, &rev.PreferencePolicy, &issued, &expiry)
		if e != nil {
			return e
		}
		if e = tx.QueryRow(ctx, `SELECT global_generation,recipient_generation FROM phara_presence_review_effective_permits WHERE incarnation=$1::uuid AND dispatch_id=$2::uuid AND surface='in-app' FOR SHARE`, inc, q.Intent.DispatchID).Scan(&rev.EffectiveGlobal, &rev.EffectiveRecipient); e != nil {
			return e
		}
		exactHash, valid := presence.NotificationIntentDigest(q.Intent)
		if !valid || !bytes.Equal(digest, exactHash[:]) || state != "consumed" || permit != q.Permit.ID || worker != q.WorkerLease || consume != q.ConsumeRequestID || rev != q.Permit.Revision || issued.UnixMilli() != q.Permit.IssuedAt || expiry.UnixMilli() != q.Permit.ExpiresAt {
			return presence.ErrProjection
		}
		authority, e = lockPresenceNotificationRevisionReview(ctx, tx, q.Intent)
		if e != nil {
			return e
		}
		if e = tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&now); e != nil {
			return e
		}
		exact, e := presence.VerifyMentionCurrentSocketRequest(keys, now, ticket, handle, body, mac)
		deadline := time.UnixMilli(q.ExpiresAt)
		if e != nil || exact != q || !leaseEnd.After(now) || !sessionEnd.After(now) || !expiry.After(now) || deadline.After(leaseEnd) || deadline.After(sessionEnd) || deadline.After(expiry) {
			return presence.ErrProjection
		}
		req := presence.NotificationWorkerRequest{Intent: q.Intent, Access: q.Access, ExistingNotification: q.ExistingNotification}
		current, in, e := notificationOwnerReviewInput(authority, quiet, pref, req, now)
		if e != nil {
			return e
		}
		if e = s.bindEffectiveFenceRevisions(ctx, tx, q.Intent, &current); e != nil || current != rev || !notificationOwnerReviewAllows(req, in, authority.status) {
			return presence.ErrProjection
		}
		var repeated bool
		// Serialized by consumed permit row lock, do not allocate another socket
		// binding for this dispatch/worker/permit. Final app ACK remains separately
		// durable, and future supervised local worker has no startup catch-up.
		if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM phara_presence_review_app_socket_bindings WHERE dispatch_id=$1::uuid AND worker_lease=$2::uuid AND permit_id=$3::uuid) OR EXISTS(SELECT 1 FROM phara_presence_review_app_presentations WHERE incarnation=$4::uuid AND dispatch_id=$1::uuid AND surface='in-app')`, q.Intent.DispatchID, q.WorkerLease, q.Permit.ID, inc).Scan(&repeated); e != nil || repeated {
			return presence.ErrProjection
		}
		if e = tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&observed); e != nil || !deadline.After(observed) {
			return presence.ErrProjection
		}
		socket = platform.RandomID()
		_, e = tx.Exec(ctx, `INSERT INTO phara_presence_review_app_socket_bindings(id,challenge,handle_hash,lease_id,dispatch_id,worker_lease,permit_id,consume_request_id,expires_at) VALUES($1::uuid,$2::uuid,$3,$4::uuid,$5::uuid,$6::uuid,$7::uuid,$8::uuid,$9)`, socket, q.Challenge, hashToken(handle), lease, q.Intent.DispatchID, q.WorkerLease, q.Permit.ID, q.ConsumeRequestID, deadline)
		return e
	})
	if e != nil {
		return nil, nil, presence.ErrProjection
	}
	var now time.Time
	if e = s.db.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&now); e != nil {
		return nil, nil, presence.ErrProjection
	}
	return presence.SignMentionCurrentSocketProof(keys, now, q, body, socket, lease, connection, observed)
}
