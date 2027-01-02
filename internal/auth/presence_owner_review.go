package auth

// Review-only owner adapter. No registered handler, normal runtime call, or
// schema embed. Caller must be a same-origin owner handler with canonical
// account/cookie context; never expose these private methods as JSON arguments.
import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
	"phara/internal/presence"
)

type presenceOwnerIdentity struct {
	proof  presence.HumanSession
	expiry time.Time
	admin  bool
}

// Lock current identity before per-account choice/activity. Existing session
// revoke/rotate or role/account update must serialize with the same account /
// session rows; no UPDATE/lock privilege is given to PlatformReader.
func lockPresenceReviewIdentity(ctx context.Context, tx pgx.Tx, account int64, sessionHash []byte) (presenceOwnerIdentity, error) {
	var f presenceOwnerIdentity
	if account <= 0 || len(sessionHash) != 32 {
		return f, presence.ErrDenied
	}
	if e := tx.QueryRow(ctx, `SELECT p.server_scope::text,e.incarnation::text FROM phara_platform_config p CROSS JOIN phara_presence_review_epoch e WHERE p.singleton AND e.singleton AND e.phase='open' FOR SHARE OF p,e`).Scan(&f.proof.Binding.Scope, &f.proof.Binding.Incarnation); e != nil {
		return f, e
	}
	f.proof.Binding.AccountID = account
	if e := tx.QueryRow(ctx, `SELECT w.platform_session_id::text,w.platform_session_epoch,w.expires_at,a.is_first_admin AND w.mfa_verified
    FROM phara_accounts a JOIN phara_web_sessions w ON w.account_id=a.id
    WHERE a.id=$1 AND w.token_hash=$2 AND w.expires_at>clock_timestamp() AND a.activated_at IS NOT NULL
    AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id)
    FOR UPDATE OF a FOR SHARE OF w`, account, sessionHash).Scan(&f.proof.SessionID, &f.proof.Epoch, &f.expiry, &f.admin); e != nil {
		return f, e
	}
	// DB wall time after locks, never browser time / transaction start time.
	if e := tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&f.proof.CheckedAt); e != nil {
		return f, e
	}
	f.proof.ValidUntil = f.proof.CheckedAt.Add(presence.ProofLifetime)
	if f.expiry.Before(f.proof.ValidUntil) {
		f.proof.ValidUntil = f.expiry
	}
	if !platform.ValidID(f.proof.Binding.Scope) || !platform.ValidID(f.proof.Binding.Incarnation) || !platform.ValidID(f.proof.SessionID) || f.proof.Epoch <= 0 || !f.expiry.After(f.proof.CheckedAt) {
		return presenceOwnerIdentity{}, presence.ErrDenied
	}
	f.proof.Human = true
	return f, nil
}
func lockPresenceReviewChoice(ctx context.Context, tx pgx.Tx, account int64) (presence.Settings, error) {
	var s presence.Settings
	if _, e := tx.Exec(ctx, `INSERT INTO phara_presence_review_choices(account_id) VALUES($1) ON CONFLICT DO NOTHING`, account); e != nil {
		return s, e
	}
	e := tx.QueryRow(ctx, `SELECT mode,COALESCE(label_id::text,''),version,availability_revision FROM phara_presence_review_choices WHERE account_id=$1 FOR UPDATE`, account).Scan(&s.Mode, &s.LabelID, &s.Version, &s.AvailabilityRevision)
	return s, e
}
func setPresenceReviewActivity(ctx context.Context, tx pgx.Tx, f presenceOwnerIdentity, activity, confirmed bool) error {
	// One monotonic aggregate only; not raw interaction or connection history.
	_, e := tx.Exec(ctx, `INSERT INTO phara_presence_review_activity(account_id,incarnation,last_activity,last_confirmed)
    VALUES($1,$2::uuid,CASE WHEN $4 THEN $3::timestamptz END,CASE WHEN $5 THEN $3::timestamptz END)
    ON CONFLICT(account_id) DO UPDATE SET incarnation=EXCLUDED.incarnation,
    last_activity=CASE WHEN phara_presence_review_activity.incarnation=EXCLUDED.incarnation THEN GREATEST(phara_presence_review_activity.last_activity,EXCLUDED.last_activity) ELSE EXCLUDED.last_activity END,
    last_confirmed=CASE WHEN phara_presence_review_activity.incarnation=EXCLUDED.incarnation THEN GREATEST(phara_presence_review_activity.last_confirmed,EXCLUDED.last_confirmed) ELSE EXCLUDED.last_confirmed END`, f.proof.Binding.AccountID, f.proof.Binding.Incarnation, f.proof.CheckedAt, activity, confirmed)
	if e != nil || !confirmed {
		return e
	}
	return checkpointPresenceReview(ctx, tx, f, f.proof.CheckedAt, false)
}

