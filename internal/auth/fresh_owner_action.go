package auth

// Internal owner-side critical-action transaction boundary. This file is
// deliberately not registered by Service.Register and has no ordinary runtime
// caller. The unregistered typed owner candidate is reached only from the
// isolated fixtures. No reusable verifier token, OTP step or URL is exported.
import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
)

const freshOwnerActionTTL = 2 * time.Minute
const freshOwnerWorkTimeout = 2 * time.Second

var errFreshOwnerAdmin = errors.New("fresh action requires current global admin")
var errFreshOwnerBinding = errors.New("fresh action context invalid")

type freshOwnerPurpose uint8

const freshOwnerMandatoryQuiet freshOwnerPurpose = 1
const freshOwnerVoiceCanary freshOwnerPurpose = 2
const freshOwnerPresenceCatalogue freshOwnerPurpose = 3
const freshOwnerProspectiveQuietEpoch freshOwnerPurpose = 4
const freshOwnerVirginQuietEpoch freshOwnerPurpose = 5

func (p freshOwnerPurpose) auditAction() (string, bool) {
	switch p {
	case freshOwnerMandatoryQuiet:
		return "settings.notification-quiet-hours-mandatory", true
	case freshOwnerVoiceCanary:
		return "messenger.voice-canary-approve", true
	case freshOwnerPresenceCatalogue:
		return "settings.presence-catalogue", true
	case freshOwnerProspectiveQuietEpoch:
		return "settings.notification-quiet-prospective-epoch", true
	case freshOwnerVirginQuietEpoch:
		return "settings.notification-quiet-virgin-closure", true
	default:
		return "", false
	}
}

type freshOwnerAuthority struct {
	id, epoch, revision int64
	scope               string
	incarnation         string // only presence catalogue and prospective epoch purposes
	sessionDigest       [32]byte
	expires             time.Time
}
type freshOwnerIdentity struct {
	authority         freshOwnerAuthority
	email             string
	stored, encrypted []byte
	last              int64
	locked            bool
}

// Lock order is owner server scope -> active human account/current exact
// session -> typed action policy/envelope in the binder. Prepare can derive
// authority without reading credential columns; only apply requests read them.
func (s *Service) lockFreshOwnerIdentity(ctx context.Context, tx pgx.Tx, account int64, sessionHash []byte, credentials bool) (freshOwnerIdentity, error) {
	return s.lockFreshOwnerIdentityForPurpose(ctx, tx, account, sessionHash, credentials, freshOwnerMandatoryQuiet)
}
func (s *Service) lockFreshOwnerIdentityForPurpose(ctx context.Context, tx pgx.Tx, account int64, sessionHash []byte, credentials bool, purpose freshOwnerPurpose) (freshOwnerIdentity, error) {
	var f freshOwnerIdentity
	var admin bool
	var e error
	if account <= 0 || len(sessionHash) != len(f.authority.sessionDigest) {
		return f, errFreshOwnerBinding
	}
	copy(f.authority.sessionDigest[:], sessionHash)
	if e = tx.QueryRow(ctx, `SELECT server_scope::text FROM phara_platform_config WHERE singleton FOR SHARE`).Scan(&f.authority.scope); e != nil {
		return freshOwnerIdentity{}, e
	}
	if !platform.ValidID(f.authority.scope) {
		return freshOwnerIdentity{}, errFreshOwnerBinding
	}
	if purpose == freshOwnerPresenceCatalogue || purpose == freshOwnerProspectiveQuietEpoch || purpose == freshOwnerVirginQuietEpoch {
		if e = tx.QueryRow(ctx, "SELECT incarnation::text FROM phara_presence_review_epoch WHERE singleton AND phase='open' FOR SHARE").Scan(&f.authority.incarnation); e != nil {
			return freshOwnerIdentity{}, e
		}
		if !platform.ValidID(f.authority.incarnation) {
			return freshOwnerIdentity{}, errFreshOwnerBinding
		}
	}
	const tail = ` FROM phara_accounts a JOIN phara_web_sessions w ON w.account_id=a.id WHERE a.id=$1 AND w.token_hash=$2 AND w.expires_at>$3 AND a.activated_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id) FOR UPDATE OF a FOR SHARE OF w`
	if credentials {
		e = tx.QueryRow(ctx, `SELECT a.id,a.email,a.password_hash,a.totp_secret,a.last_totp_step,a.is_first_admin AND w.mfa_verified,w.platform_session_epoch,w.expires_at,COALESCE(a.failed_attempts>=5 AND a.attempts_reset_at>$3,false)`+tail, account, sessionHash, s.now().UTC()).Scan(&f.authority.id, &f.email, &f.stored, &f.encrypted, &f.last, &admin, &f.authority.epoch, &f.authority.expires, &f.locked)
	} else {
		e = tx.QueryRow(ctx, `SELECT a.id,a.is_first_admin AND w.mfa_verified,w.platform_session_epoch,w.expires_at`+tail, account, sessionHash, s.now().UTC()).Scan(&f.authority.id, &admin, &f.authority.epoch, &f.authority.expires)
	}
	if e != nil {
		return freshOwnerIdentity{}, e
	}
	if !admin {
		return freshOwnerIdentity{}, errFreshOwnerAdmin
	}
	if f.authority.id != account || f.authority.epoch <= 0 || !f.authority.expires.After(s.now().UTC()) {
		return freshOwnerIdentity{}, pgx.ErrNoRows
	}
	// Existing M065 account aggregate revision advances on role changes even
	// when outbox capture is off. Bind it to prepared actions so revoke/regrant
	// ABA cannot resurrect a previously authorized admin context. Profile
	// updates may conservatively invalidate a preparation as well.
	e = tx.QueryRow(ctx, `SELECT version FROM phara_platform_aggregate_versions WHERE aggregate_id='account:'||$1::bigint::text FOR SHARE`, account).Scan(&f.authority.revision)
	if e != nil && !errors.Is(e, pgx.ErrNoRows) {
		return freshOwnerIdentity{}, e
	}
	if f.authority.revision < 0 {
		return freshOwnerIdentity{}, errFreshOwnerBinding
	}
	return f, nil
}

