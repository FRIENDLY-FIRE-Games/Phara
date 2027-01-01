package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

const recoveryLifetime = 30 * time.Minute

func (s *Service) issuePasswordReset(ctx context.Context, email string) (string, error) {
	return s.issueRecovery(ctx, email, "password", 0)
}

// IssueTOTPRecovery is called by the server console command for an active administrator.
func (s *Service) IssueTOTPRecovery(ctx context.Context, email string) (string, string, error) {
	email, err := address(email)
	if err != nil {
		return "", "", err
	}
	link, err := s.issueRecovery(ctx, email, "totp", 0)
	if err == nil && link == "" {
		err = errors.New("no active first administrator with that confirmed email")
	}
	return email, link, err
}

func (s *Service) emailOwnerTOTP(transport SMTP) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		account, ok := s.requireAccount(w, r)
		if !ok {
			return
		}
		if !account.Admin {
			forbiddenAdmin(w)
			return
		}
		var input struct {
			Email             string
			IdentityConfirmed bool
		}
		if !readRequest(w, r, &input) {
			return
		}
		email, err := address(input.Email)
		if err != nil || !input.IdentityConfirmed {
			respond(w, http.StatusBadRequest, map[string]string{"error": "owner-identity"})
			return
		}
		if transport.Validate() != nil {
			respond(w, http.StatusServiceUnavailable, map[string]string{"error": "mail"})
			return
		}
		link, err := s.issueRecovery(r.Context(), email, "totp", account.ID)
		if err != nil {
			internalError(w, err)
			return
		}
		if link == "" {
			respond(w, http.StatusNotFound, map[string]string{"error": "space-owner"})
			return
		}
		if err := transport.SendTOTPRecovery(r.Context(), email, link); err != nil {
			log.Printf("owner TOTP email failed: %T", err)
			respond(w, http.StatusBadGateway, map[string]string{"error": "mail"})
			return
		}
		respond(w, http.StatusOK, map[string]bool{"sent": true})
	}
}

func (s *Service) issueRecovery(ctx context.Context, email, kind string, initiator int64) (string, error) {
	token, digest := newToken()
	var issued bool
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var id int64
		var admin bool
		err := tx.QueryRow(ctx, `SELECT id, is_first_admin FROM phara_accounts
			WHERE email = $1 AND activated_at IS NOT NULL FOR UPDATE`, email).Scan(&id, &admin)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		var pending []byte
		if kind == "totp" {
			if (initiator == 0 && !admin) || (initiator != 0 && admin) {
				return nil
			}
			if !admin {
				owner, err := isSpaceOwner(ctx, tx, id)
				if err != nil || !owner {
					return err
				}
			}
			secret := make([]byte, 20)
			_, _ = rand.Read(secret)
			pending = s.secrets.Seal(nil, nil, secret, []byte(email))
		}
		now := s.now()
		result, err := tx.Exec(ctx, `INSERT INTO phara_account_recovery
			(account_id, kind, token_hash, issued_at, expires_at, pending_totp_secret)
			VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (account_id, kind) DO UPDATE SET token_hash = EXCLUDED.token_hash,
				issued_at = EXCLUDED.issued_at, expires_at = EXCLUDED.expires_at,
				pending_totp_secret = EXCLUDED.pending_totp_secret, failed_attempts = 0
			WHERE EXCLUDED.kind <> 'password' OR phara_account_recovery.issued_at <= $7`,
			id, kind, digest, now, now.Add(recoveryLifetime), pending, now.Add(-2*time.Minute))
		if err != nil || result.RowsAffected() == 0 {
			return err
		}
		issued = true
		if kind == "password" {
			return reservePublicMail(ctx, tx, now)
		}
		if initiator == 0 {
			return recordRecoveryEvent(ctx, tx, id, "totp_requested_console", now, 0)
		}
		return recordRecoveryEvent(ctx, tx, id, "totp_requested_admin", now, initiator)
	})
	if err != nil || !issued {
		return "", err
	}
	return s.origin + "/#" + kind + "-recovery=" + token, nil
}

type recoveryAccount struct {
	ID          int64
	Email       string
	Password    []byte
	PendingTOTP []byte
	Failures    int
}

func (s *Service) lockRecovery(ctx context.Context, tx pgx.Tx, token, kind string) (recoveryAccount, error) {
	var account recoveryAccount
	digest := hashToken(token)
	err := tx.QueryRow(ctx, `SELECT a.id, a.email, a.password_hash FROM phara_accounts a
		WHERE a.activated_at IS NOT NULL
			AND a.id = (SELECT account_id FROM phara_account_recovery WHERE token_hash = $1 AND kind = $2 AND expires_at > $3)
		FOR UPDATE`, digest, kind, s.now()).Scan(&account.ID, &account.Email, &account.Password)
	if err != nil {
		return account, err
	}
	// Recheck after acquiring the account lock, in case another request consumed or replaced the link.
	err = tx.QueryRow(ctx, `SELECT pending_totp_secret, failed_attempts FROM phara_account_recovery
		WHERE account_id = $1 AND kind = $2 AND token_hash = $3 AND expires_at > $4
		AND (kind <> 'totp' OR EXISTS (SELECT 1 FROM phara_accounts WHERE id = $1 AND is_first_admin)
			OR EXISTS (SELECT 1 FROM phara_spaces WHERE owner_id = $1))`,
		account.ID, kind, digest, s.now()).Scan(&account.PendingTOTP, &account.Failures)
	return account, err
}

