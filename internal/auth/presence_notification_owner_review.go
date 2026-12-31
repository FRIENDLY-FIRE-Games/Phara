package auth

// Review-only actual owner reserve/consume transaction. Dedicated trusted
// Messenger worker signatures attest current exact membership/visibility and
// existing preference; owner independently reads current recipient/DND +
// exact previously reviewed quiet policy and fence generations. No ordinary
// endpoint or real delivery. Error/unknown never gives a positive receipt.
import (
	"bytes"
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/presence"
)

type notificationQuietReview struct {
	effective        draftQuietSchedule
	global, personal int64
}

// Exact d5866e policy/fence consistency; account lock acquired before this.
func lockNotificationQuietReview(ctx context.Context, tx pgx.Tx, in presence.NotificationIntent) (notificationQuietReview, error) {
	return lockNotificationQuietReviewMode(ctx, tx, in, false)
}
func lockNotificationQuietReviewMode(ctx context.Context, tx pgx.Tx, in presence.NotificationIntent, effectiveMode bool) (notificationQuietReview, error) {
	var out notificationQuietReview
	var policy draftQuietPolicy
	var own draftQuietSchedule
	var ownVersion int64
	var overridden bool
	e := tx.QueryRow(ctx, `SELECT version,mandatory,enabled,zone,start_minute,end_minute FROM phara_draft_notification_quiet_policy WHERE singleton FOR SHARE`).Scan(&policy.Version, &policy.Mandatory, &policy.Schedule.Enabled, &policy.Schedule.Zone, &policy.Schedule.Start, &policy.Schedule.End)
	if e != nil {
		return out, e
	}
	e = tx.QueryRow(ctx, `SELECT version,overridden,enabled,zone,start_minute,end_minute FROM phara_draft_notification_quiet_preferences WHERE account_id=$1 FOR SHARE`, in.Recipient).Scan(&ownVersion, &overridden, &own.Enabled, &own.Zone, &own.Start, &own.End)
	if e != nil && !errors.Is(e, pgx.ErrNoRows) {
		return out, e
	}
	effective := policy.Schedule
	if policy.Version <= 0 || !effective.valid() || ownVersion < 0 || ownVersion > 0 && !own.valid() || overridden && ownVersion == 0 {
		return out, draftQuietInvalid
	}
	if !policy.Mandatory && overridden {
		effective = own
	}
	if effectiveMode {
		out.global = policy.Version
		out.personal = ownVersion
		out.effective = effective
		return out, nil
	}
	var absent bool
	if e = tx.QueryRow(ctx, `SELECT to_regclass('public.phara_presence_review_effective_global') IS NULL`).Scan(&absent); e != nil || !absent {
		return notificationQuietReview{}, errEffectiveFence
	}
	e = tx.QueryRow(ctx, `SELECT global_generation FROM phara_draft_quiet_fence_context WHERE singleton AND server_scope=$1::uuid AND incarnation=$2::uuid AND phase='open' FOR SHARE`, in.Scope, in.Incarnation).Scan(&out.global)
	if e != nil {
		return out, e
	}
	e = tx.QueryRow(ctx, `SELECT own_generation FROM phara_draft_quiet_fence_recipient WHERE recipient_id=$1 FOR SHARE`, in.Recipient).Scan(&out.personal)
	if e != nil && !errors.Is(e, pgx.ErrNoRows) {
		return out, e
	}
	if out.global != policy.Version || out.personal != ownVersion {
		return notificationQuietReview{}, draftQuietInvalid
	}
	out.effective = effective
	return out, nil
}
func notificationOwnerReviewInput(a presenceNotificationAuthority, q notificationQuietReview, pref notificationPreferenceDecisionReview, r presence.NotificationWorkerRequest, now time.Time) (presence.NotificationRevision, presence.EffectiveInput, error) {
	rev := presence.NotificationRevision{Availability: a.settings.AvailabilityRevision, QuietGlobal: q.global, QuietPersonal: q.personal, Authority: a.accountRevision, Preferences: pref.preferenceVersion, PreferencePolicy: pref.policyVersion}
	quiet, e := q.effective.quietAt(now)
	if e != nil {
		return rev, presence.EffectiveInput{}, e
	}
	decision := presence.Allow
	if quiet {
		decision = presence.Deny
	}
	existing := r.ExistingNotification
	if !pref.allow {
		existing = presence.Deny
	}
	return rev, presence.EffectiveInput{Mode: a.settings.Mode, ModeKnown: true, Quiet: decision, Access: r.Access, ExistingNotification: existing}, nil
}
func notificationOwnerReviewAllows(q presence.NotificationWorkerRequest, in presence.EffectiveInput, status presence.BaseStatus) bool {
	return presence.PermitsOptional(presence.OptionalNotification, in) && (q.Intent.Reasons != presence.MentionReasonHere || status == presence.Online && in.Mode == presence.Available)
}

