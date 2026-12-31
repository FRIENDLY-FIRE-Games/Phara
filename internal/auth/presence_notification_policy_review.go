package auth

// Actual protected mandatory notification policy owner action; unregistered.
// Distinct fresh-owner purpose and immutable action binding, no password/OTP
// or raw handle persisted. Version zero guard is not a known allowing policy.
import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/presence"
	"phara/internal/settings"
)

const notificationPolicyPurpose = "notification.policy.edit.v1"

type notificationPolicyIntentReview struct {
	ExpectedVersion int64           `json:"expectedVersion"`
	Mandatory       settings.Values `json:"mandatory"`
}
type notificationPolicyPreparedReview struct {
	Handle    string
	ExpiresAt time.Time
	Intent    notificationPolicyIntentReview
}

func notificationPolicyDigestReview(in notificationPolicyIntentReview) (notificationPolicyIntentReview, [32]byte, bool) {
	if in.ExpectedVersion < 0 || in.ExpectedVersion == math.MaxInt64 {
		return notificationPolicyIntentReview{}, [32]byte{}, false
	}
	checked, e := settings.ValidateNotificationReviewMandatory(in.Mandatory)
	if e != nil {
		return notificationPolicyIntentReview{}, [32]byte{}, false
	}
	in.Mandatory = checked
	raw, e := json.Marshal(in)
	if e != nil {
		return notificationPolicyIntentReview{}, [32]byte{}, false
	}
	return in, sha256.Sum256(append([]byte(notificationPolicyPurpose+"\x00"), raw...)), true
}
func (s *Service) prepareNotificationPolicyReview(parent context.Context, account int64, sessionHash []byte, in notificationPolicyIntentReview) (notificationPolicyPreparedReview, error) {
	in, digest, ok := notificationPolicyDigestReview(in)
	if !ok {
		return notificationPolicyPreparedReview{}, presence.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(parent, freshOwnerWorkTimeout)
	defer cancel()
	var out notificationPolicyPreparedReview
	e := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		f, e := s.lockFreshOwnerIdentityForPurpose(ctx, tx, account, sessionHash, false, freshOwnerNotificationPolicy)
		if e != nil {
			return e
		}
		a := f.authority
		current, _, e := lockNotificationPreferencePolicyReview(ctx, tx, true)
		if e != nil {
			return e
		}
		if current.Version != in.ExpectedVersion {
			return presence.ErrConflict
		}
		now := s.now().UTC()
		if !a.expires.After(now) {
			return pgx.ErrNoRows
		}
		deadline := now.Add(freshOwnerActionTTL)
		if a.expires.Before(deadline) {
			deadline = a.expires
		}
		var count int
		if e = tx.QueryRow(ctx, `SELECT count(*) FROM phara_presence_review_notification_policy_actions WHERE actor_id=$1 AND issued_at>$2`, account, now.Add(-10*time.Minute)).Scan(&count); e != nil {
			return e
		}
		if count >= 10 {
			return presence.ErrCapacity
		}
		if _, e = tx.Exec(ctx, `DELETE FROM phara_presence_review_notification_policy_actions WHERE actor_id=$1 AND issued_at<=$2`, account, now.Add(-10*time.Minute)); e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, `UPDATE phara_presence_review_notification_policy_actions SET state='invalidated' WHERE actor_id=$1 AND state='prepared'`, account); e != nil {
			return e
		}
		handle, hash := newToken()
		if _, e = tx.Exec(ctx, `INSERT INTO phara_presence_review_notification_policy_actions(challenge_hash,server_scope,incarnation,actor_id,session_hash,session_epoch,authority_revision,purpose,intent_hash,issued_at,expires_at,state) VALUES($1,$2::uuid,$3::uuid,$4,$5,$6,$7,$8,$9,$10,$11,'prepared')`, hash, a.scope, a.incarnation, account, a.sessionDigest[:], a.epoch, a.revision, notificationPolicyPurpose, digest[:], now, deadline); e != nil {
			return e
		}
		out = notificationPolicyPreparedReview{Handle: handle, ExpiresAt: deadline, Intent: in}
		return nil
	})
	if e != nil {
		return notificationPolicyPreparedReview{}, e
	}
	return out, nil
}
func (s *Service) applyNotificationPolicyReview(parent context.Context, account int64, sessionHash []byte, handle, password, code string, in notificationPolicyIntentReview) (freshOwnerResult, error) {
	in, digest, ok := notificationPolicyDigestReview(in)
	if !ok || !validToken(handle) {
		return freshOwnerObsolete, presence.ErrInvalid
	}
	return s.runFreshOwnerAction(parent, account, sessionHash, freshOwnerNotificationPolicy, password, code, func(ctx context.Context, tx freshOwnerQueryer, a freshOwnerAuthority) (*freshOwnerBoundAction, error) {
		current, initialized, e := lockNotificationPreferencePolicyReview(ctx, tx, true)
		if e != nil {
			return nil, e
		}
		if current.Version != in.ExpectedVersion {
			return nil, nil
		}
		var scope, inc, purpose, state string
		var actor, epoch, revision int64
		var session, stored []byte
		var issued, deadline time.Time
		e = tx.QueryRow(ctx, `SELECT server_scope::text,incarnation::text,actor_id,session_hash,session_epoch,authority_revision,purpose,intent_hash,issued_at,expires_at,state FROM phara_presence_review_notification_policy_actions WHERE challenge_hash=$1 FOR UPDATE`, hashToken(handle)).Scan(&scope, &inc, &actor, &session, &epoch, &revision, &purpose, &stored, &issued, &deadline, &state)
		if errors.Is(e, pgx.ErrNoRows) {
			return nil, nil
		}
		if e != nil {
			return nil, e
		}
		if scope != a.scope || inc != a.incarnation || actor != a.id || epoch != a.epoch || revision != a.revision || purpose != notificationPolicyPurpose || state != "prepared" || !bytes.Equal(session, a.sessionDigest[:]) || !bytes.Equal(stored, digest[:]) {
			return nil, nil
		}
		return &freshOwnerBoundAction{issued: issued, deadline: deadline, apply: func(ctx context.Context, tx pgx.Tx, now time.Time) error {
			marked, e := tx.Exec(ctx, `UPDATE phara_presence_review_notification_policy_actions SET state='consumed' WHERE challenge_hash=$1 AND state='prepared'`, hashToken(handle))
			if e != nil {
				return e
			}
			if marked.RowsAffected() != 1 {
				return presence.ErrConflict
			}
			if initialized && notificationReviewValuesEqual(current.Mandatory, in.Mandatory) {
				return nil
			}
			raw, e := json.Marshal(in.Mandatory)
			if e != nil {
				return e
			}
			next := current.Version + 1
			tag, e := tx.Exec(ctx, `UPDATE phara_presence_review_notification_policy SET initialized=true,version=$1,mandatory=$2::jsonb WHERE singleton AND version=$3`, next, string(raw), current.Version)
			if e != nil {
				return e
			}
			if tag.RowsAffected() != 1 {
				return presence.ErrConflict
			}
			if e = enqueueNotificationPreferenceFenceReview(ctx, tx, a.incarnation, "global", 0, next, now); e != nil {
				return e
			}
			return s.recordEffectiveFence(ctx, tx, a.incarnation, 0, effectivePreferenceGlobal, next)
		}}, nil
	})
}