// Only a server-selected typed binder may validate and lock the persisted
// immutable action; bind must be read-only apart from acquiring row locks. It
// receives current authority but no password/TOTP material. It returns a
// commit callback bound to the exact action and same owner transaction. The
// callback is never reachable from a browser request or accepted as input.
// A future registered action requires its own independent review/tests.
type freshOwnerBoundAction struct {
	issued, deadline time.Time
	apply            func(context.Context, pgx.Tx, time.Time) error
}
type freshOwnerQueryer interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}
type freshOwnerBinder func(context.Context, freshOwnerQueryer, freshOwnerAuthority) (*freshOwnerBoundAction, error)

type freshOwnerResult uint8

const (
	freshOwnerObsolete freshOwnerResult = iota
	freshOwnerDenied
	freshOwnerRateLimited
	freshOwnerCommitted
)

// This owns admission and the transaction: no caller-provided verified boolean,
// credential image, account lock, or reusable proof. Existing real password
// work admission and durable login/TOTP replay counters are shared. A success
// result is returned ONLY after actual outer COMMIT (not from the callback).
func (s *Service) runFreshOwnerAction(parent context.Context, account int64, sessionHash []byte, purpose freshOwnerPurpose, password, code string, bind freshOwnerBinder) (freshOwnerResult, error) {
	audit, ok := purpose.auditAction()
	if !ok || bind == nil || account <= 0 || len(sessionHash) != 32 || len(password) == 0 || len(password) > maxPasswordBytes || len(code) != 6 {
		return freshOwnerObsolete, errFreshOwnerBinding
	}
	if !s.acquirePasswordSlot() {
		return freshOwnerRateLimited, nil
	}
	defer func() { <-s.passwordSlots }()
	ctx, cancel := context.WithTimeout(parent, freshOwnerWorkTimeout)
	defer cancel()
	result := freshOwnerObsolete
	e := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		identity, e := s.lockFreshOwnerIdentityForPurpose(ctx, tx, account, sessionHash, true, purpose)
		if e != nil {
			return e
		}
		defer clear(identity.stored)
		defer clear(identity.encrypted)
		bound, e := bind(ctx, tx, identity.authority)
		if e != nil {
			return e
		}
		if bound == nil {
			return nil
		}
		if bound.apply == nil || bound.issued.IsZero() || bound.deadline.IsZero() || !bound.deadline.After(bound.issued) || bound.deadline.Sub(bound.issued) > freshOwnerActionTTL {
			return errFreshOwnerBinding
		}
		now := s.now().UTC()
		validTime := func(t time.Time) bool {
			return !t.Before(bound.issued) && t.Before(bound.deadline) && identity.authority.expires.After(t)
		}
		if !validTime(now) {
			return nil
		}
		deny := func(count bool) error {
			if count {
				if e := recordFailedAttempt(ctx, tx, identity.authority.id, now); e != nil {
					return e
				}
			}
			if e := recordAudit(ctx, tx, now, auditEvent{actor: identity.authority.id, action: audit, origin: "web", denied: true}); e != nil {
				return e
			}
			result = freshOwnerDenied
			return nil
		}
		if identity.locked {
			_ = matchesPassword(s.dummyPassword, password)
			return deny(false)
		}
		if !matchesPassword(identity.stored, password) {
			return deny(true)
		}
		now = s.now().UTC()
		if !validTime(now) {
			return nil
		}
		secret, e := s.secrets.Open(nil, nil, identity.encrypted, []byte(identity.email))
		if e != nil {
			return e
		}
		defer clear(secret)
		step, valid := matchTOTP(secret, code, now, identity.last)
		if !valid {
			return deny(true)
		}
		if _, e = tx.Exec(ctx, `UPDATE phara_accounts SET last_totp_step=$2,failed_attempts=0,attempts_reset_at=NULL WHERE id=$1`, identity.authority.id, step); e != nil {
			return e
		}
		if e = bound.apply(ctx, tx, now); e != nil {
			return e
		}
		if e = recordAudit(ctx, tx, now, auditEvent{actor: identity.authority.id, action: audit, origin: "web"}); e != nil {
			return e
		}
		result = freshOwnerCommitted
		return nil
	})
	if e != nil {
		return freshOwnerObsolete, e
	}
	return result, nil
}
