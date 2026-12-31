package auth

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/presence"
)

// Current-owner personal schedule CAS for the future actual settings adapter.
// This does not register an endpoint or enable delivery. An authenticated owner
// may only alter their own row; epoch, scope, mandatory policy and effective
// generation must all be current in the same transaction.
type personalQuietReviewSnapshot struct {
	Policy     draftQuietPolicy
	Version    int64
	Overridden bool
	Schedule   draftQuietSchedule
}

func validPersonalQuietReview(overridden bool, schedule draftQuietSchedule) bool {
	return schedule.valid() && (overridden || schedule == draftQuietDisabled())
}

func loadPersonalQuietReview(ctx context.Context, tx pgx.Tx, account int64) (personalQuietReviewSnapshot, error) {
	var out personalQuietReviewSnapshot
	if e := tx.QueryRow(ctx, `SELECT version,mandatory,enabled,zone,start_minute,end_minute FROM phara_draft_notification_quiet_policy WHERE singleton FOR SHARE`).Scan(&out.Policy.Version, &out.Policy.Mandatory, &out.Policy.Schedule.Enabled, &out.Policy.Schedule.Zone, &out.Policy.Schedule.Start, &out.Policy.Schedule.End); e != nil {
		return out, e
	}
	if out.Policy.Version < 1 || !out.Policy.Schedule.valid() {
		return out, draftQuietInvalid
	}
	out.Schedule = draftQuietDisabled()
	e := tx.QueryRow(ctx, `SELECT version,overridden,enabled,zone,start_minute,end_minute FROM phara_draft_notification_quiet_preferences WHERE account_id=$1 FOR UPDATE`, account).Scan(&out.Version, &out.Overridden, &out.Schedule.Enabled, &out.Schedule.Zone, &out.Schedule.Start, &out.Schedule.End)
	if errors.Is(e, pgx.ErrNoRows) {
		out.Version = 0
		out.Overridden = false
		out.Schedule = draftQuietDisabled()
		return out, nil
	}
	if e != nil {
		return out, e
	}
	if out.Version < 1 || !validPersonalQuietReview(out.Overridden, out.Schedule) {
		return out, draftQuietInvalid
	}
	return out, nil
}

func (s *Service) savePersonalQuietReview(parent context.Context, account int64, sessionHash []byte, expectedScope string, expectedPolicy, expectedPersonal int64, overridden bool, schedule draftQuietSchedule) (personalQuietReviewSnapshot, error) {
	if s.effectiveFenceReview == nil {
		return personalQuietReviewSnapshot{}, errEffectiveFence
	}
	if expectedScope == "" || expectedPolicy < 1 || expectedPersonal < 0 || expectedPersonal == math.MaxInt64 || !validPersonalQuietReview(overridden, schedule) {
		return personalQuietReviewSnapshot{}, draftQuietInvalid
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	var out personalQuietReviewSnapshot
	e := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		f, e := lockPresenceReviewIdentity(ctx, tx, account, sessionHash)
		if e != nil {
			return e
		}
		if f.proof.Binding.Scope != expectedScope {
			return presence.ErrDenied
		}
		old, e := loadPersonalQuietReview(ctx, tx, account)
		if e != nil {
			return e
		}
		if old.Policy.Version != expectedPolicy || old.Version != expectedPersonal {
			return presence.ErrConflict
		}
		if old.Policy.Mandatory {
			return draftQuietLocked
		}
		out = old
		if old.Overridden != overridden || old.Schedule != schedule {
			next := old.Version + 1
			if old.Version == 0 {
				_, e = tx.Exec(ctx, `INSERT INTO phara_draft_notification_quiet_preferences(account_id,version,overridden,enabled,zone,start_minute,end_minute) VALUES($1,$2,$3,$4,$5,$6,$7)`, account, next, overridden, schedule.Enabled, schedule.Zone, schedule.Start, schedule.End)
			} else {
				tag, err := tx.Exec(ctx, `UPDATE phara_draft_notification_quiet_preferences SET version=$2,overridden=$3,enabled=$4,zone=$5,start_minute=$6,end_minute=$7 WHERE account_id=$1 AND version=$8`, account, next, overridden, schedule.Enabled, schedule.Zone, schedule.Start, schedule.End, old.Version)
				e = err
				if e == nil && tag.RowsAffected() != 1 {
					return presence.ErrConflict
				}
			}
			if e != nil {
				return e
			}
			if e = s.recordEffectiveFence(ctx, tx, f.proof.Binding.Incarnation, account, effectiveQuietRecipient, next); e != nil {
				return e
			}
			out.Version = next
			out.Overridden = overridden
			out.Schedule = schedule
		}
		return presenceReviewIdentityStillCurrent(ctx, tx, f)
	})
	if e != nil {
		return personalQuietReviewSnapshot{}, e
	}
	return out, nil
}