// Authenticated signed request only. No raw bearer, recipient-supplied policy,
// arbitrary service URL, or user-visible suppression reason. A trusted service
// identity/key route and current worker signed authority must be configured by
// future reviewed composition; this method remains entirely private dormant.
func (s *Service) notificationOwnerReview(parent context.Context, keys presence.NotificationWorkerKeys, body, mac []byte) ([]byte, []byte, error) {
	ctx, cancel := context.WithTimeout(parent, presence.NotificationPermitTTL)
	defer cancel()
	var q presence.NotificationWorkerRequest
	var permit presence.NotificationPermit
	positive := false
	e := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var now time.Time
		if e := tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); e != nil {
			return e
		}
		var e error
		q, e = presence.VerifyNotificationWorkerRequest(keys, now, body, mac)
		if e != nil {
			return e
		}
		intentHash, valid := presence.NotificationIntentDigest(q.Intent)
		if !valid {
			return presence.ErrProjection
		}
		authority, e := lockPresenceNotificationRevisionReview(ctx, tx, q.Intent)
		if e != nil {
			return e
		}
		quiet, e := lockNotificationQuietReviewMode(ctx, tx, q.Intent, s.effectiveFenceReview != nil)
		if e != nil {
			return e
		}
		pref, e := lockNotificationPreferencesForPermitReview(ctx, tx, q.Intent)
		if e != nil {
			return e
		}
		// Quiet locks may wait; refresh DB current lease/idle state after them.
		authority, e = lockPresenceNotificationRevisionReview(ctx, tx, q.Intent)
		if e != nil {
			return e
		}
		if e = tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); e != nil {
			return e
		}
		// Recompute actual current wall-clock schedule after locks and exact
		// request freshness, not transaction start or remote clock assertion.
		exact, e := presence.VerifyNotificationWorkerRequest(keys, now, body, mac)
		if e != nil || exact != q {
			return presence.ErrProjection
		}
		rev, in, e := notificationOwnerReviewInput(authority, quiet, pref, q, now)
		if e != nil {
			return e
		}
		if e = s.bindEffectiveFenceRevisions(ctx, tx, q.Intent, &rev); e != nil {
			return e
		}
		allowed := notificationOwnerReviewAllows(q, in, authority.status)
		if q.Operation == presence.NotificationReserve {
			issued := time.UnixMilli(now.UnixMilli())
			deadline := time.UnixMilli(q.ExpiresAt)
			if !allowed {
				// Known denial is a terminal durable outcome for this exact
				// dispatch/surface. It cannot be retried after policy changes.
				_, e = tx.Exec(ctx, `INSERT INTO phara_presence_review_notification_permits(incarnation,dispatch_id,surface,intent_hash,worker_lease,reserve_request_id,issued_at,expires_at,state) VALUES($1::uuid,$2::uuid,$3,$4,$5::uuid,$6::uuid,$7,$8,'denied') ON CONFLICT DO NOTHING`, q.Intent.Incarnation, q.Intent.DispatchID, q.Intent.Surface, intentHash[:], q.WorkerLease, q.ID, issued, deadline)
				return e
			}
			// Reuse pure sign policy validation; final receipt is separately
			// signed against exact worker request/lease and operation.
			permit, _, _, e = presence.SignNotificationPermitReview(keys.Response, now, q.Intent, rev, in, true, authority.status)
			if e != nil {
				return e
			}
			if q.ExpiresAt < permit.ExpiresAt {
				permit.ExpiresAt = q.ExpiresAt
				deadline = time.UnixMilli(q.ExpiresAt)
			} else {
				deadline = time.UnixMilli(permit.ExpiresAt)
			}
			tag, e := tx.Exec(ctx, `INSERT INTO phara_presence_review_notification_permits(incarnation,dispatch_id,surface,intent_hash,worker_lease,reserve_request_id,permit_id,availability_revision,quiet_global,quiet_personal,authority_revision,preferences_revision,preference_policy_revision,issued_at,expires_at,state) VALUES($1::uuid,$2::uuid,$3,$4,$5::uuid,$6::uuid,$7::uuid,$8,$9,$10,$11,$12,$13,$14,$15,'reserved') ON CONFLICT DO NOTHING`, q.Intent.Incarnation, q.Intent.DispatchID, q.Intent.Surface, intentHash[:], q.WorkerLease, q.ID, permit.ID, rev.Availability, rev.QuietGlobal, rev.QuietPersonal, rev.Authority, rev.Preferences, rev.PreferencePolicy, issued, deadline)
			if e != nil {
				return e
			}
			positive = tag.RowsAffected() == 1
			if positive && s.effectiveFenceReview != nil {
				if _, e = tx.Exec(ctx, `INSERT INTO phara_presence_review_effective_permits(incarnation,dispatch_id,surface,global_generation,recipient_generation) VALUES($1::uuid,$2::uuid,$3,$4,$5)`, q.Intent.Incarnation, q.Intent.DispatchID, q.Intent.Surface, rev.EffectiveGlobal, rev.EffectiveRecipient); e != nil {
					return e
				}
			}
			return nil
		}
		// Consume exact previously reserved permit once. No changed dispatch,
		// membership, sender, surface, lease or revision can authorize it.
		var digest []byte
		var lease, id, state, reservedRequest string
		var saved presence.NotificationRevision
		var issued, deadline time.Time
		e = tx.QueryRow(ctx, `SELECT intent_hash,worker_lease::text,COALESCE(permit_id::text,''),state,reserve_request_id::text,COALESCE(availability_revision,0),COALESCE(quiet_global,0),COALESCE(quiet_personal,0),COALESCE(authority_revision,0),COALESCE(preferences_revision,0),COALESCE(preference_policy_revision,0),issued_at,expires_at FROM phara_presence_review_notification_permits WHERE incarnation=$1::uuid AND dispatch_id=$2::uuid AND surface=$3 FOR UPDATE`, q.Intent.Incarnation, q.Intent.DispatchID, q.Intent.Surface).Scan(&digest, &lease, &id, &state, &reservedRequest, &saved.Availability, &saved.QuietGlobal, &saved.QuietPersonal, &saved.Authority, &saved.Preferences, &saved.PreferencePolicy, &issued, &deadline)
		if errors.Is(e, pgx.ErrNoRows) {
			return nil
		}
		if e != nil {
			return e
		}
		if state != "reserved" || lease != q.WorkerLease || id != q.PermitID || reservedRequest == q.ID || !bytes.Equal(digest, intentHash[:]) {
			return nil
		}
		if s.effectiveFenceReview != nil {
			e = tx.QueryRow(ctx, `SELECT global_generation,recipient_generation FROM phara_presence_review_effective_permits WHERE incarnation=$1::uuid AND dispatch_id=$2::uuid AND surface=$3 FOR SHARE`, q.Intent.Incarnation, q.Intent.DispatchID, q.Intent.Surface).Scan(&saved.EffectiveGlobal, &saved.EffectiveRecipient)
			if e != nil && !errors.Is(e, pgx.ErrNoRows) {
				return e
			}
		}
		// Reservation row acquisition itself may wait. Refresh DB time and
		// actual live recipient status after this lock before consuming.
		authority, e = lockPresenceNotificationRevisionReview(ctx, tx, q.Intent)
		if e != nil {
			return e
		}
		if e = tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); e != nil {
			return e
		}
		exact, e = presence.VerifyNotificationWorkerRequest(keys, now, body, mac)
		if e != nil || exact != q {
			return presence.ErrProjection
		}
		pref, e = lockNotificationPreferencesForPermitReview(ctx, tx, q.Intent)
		if e != nil {
			return e
		}
		rev, in, e = notificationOwnerReviewInput(authority, quiet, pref, q, now)
		if e != nil {
			return e
		}
		if e = s.bindEffectiveFenceRevisions(ctx, tx, q.Intent, &rev); e != nil {
			return e
		}
		allowed = notificationOwnerReviewAllows(q, in, authority.status)
		if !allowed || saved != rev || !deadline.After(now) {
			_, e = tx.Exec(ctx, `UPDATE phara_presence_review_notification_permits SET state='obsolete',consume_request_id=$4::uuid WHERE incarnation=$1::uuid AND dispatch_id=$2::uuid AND surface=$3 AND state='reserved'`, q.Intent.Incarnation, q.Intent.DispatchID, q.Intent.Surface, q.ID)
			return e
		}
		tag, e := tx.Exec(ctx, `UPDATE phara_presence_review_notification_permits SET state='consumed',consume_request_id=$4::uuid WHERE incarnation=$1::uuid AND dispatch_id=$2::uuid AND surface=$3 AND state='reserved'`, q.Intent.Incarnation, q.Intent.DispatchID, q.Intent.Surface, q.ID)
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 1 {
			return nil
		}
		permit = presence.NotificationPermit{ID: id, Intent: q.Intent, Revision: saved, IssuedAt: issued.UnixMilli(), ExpiresAt: deadline.UnixMilli()}
		positive = true
		return nil
	})
	if e != nil || !positive {
		return nil, nil, presence.ErrProjection
	}
	// Never return a positive response before actual commit. A lost/expired
	// response leaves terminal or reserved state; no retry can remint dispatch.
	var now time.Time
	if e = s.db.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); e != nil {
		return nil, nil, presence.ErrProjection
	}
	return presence.SignNotificationWorkerReceipt(keys, now, q, body, permit)
}
