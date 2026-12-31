package auth

// Review-only actual narrow owner account notification preference persistence.
// No ordinary settings endpoint, no inferred defaults, no actual delivery.
import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
	"phara/internal/presence"
	"phara/internal/settings"
)

type notificationPreferencesReviewSnapshot struct {
	Version       int64
	PolicyVersion int64
	Flags         settings.Values
	Mandatory     settings.Values
}

// Guard row may be version zero only before explicit protected initialization.
func lockNotificationPreferencePolicyReview(ctx context.Context, tx freshOwnerQueryer, exclusive bool) (settings.Policy, bool, error) {
	var p settings.Policy
	var initialized bool
	var raw []byte
	query := `SELECT version,initialized,mandatory FROM phara_presence_review_notification_policy WHERE singleton FOR SHARE`
	if exclusive {
		query = `SELECT version,initialized,mandatory FROM phara_presence_review_notification_policy WHERE singleton FOR UPDATE`
	}
	if e := tx.QueryRow(ctx, query).Scan(&p.Version, &initialized, &raw); e != nil {
		return p, false, e
	}
	if !platform.DecodeStrictJSON(raw, &p.Mandatory) || p.Mandatory == nil {
		return settings.Policy{}, false, presence.ErrProjection
	}
	if !initialized {
		if p.Version != 0 || len(p.Mandatory) != 0 {
			return settings.Policy{}, false, presence.ErrProjection
		}
		return p, false, nil
	}
	p, e := settings.ValidateNotificationReviewPolicy(p)
	if e != nil {
		return settings.Policy{}, false, e
	}
	return p, true, nil
}
func lockNotificationPreferenceRowReview(ctx context.Context, tx freshOwnerQueryer, account int64, exclusive bool) (int64, settings.Values, error) {
	var version int64
	var raw []byte
	query := `SELECT version,flags FROM phara_presence_review_notification_preferences WHERE account_id=$1 FOR SHARE`
	if exclusive {
		query = `SELECT version,flags FROM phara_presence_review_notification_preferences WHERE account_id=$1 FOR UPDATE`
	}
	if e := tx.QueryRow(ctx, query, account).Scan(&version, &raw); e != nil {
		return 0, nil, e
	}
	var values settings.Values
	if version < 1 || !platform.DecodeStrictJSON(raw, &values) {
		return 0, nil, presence.ErrProjection
	}
	values, e := settings.ValidateNotificationReviewValues(values, true)
	if e != nil {
		return 0, nil, e
	}
	return version, values, nil
}
func enqueueNotificationPreferenceFenceReview(ctx context.Context, tx pgx.Tx, incarnation, kind string, account, revision int64, now time.Time) error {
	_, e := tx.Exec(ctx, `INSERT INTO phara_presence_review_notification_pref_fences(incarnation,kind,account_id,generation,created_at) VALUES($1::uuid,$2,$3,$4,$5)`, incarnation, kind, account, revision, now)
	return e
}