// Manual account choice is not an admin mutation. The owner CAS persists all
// three choices; enrolled optional delivery requires the signed fence mutation.
func (s *Service) selectPresenceReviewMode(parent context.Context, account int64, sessionHash []byte, expected int64, mode presence.Mode) (presence.Settings, error) {
	return s.selectPresenceReviewModeBound(parent, account, sessionHash, "", expected, mode)
}
func (s *Service) selectPresenceReviewModeBound(parent context.Context, account int64, sessionHash []byte, scope string, expected int64, mode presence.Mode) (presence.Settings, error) {
	// The separate voice-only preference is not changed by this account choice.
	if mode == presence.DoNotDisturb && !s.ordinaryPresenceDNDEntryAllowed() {
		return presence.Settings{}, presence.ErrInvalid
	}
	if s == nil || s.db == nil || s.presenceReview == nil || (mode != presence.Available && mode != presence.ManualAway && mode != presence.DoNotDisturb) {
		return presence.Settings{}, presence.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	var result presence.Settings
	e := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if config := s.workspaceAlertReviewConfig; config != nil {
			if _, found := config.Fence.Seed.Initial(account); found {
				var e error
				result, e = s.selectWorkspaceAlertOrdinaryModeReview(ctx, tx, account, sessionHash, scope, expected, mode)
				return e
			}
		}
		// Serialize the un-enrolled fallback with the existing exclusive
		// epoch-admission lock. An enrolled/pending epoch must never be
		// changed without writing its exact signed mutation event.
		ordinaryScope := s.presenceReview.Scope
		if scope != "" && scope != ordinaryScope {
			return presence.ErrDenied
		}
		if _, e := tx.Exec(ctx, "SELECT pg_advisory_xact_lock_shared(hashtextextended('phara:prospective-epoch:'||$1::text,0))", ordinaryScope); e != nil {
			return e
		}
		f, e := lockPresenceReviewIdentity(ctx, tx, account, sessionHash)
		if e != nil {
			return e
		}
		if f.proof.Binding.Scope != ordinaryScope || f.proof.Binding.Incarnation != s.presenceIncarnation || scope != "" && f.proof.Binding.Scope != scope {
			return presence.ErrDenied
		}
		old, e := lockPresenceReviewChoice(ctx, tx, account)
		if e != nil {
			return e
		}
		var safe bool
		if e = tx.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM public.phara_quiet_prospective_epochs ep WHERE ep.retired_at IS NULL AND (ep.server_scope<>$1::uuid OR ep.presence_incarnation<>$2::uuid OR ep.committed_at IS NULL OR ep.writer_receipt_sha256 IS NULL OR EXISTS(SELECT 1 FROM public.phara_quiet_prospective_policy_fences q WHERE q.delivery_epoch=ep.delivery_epoch AND q.recipient_id=$3)))`, f.proof.Binding.Scope, f.proof.Binding.Incarnation, account).Scan(&safe); e != nil {
			return e
		}
		if !safe {
			return presence.ErrDenied
		}
		if old.AvailabilityRevision == math.MaxInt64 && ((old.Mode == presence.DoNotDisturb) != (mode == presence.DoNotDisturb)) {
			return presence.ErrConflict
		}
		now := f.proof.CheckedAt
		state, e := presence.New(f.proof.Binding, old, time.Time{})
		if e != nil {
			return e
		}
		next, e := state.SelectMode(now, f.proof, expected, mode)
		if e != nil {
			return e
		}
		if next != old {
			tag, e := tx.Exec(ctx, `UPDATE phara_presence_review_choices SET mode=$2,version=$3,availability_revision=$4 WHERE account_id=$1 AND version=$5`, account, next.Mode, next.Version, next.AvailabilityRevision, old.Version)
			if e != nil {
				return e
			}
			if tag.RowsAffected() != 1 {
				return presence.ErrConflict
			}

		}
		if e = setPresenceReviewActivity(ctx, tx, f, true, false); e != nil {
			return e
		}
		if e = presenceReviewIdentityStillCurrent(ctx, tx, f); e != nil {
			return e
		}
		result = next
		return nil
	})
	if e != nil {
		return presence.Settings{}, e
	}
	return result, nil
}
func presenceReviewIdentityStillCurrent(ctx context.Context, tx pgx.Tx, f presenceOwnerIdentity) error {
	var current bool
	e := tx.QueryRow(ctx, `SELECT clock_timestamp()<$1 AND clock_timestamp()<$2`, f.expiry, f.proof.CheckedAt.Add(presence.ProofFreshness)).Scan(&current)
	if e != nil {
		return e
	}
	if !current {
		return presence.ErrDenied
	}
	return nil
}

// Current epoch and exact server-selected IDs. No caller-selected lease ID or
// device metadata. Existing connection management must retain this privately.
func (s *Service) registerPresenceReviewLease(parent context.Context, account int64, sessionHash []byte, interaction bool) (presence.Lease, error) {
	return s.registerPresenceReviewLeaseBound(parent, account, sessionHash, "", nil, interaction)
}

// Actual dormant client connection handle and lease commit together; private
// tagged fixtures may omit handle/scope, never ordinary request caller.
func (s *Service) registerPresenceReviewLeaseBound(parent context.Context, account int64, sessionHash []byte, scope string, handleHash []byte, interaction bool) (presence.Lease, error) {
	if len(handleHash) != 0 && len(handleHash) != 32 || len(handleHash) != 0 && !platform.ValidID(scope) {
		return presence.Lease{}, presence.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	var out presence.Lease
	e := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		f, e := lockPresenceReviewIdentity(ctx, tx, account, sessionHash)
		if e != nil {
			return e
		}
		if scope != "" && f.proof.Binding.Scope != scope {
			return presence.ErrDenied
		}
		if _, e = lockPresenceReviewChoice(ctx, tx, account); e != nil {
			return e
		}
		now := f.proof.CheckedAt
		// Drop invalid session leases even if a separate revoke notification has not arrived.
		if _, e = tx.Exec(ctx, `DELETE FROM phara_presence_review_leases l WHERE l.account_id=$1 AND (l.incarnation<>$2::uuid OR l.expires_at<=$3 OR NOT EXISTS(SELECT 1 FROM phara_web_sessions w WHERE w.account_id=l.account_id AND w.platform_session_id=l.session_id AND w.platform_session_epoch=l.session_epoch AND w.expires_at>$3))`, account, f.proof.Binding.Incarnation, now); e != nil {
			return e
		}
		var count int
		if e = tx.QueryRow(ctx, `SELECT count(*) FROM phara_presence_review_leases WHERE account_id=$1 AND incarnation=$2::uuid`, account, f.proof.Binding.Incarnation).Scan(&count); e != nil {
			return e
		}
		if count >= presence.MaxLiveLeases {
			return presence.ErrCapacity
		}
		till := now.Add(presence.HeartbeatTTL)
		if f.proof.ValidUntil.Before(till) {
			till = f.proof.ValidUntil
		}
		out = presence.Lease{ID: platform.RandomID(), ConnectionID: platform.RandomID(), SessionID: f.proof.SessionID, Epoch: f.proof.Epoch, Until: till, LastConfirmed: now}
		if _, e = tx.Exec(ctx, `INSERT INTO phara_presence_review_leases(id,connection_id,account_id,incarnation,session_id,session_epoch,confirmed_at,expires_at) VALUES($1::uuid,$2::uuid,$3,$4::uuid,$5::uuid,$6,$7,$8)`, out.ID, out.ConnectionID, account, f.proof.Binding.Incarnation, out.SessionID, out.Epoch, now, till); e != nil {
			return e
		}
		if len(handleHash) > 0 {
			if _, e = tx.Exec(ctx, `INSERT INTO phara_presence_review_connection_handles(handle_hash,lease_id) VALUES($1,$2::uuid)`, handleHash, out.ID); e != nil {
				return e
			}
		}
		if e = setPresenceReviewActivity(ctx, tx, f, interaction, true); e != nil {
			return e
		}
		return presenceReviewIdentityStillCurrent(ctx, tx, f)
	})
	if e != nil {
		return presence.Lease{}, e
	}
	return out, nil
}
func (s *Service) heartbeatPresenceReviewLease(parent context.Context, account int64, sessionHash []byte, held presence.Lease, sequence int64, interaction bool) (presence.Lease, error) {
	return s.heartbeatPresenceReviewLeaseBound(parent, account, sessionHash, "", held, sequence, interaction)
}
func (s *Service) heartbeatPresenceReviewLeaseBound(parent context.Context, account int64, sessionHash []byte, scope string, held presence.Lease, sequence int64, interaction bool) (presence.Lease, error) {
	if !platform.ValidID(held.ID) || !platform.ValidID(held.ConnectionID) || sequence < 1 || sequence > 9007199254740991 {
		return presence.Lease{}, presence.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	var out presence.Lease
	e := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		f, e := lockPresenceReviewIdentity(ctx, tx, account, sessionHash)
		if e != nil {
			return e
		}
		if (scope != "" && f.proof.Binding.Scope != scope) || held.SessionID != f.proof.SessionID || held.Epoch != f.proof.Epoch {
			return presence.ErrDenied
		}
		if _, e = lockPresenceReviewChoice(ctx, tx, account); e != nil {
			return e
		}
		now := f.proof.CheckedAt
		till := now.Add(presence.HeartbeatTTL)
		if f.proof.ValidUntil.Before(till) {
			till = f.proof.ValidUntil
		}
		tag, e := tx.Exec(ctx, `UPDATE phara_presence_review_leases SET sequence=$7,confirmed_at=$8,expires_at=$9 WHERE id=$1::uuid AND connection_id=$2::uuid AND account_id=$3 AND incarnation=$4::uuid AND session_id=$5::uuid AND session_epoch=$6 AND expires_at>$8 AND confirmed_at<=$8 AND sequence<$7`, held.ID, held.ConnectionID, account, f.proof.Binding.Incarnation, held.SessionID, held.Epoch, sequence, now, till)
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 1 {
			return presence.ErrDenied
		}
		if e = setPresenceReviewActivity(ctx, tx, f, interaction, true); e != nil {
			return e
		}
		if e = presenceReviewIdentityStillCurrent(ctx, tx, f); e != nil {
			return e
		}
		out = held
		out.Sequence = sequence
		out.LastConfirmed = now
		out.Until = till
		return nil
	})
	if e != nil {
		return presence.Lease{}, e
	}
	return out, nil
}

// A scoped owner-only policy read; the caller must already have applicable
// actual quiet/ACL/legacy preferences. Unknown/missing settings cannot allow.
func presenceReviewEffective(kind presence.OptionalKind, settings presence.Settings, observed bool, in presence.EffectiveInput) presence.Decision {
	in.Mode = settings.Mode
	in.ModeKnown = observed && settings.Version > 0 && settings.AvailabilityRevision > 0 && settings.AvailabilityRevision <= settings.Version
	return presence.EffectiveOptional(kind, in)
}

// Keep the classification internal. Never leak session/policy distinctions to a sender.
func presenceReviewDenied(e error) bool {
	return errors.Is(e, pgx.ErrNoRows) || errors.Is(e, presence.ErrDenied)
}

// Self label selection is durable, independent of availability. Lock the
// selected template, never assign another account or allow a disabled label.
// A no-change selection retains version and is an explicit interaction.
func (s *Service) selectPresenceReviewLabel(parent context.Context, account int64, sessionHash []byte, expected int64, id string) (presence.Settings, error) {
	return s.selectPresenceReviewLabelVersioned(parent, account, sessionHash, expected, 0, id)
}

// Review UI requires an exact observed catalogue version. The legacy private
// fixture-only helper above intentionally has no UI/route caller.
func (s *Service) selectPresenceReviewLabelVersioned(parent context.Context, account int64, sessionHash []byte, expected, catalogue int64, id string) (presence.Settings, error) {
	return s.selectPresenceReviewLabelBound(parent, account, sessionHash, "", expected, catalogue, id)
}
func (s *Service) selectPresenceReviewLabelBound(parent context.Context, account int64, sessionHash []byte, scope string, expected, catalogue int64, id string) (presence.Settings, error) {
	if id != "" && !platform.ValidID(id) {
		return presence.Settings{}, presence.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	var result presence.Settings
	e := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		f, e := lockPresenceReviewIdentity(ctx, tx, account, sessionHash)
		if e != nil {
			return e
		}
		if scope != "" && f.proof.Binding.Scope != scope {
			return presence.ErrDenied
		}
		old, e := lockPresenceReviewChoice(ctx, tx, account)
		if e != nil {
			return e
		}
		if old.Version != expected {
			return presence.ErrConflict
		}
		if catalogue > 0 {
			var actual int64
			if e = tx.QueryRow(ctx, `SELECT version FROM phara_presence_review_catalog WHERE singleton FOR SHARE`).Scan(&actual); e != nil {
				return e
			}
			if actual != catalogue {
				return presence.ErrConflict
			}
		}
		if id != "" {
			var enabled bool
			if e = tx.QueryRow(ctx, `SELECT enabled FROM phara_presence_review_templates WHERE id=$1::uuid FOR SHARE`, id).Scan(&enabled); e != nil {
				return e
			}
			if !enabled {
				return presence.ErrInvalid
			}
			if catalogue > 0 {
				var name, emoji string
				if e = tx.QueryRow(ctx, `SELECT name,emoji FROM phara_presence_review_templates WHERE id=$1::uuid FOR SHARE`, id).Scan(&name, &emoji); e != nil {
					return e
				}
				if !presence.ValidTemplateText(name, emoji) {
					return presence.ErrInvalid
				}
				if custom, ok := customEmojiID(emoji); ok {
					var archived bool
					if e = tx.QueryRow(ctx, `SELECT archived FROM phara_custom_emojis WHERE public_id=$1 FOR SHARE`, custom).Scan(&archived); e != nil {
						return e
					}
					if archived {
						return presence.ErrInvalid
					}
				}
				if e = validateEmojiValue(ctx, tx, emoji, false); e != nil {
					return e
				}
			}
		}
		next := old
		if old.LabelID != id {
			if old.Version == math.MaxInt64 {
				return presence.ErrConflict
			}
			next.LabelID = id
			next.Version++
			tag, e := tx.Exec(ctx, `UPDATE phara_presence_review_choices SET label_id=NULLIF($2,'')::uuid,version=$3 WHERE account_id=$1 AND version=$4`, account, id, next.Version, old.Version)
			if e != nil {
				return e
			}
			if tag.RowsAffected() != 1 {
				return presence.ErrConflict
			}
		}
		if e = setPresenceReviewActivity(ctx, tx, f, true, false); e != nil {
			return e
		}
		if e = presenceReviewIdentityStillCurrent(ctx, tx, f); e != nil {
			return e
		}
		result = next
		return nil
	})
	if e != nil {
		return presence.Settings{}, e
	}
	return result, nil
}

// A projection may derive online ONLY from a valid current session join, never
// simply from surviving lease rows. Unknown restore leaves epoch unset and
// prevents login to this review feature. No target account or last-seen option.
func (s *Service) ownPresenceReviewStatus(parent context.Context, account int64, sessionHash []byte) (presence.BaseStatus, error) {
	return s.ownPresenceReviewStatusBound(parent, account, sessionHash, "")
}
func (s *Service) ownPresenceReviewStatusBound(parent context.Context, account int64, sessionHash []byte, scope string) (presence.BaseStatus, error) {
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	var status presence.BaseStatus
	e := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		f, e := lockPresenceReviewIdentity(ctx, tx, account, sessionHash)
		if e != nil {
			return e
		}
		if scope != "" && f.proof.Binding.Scope != scope {
			return presence.ErrDenied
		}
		settings, e := lockPresenceReviewChoice(ctx, tx, account)
		if e != nil {
			return e
		}
		var live, active bool
		e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM phara_presence_review_leases l JOIN phara_web_sessions w ON w.account_id=l.account_id AND w.platform_session_id=l.session_id AND w.platform_session_epoch=l.session_epoch WHERE l.account_id=$1 AND l.incarnation=$2::uuid AND l.expires_at>$3 AND w.expires_at>$3),EXISTS(SELECT 1 FROM phara_presence_review_activity a WHERE a.account_id=$1 AND a.incarnation=$2::uuid AND a.last_activity<=$3 AND a.last_activity>$3::timestamptz-interval '5 minutes')`, account, f.proof.Binding.Incarnation, f.proof.CheckedAt).Scan(&live, &active)
		if e != nil {
			return e
		}
		status = presenceReviewStatus(settings.Mode, live, active)
		return presenceReviewIdentityStillCurrent(ctx, tx, f)
	})
	if e != nil {
		return "", e
	}
	return status, nil
}
func presenceReviewStatus(mode presence.Mode, live, active bool) presence.BaseStatus {
	if !live {
		return presence.Offline
	}
	switch mode {
	case presence.ManualAway:
		return presence.Away
	case presence.DoNotDisturb:
		return presence.DND
	case presence.Available:
		if active {
			return presence.Online
		}
		return presence.Away
	default:
		return presence.Offline
	}
}

