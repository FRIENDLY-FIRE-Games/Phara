package auth

// TEST ONLY. Fresh authentication is a transaction-scoped operation, not a
// reusable proof/token or a boolean verifier endpoint. No production import,
// route, privilege or credential schema change. A future reviewed owner-side
// implementation must provide equivalent admission, locks and atomic effects.
import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

type draftFreshLockedIdentity struct {
	id, epoch, last            int64
	email                      string
	stored, encrypted          []byte
	expires                    time.Time
	locked, credentialMaterial bool
}

// Derives credentials only for the applying action, under the exact current
// human account/session locks. The prepare path never reads credential columns.
// This type never crosses the transaction or process boundary.
func (s *Service) draftLockFreshIdentity(ctx context.Context, tx pgx.Tx, account int64, sessionHash []byte, apply bool) (draftFreshLockedIdentity, error) {
	var f draftFreshLockedIdentity
	var admin bool
	var e error
	const tail = ` FROM phara_accounts a JOIN phara_web_sessions w ON w.account_id=a.id WHERE a.id=$1 AND w.token_hash=$2 AND w.expires_at>$3 AND a.activated_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id) FOR UPDATE OF a FOR SHARE OF w`
	if apply {
		e = tx.QueryRow(ctx, `SELECT a.id,a.email,a.password_hash,a.totp_secret,a.last_totp_step,a.is_first_admin AND w.mfa_verified,w.platform_session_epoch,w.expires_at,COALESCE(a.failed_attempts>=5 AND a.attempts_reset_at>$3,false)`+tail, account, sessionHash, s.now().UTC()).Scan(&f.id, &f.email, &f.stored, &f.encrypted, &f.last, &admin, &f.epoch, &f.expires, &f.locked)
		f.credentialMaterial = true
	} else {
		e = tx.QueryRow(ctx, `SELECT a.id,a.is_first_admin AND w.mfa_verified,w.platform_session_epoch,w.expires_at`+tail, account, sessionHash, s.now().UTC()).Scan(&f.id, &admin, &f.epoch, &f.expires)
	}
	if e != nil {
		return draftFreshLockedIdentity{}, e
	}
	if !admin {
		return draftFreshLockedIdentity{}, draftQuietAdminDenied
	}
	return f, nil
}

type draftFreshOutcome uint8

const (
	draftFreshObsolete draftFreshOutcome = iota
	draftFreshDenied
	draftFreshAppliedInTransaction
)

// Must run inside the same owner transaction that locked current identity,
// action envelope and policy; caller also holds the actual shared password
// admission slot. Only an internal typed action callback is accepted. There is
// deliberately no 'fresh=true', reusable proof or OTP step returned to caller.
// AppliedInTransaction is NOT yet authorization; outer COMMIT must succeed.
func (s *Service) draftFreshVerifyAndApply(ctx context.Context, tx pgx.Tx, identity draftFreshLockedIdentity, purpose, password, code string, issued, deadline time.Time, apply func(time.Time) error) (draftFreshOutcome, error) {
	if purpose != draftMandatoryQuietPurpose || !identity.credentialMaterial || identity.id <= 0 || apply == nil {
		return draftFreshObsolete, draftQuietInvalid
	}
	now := s.now().UTC()
	validTime := func(t time.Time) bool {
		return !t.Before(issued) && t.Before(deadline) && identity.expires.After(t) && deadline.Sub(issued) <= draftCriticalStepUpTTL
	}
	if !validTime(now) {
		return draftFreshObsolete, nil
	}
	deny := func(count bool) (draftFreshOutcome, error) {
		if count {
			if e := recordFailedAttempt(ctx, tx, identity.id, now); e != nil {
				return draftFreshObsolete, e
			}
		}
		return draftFreshDenied, recordAudit(ctx, tx, now, auditEvent{actor: identity.id, action: draftQuietStepAudit, origin: "web", denied: true})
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
		return draftFreshObsolete, nil
	}
	secret, e := s.secrets.Open(nil, nil, identity.encrypted, []byte(identity.email))
	if e != nil {
		return draftFreshObsolete, e
	}
	defer clear(secret)
	step, valid := matchTOTP(secret, code, now, identity.last)
	if !valid {
		return deny(true)
	}
	if _, e = tx.Exec(ctx, `UPDATE phara_accounts SET last_totp_step=$2,failed_attempts=0,attempts_reset_at=NULL WHERE id=$1`, identity.id, step); e != nil {
		return draftFreshObsolete, e
	}
	if e = apply(now); e != nil {
		return draftFreshObsolete, e
	}
	if e = recordAudit(ctx, tx, now, auditEvent{actor: identity.id, action: draftQuietStepAudit, origin: "web"}); e != nil {
		return draftFreshObsolete, e
	}
	return draftFreshAppliedInTransaction, nil
}