func (s *Service) completePasswordReset(w http.ResponseWriter, r *http.Request) {
	var input struct{ Token, Password, Confirmation string }
	if !readRequest(w, r, &input) {
		return
	}
	if !validToken(input.Token) {
		invalidRecovery(w)
		return
	}
	if input.Password != input.Confirmation {
		respond(w, http.StatusBadRequest, map[string]string{"error": "confirmation"})
		return
	}
	if !s.takePasswordSlot(w) {
		return
	}
	defer func() { <-s.passwordSlots }()
	ctx := r.Context()
	minimum := defaultPasswordMinimum
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		account, err := s.lockRecovery(ctx, tx, input.Token, "password")
		if err != nil {
			return err
		}
		policy, err := readPasswordPolicy(ctx, tx, true)
		if err != nil {
			return err
		}
		minimum = policy.MinimumLength
		password, err := newPasswordWithMinimum(input.Password, minimum)
		if err != nil {
			return errRecoveryPassword
		}
		if _, err := tx.Exec(ctx, `UPDATE phara_accounts SET password_hash = $2,
			failed_attempts = 0, attempts_reset_at = NULL WHERE id = $1`, account.ID, password); err != nil {
			return err
		}
		return finishRecovery(ctx, tx, account.ID, "password_changed", s.now())
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		invalidRecovery(w)
	case errors.Is(err, errRecoveryPassword):
		writePasswordPolicyError(w, minimum)
	case err != nil:
		internalError(w, err)
	default:
		respond(w, http.StatusOK, map[string]bool{"changed": true})
	}
}

var errRecoveryPassword = errors.New("invalid new password")

func (s *Service) totpRecovery(finish bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var input struct{ Token, Password, Code string }
		if !readRequest(w, r, &input) {
			return
		}
		if !validToken(input.Token) {
			invalidRecovery(w)
			return
		}
		if !s.takePasswordSlot(w) {
			return
		}
		defer func() { <-s.passwordSlots }()
		ctx := r.Context()
		outcome := "recovery"
		var email, encodedSecret string
		err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
			account, err := s.lockRecovery(ctx, tx, input.Token, "totp")
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			if err != nil {
				return err
			}
			if account.Failures >= 5 {
				return nil
			}
			if !matchesPassword(account.Password, input.Password) {
				outcome = "credentials"
				return failRecovery(ctx, tx, account.ID)
			}
			secret, err := s.secrets.Open(nil, nil, account.PendingTOTP, []byte(account.Email))
			if err != nil {
				return err
			}
			if !finish {
				email, encodedSecret = account.Email, base32Secret.EncodeToString(secret)
				outcome = ""
				return nil
			}
			now := s.now()
			step, ok := matchTOTP(secret, input.Code, now, -1)
			if !ok {
				outcome = "totp"
				return failRecovery(ctx, tx, account.ID)
			}
			if _, err := tx.Exec(ctx, `UPDATE phara_accounts SET totp_secret = $2, last_totp_step = $3,
				failed_attempts = 0, attempts_reset_at = NULL WHERE id = $1`, account.ID, account.PendingTOTP, step); err != nil {
				return err
			}
			outcome = ""
			return finishRecovery(ctx, tx, account.ID, "totp_changed", now)
		})
		if err != nil {
			internalError(w, err)
			return
		}
		if outcome != "" {
			respond(w, http.StatusBadRequest, map[string]string{"error": outcome})
			return
		}
		if finish {
			respond(w, http.StatusOK, map[string]bool{"changed": true})
			return
		}
		respond(w, http.StatusOK, map[string]string{"email": email, "secret": encodedSecret})
	}
}

func failRecovery(ctx context.Context, tx pgx.Tx, account int64) error {
	_, err := tx.Exec(ctx, `UPDATE phara_account_recovery SET failed_attempts = failed_attempts + 1
		WHERE account_id = $1 AND kind = 'totp'`, account)
	return err
}

func invalidRecovery(w http.ResponseWriter) {
	respond(w, http.StatusBadRequest, map[string]string{"error": "recovery"})
}

func finishRecovery(ctx context.Context, tx pgx.Tx, account int64, action string, now time.Time) error {
	if _, err := tx.Exec(ctx, `DELETE FROM phara_account_recovery WHERE account_id = $1`, account); err != nil {
		return err
	}
	if err := revokeAccountAccess(ctx, tx, account); err != nil {
		return err
	}
	return recordRecoveryEvent(ctx, tx, account, action, now, 0)
}

func revokeAccountAccess(ctx context.Context, tx pgx.Tx, account int64) error {
	if _, err := tx.Exec(ctx, `DELETE FROM phara_web_sessions WHERE account_id = $1`, account); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM phara_login_challenges WHERE account_id = $1`, account); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM phara_cli_codes WHERE account_id=$1`, account); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM phara_cli_connections WHERE account_id=$1 AND expires_at IS NOT NULL`, account)
	return err
}

func recordRecoveryEvent(ctx context.Context, tx pgx.Tx, account int64, action string, now time.Time, initiator int64) error {
	event := auditEvent{actor: initiator, action: action, origin: "web", kind: "account", object: account}
	if action == "totp_requested_console" {
		event.origin = "console"
	} else if initiator == 0 {
		event.actor = account
	}
	return recordAudit(ctx, tx, now, event)
}