// Persist one actual confirmed timestamp at most once per minute, or on an
// authenticated graceful close using its existing confirmed timestamp. The
// checkpoint is never server shutdown/expiry time. Old incarnation is hidden.
func checkpointPresenceReview(ctx context.Context, tx pgx.Tx, f presenceOwnerIdentity, confirmed time.Time, close bool) error {
	if confirmed.IsZero() || confirmed.After(f.proof.CheckedAt) {
		return presence.ErrInvalid
	}
	_, e := tx.Exec(ctx, `INSERT INTO phara_presence_review_checkpoint(account_id,incarnation,confirmed_at) VALUES($1,$2::uuid,$3)
    ON CONFLICT(account_id) DO UPDATE SET incarnation=EXCLUDED.incarnation,confirmed_at=EXCLUDED.confirmed_at
    WHERE phara_presence_review_checkpoint.incarnation<>EXCLUDED.incarnation OR (EXCLUDED.confirmed_at>phara_presence_review_checkpoint.confirmed_at AND ($4 OR EXCLUDED.confirmed_at>=phara_presence_review_checkpoint.confirmed_at+interval '1 minute'))`, f.proof.Binding.AccountID, f.proof.Binding.Incarnation, confirmed, close)
	return e
}

// Close a server-held lease only while its exact owner session is still current.
// A revoked connection may simply expire; current-session joins already exclude
// it. Disconnect never records new activity or claims a new confirmed timestamp.
func (s *Service) disconnectPresenceReviewLease(parent context.Context, account int64, sessionHash []byte, held presence.Lease) error {
	return s.disconnectPresenceReviewLeaseBound(parent, account, sessionHash, "", held)
}
func (s *Service) disconnectPresenceReviewLeaseBound(parent context.Context, account int64, sessionHash []byte, scope string, held presence.Lease) error {
	if !platform.ValidID(held.ID) || !platform.ValidID(held.ConnectionID) {
		return presence.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		f, e := lockPresenceReviewIdentity(ctx, tx, account, sessionHash)
		if e != nil {
			return e
		}
		if (scope != "" && f.proof.Binding.Scope != scope) || f.proof.SessionID != held.SessionID || f.proof.Epoch != held.Epoch {
			return presence.ErrDenied
		}
		if _, e = lockPresenceReviewChoice(ctx, tx, account); e != nil {
			return e
		}
		var confirmed time.Time
		e = tx.QueryRow(ctx, `DELETE FROM phara_presence_review_leases WHERE id=$1::uuid AND connection_id=$2::uuid AND account_id=$3 AND incarnation=$4::uuid AND session_id=$5::uuid AND session_epoch=$6 AND expires_at>$7 RETURNING confirmed_at`, held.ID, held.ConnectionID, account, f.proof.Binding.Incarnation, held.SessionID, held.Epoch, f.proof.CheckedAt).Scan(&confirmed)
		if e != nil {
			return e
		}
		if e = checkpointPresenceReview(ctx, tx, f, confirmed, true); e != nil {
			return e
		}
		return presenceReviewIdentityStillCurrent(ctx, tx, f)
	})
}