// Actual current human self CAS. Version 0 only for explicit full account
// initialization after known protected policy; no automatic insert on read.
// Existing account patches only unlocked supported notification fields.
func (s *Service) saveNotificationPreferencesReview(parent context.Context, account int64, sessionHash []byte, expected, expectedPolicy int64, patch settings.Values) (notificationPreferencesReviewSnapshot, error) {
	if expected < 0 || expected == math.MaxInt64 || expectedPolicy < 1 {
		return notificationPreferencesReviewSnapshot{}, presence.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	var out notificationPreferencesReviewSnapshot
	e := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		f, e := lockPresenceReviewIdentity(ctx, tx, account, sessionHash)
		if e != nil {
			return e
		}
		p, initialized, e := lockNotificationPreferencePolicyReview(ctx, tx, false)
		if e != nil {
			return e
		}
		if !initialized {
			return presence.ErrProjection
		}
		if p.Version != expectedPolicy {
			return presence.ErrConflict
		}
		oldVersion, old, e := lockNotificationPreferenceRowReview(ctx, tx, account, true)
		exists := e == nil
		if e != nil && !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		if exists && oldVersion != expected || !exists && expected != 0 {
			return presence.ErrConflict
		}
		values, e := settings.PatchNotificationReviewValues(old, patch, exists, p)
		if e != nil {
			return e
		}
		nextVersion := oldVersion
		if !exists || !notificationReviewValuesEqual(old, values) {
			raw, e := json.Marshal(values)
			if e != nil {
				return e
			}
			nextVersion = oldVersion + 1
			if !exists {
				_, e = tx.Exec(ctx, `INSERT INTO phara_presence_review_notification_preferences(account_id,version,flags) VALUES($1,$2,$3::jsonb)`, account, nextVersion, string(raw))
			} else {
				tag, err := tx.Exec(ctx, `UPDATE phara_presence_review_notification_preferences SET version=$2,flags=$3::jsonb WHERE account_id=$1 AND version=$4`, account, nextVersion, string(raw), oldVersion)
				e = err
				if e == nil && tag.RowsAffected() != 1 {
					return presence.ErrConflict
				}
			}
			if e != nil {
				return e
			}
			if e = enqueueNotificationPreferenceFenceReview(ctx, tx, f.proof.Binding.Incarnation, "recipient", account, nextVersion, f.proof.CheckedAt); e != nil {
				return e
			}
			if e = s.recordEffectiveFence(ctx, tx, f.proof.Binding.Incarnation, account, effectivePreferenceRecipient, nextVersion); e != nil {
				return e
			}
		}
		if e = presenceReviewIdentityStillCurrent(ctx, tx, f); e != nil {
			return e
		}
		out = notificationPreferencesReviewSnapshot{Version: nextVersion, PolicyVersion: p.Version, Flags: values, Mandatory: p.Mandatory}
		return nil
	})
	if e != nil {
		return notificationPreferencesReviewSnapshot{}, e
	}
	return out, nil
}
func (s *Service) ownNotificationPreferencesReview(parent context.Context, account int64, sessionHash []byte) (notificationPreferencesReviewSnapshot, error) {
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	var out notificationPreferencesReviewSnapshot
	e := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		f, e := lockPresenceReviewIdentity(ctx, tx, account, sessionHash)
		if e != nil {
			return e
		}
		p, initialized, e := lockNotificationPreferencePolicyReview(ctx, tx, false)
		if e != nil {
			return e
		}
		if !initialized {
			return presence.ErrProjection
		}
		v, flags, e := lockNotificationPreferenceRowReview(ctx, tx, account, false)
		if e != nil {
			return e
		}
		if e = presenceReviewIdentityStillCurrent(ctx, tx, f); e != nil {
			return e
		}
		out = notificationPreferencesReviewSnapshot{Version: v, PolicyVersion: p.Version, Flags: flags, Mandatory: p.Mandatory}
		return nil
	})
	if e != nil {
		return notificationPreferencesReviewSnapshot{}, e
	}
	return out, nil
}
func notificationReviewValuesEqual(a, b settings.Values) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if string(v) != string(b[k]) {
			return false
		}
	}
	return true
}

// Actual owner-only permit preference authority while caller holds verified
// current recipient account lock. No missing row/policy default fallback.
type notificationPreferenceDecisionReview struct {
	preferenceVersion, policyVersion int64
	allow                            bool
}

func lockNotificationPreferencesForPermitReview(ctx context.Context, tx pgx.Tx, in presence.NotificationIntent) (notificationPreferenceDecisionReview, error) {
	p, initialized, e := lockNotificationPreferencePolicyReview(ctx, tx, false)
	if e != nil {
		return notificationPreferenceDecisionReview{}, e
	}
	if !initialized {
		return notificationPreferenceDecisionReview{}, presence.ErrProjection
	}
	version, flags, e := lockNotificationPreferenceRowReview(ctx, tx, in.Recipient, false)
	if e != nil {
		return notificationPreferenceDecisionReview{}, e
	}
	// Initial version-one special mentions are text channels. Direct flag is
	// separate for a future actual direct notification caller, not guessed.
	allow, e := settings.ResolveNotificationReview(flags, version, p, in.Surface, false)
	if e != nil {
		return notificationPreferenceDecisionReview{}, e
	}
	return notificationPreferenceDecisionReview{preferenceVersion: version, policyVersion: p.Version, allow: allow}, nil
}
