package auth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const cliRedirectPath = "/callback"

var (
	errCLIAuth   = errors.New("invalid CLI credential")
	pkceVerifier = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)
)

func (s *Service) registerCLI(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/auth/cli/authorize", s.sameOrigin(s.authorizeCLI))
	mux.HandleFunc("POST /api/v1/auth/token", s.exchangeCLICode)
	mux.HandleFunc("POST /api/v1/auth/revoke", s.revokeCurrentCLI)
	mux.HandleFunc("GET /api/auth/cli/connections", s.cliConnections)
	mux.HandleFunc("DELETE /api/auth/cli/connections/{connection}", s.sameOrigin(s.revokePersonalCLI))
	mux.HandleFunc("GET /api/auth/service-accounts", s.listServiceAccounts)
	mux.HandleFunc("POST /api/auth/service-accounts", s.sameOrigin(s.createServiceAccount))
	mux.HandleFunc("POST /api/auth/service-accounts/{account}/credentials", s.sameOrigin(s.issueServiceCredential))
	mux.HandleFunc("DELETE /api/auth/service-accounts/{account}/credentials/{connection}", s.sameOrigin(s.revokeServiceCredential))
	mux.HandleFunc("GET /api/spaces/{space}/service-access", s.libraryRoute(s.listServiceAccess))
	mux.HandleFunc("PUT /api/spaces/{space}/service-access/{account}", s.sameOrigin(s.libraryRoute(s.setServiceAccess)))
	mux.HandleFunc("DELETE /api/spaces/{space}/service-access/{account}", s.sameOrigin(s.libraryRoute(s.setServiceAccess)))
	s.registerCLIDocuments(mux)
	s.registerCLITasks(mux)
}

func validCLIRedirect(raw string) (*url.URL, bool) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "http" || parsed.Hostname() != "127.0.0.1" ||
		parsed.User != nil || parsed.Path != cliRedirectPath || parsed.RawPath != "" ||
		parsed.Fragment != "" || parsed.RawQuery != "" || parsed.ForceQuery {
		return nil, false
	}
	port, err := strconv.ParseUint(parsed.Port(), 10, 16)
	if err != nil || port == 0 || parsed.String() != raw {
		return nil, false
	}
	return parsed, true
}

func validCLISecret(value string) bool {
	bytes, err := base64.RawURLEncoding.Strict().DecodeString(value)
	return err == nil && len(bytes) == 32
}

func (s *Service) authorizeCLI(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var input struct{ RedirectURI, Challenge, State string }
	if !readRequest(w, r, &input) {
		return
	}
	redirect, ok := validCLIRedirect(input.RedirectURI)
	if !ok || !validCLISecret(input.Challenge) || !validCLISecret(input.State) {
		invalidLibraryInput(w, "cli-authorization")
		return
	}
	code, digest := newToken()
	err := pgx.BeginFunc(r.Context(), s.db, func(tx pgx.Tx) error {
		// Serialize authorization with password/TOTP recovery and owner changes.
		if err := lockPersonalCLIAccount(r.Context(), tx, account.ID); err != nil {
			return err
		}
		fresh, err := s.querySession(r, tx)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && fresh.ID != account.ID) {
			return errCLIAuth
		}
		if err != nil {
			return err
		}
		now := s.now()
		if _, err := tx.Exec(r.Context(), "DELETE FROM phara_cli_codes WHERE expires_at<=$1", now); err != nil {
			return err
		}
		_, err = tx.Exec(r.Context(), `INSERT INTO phara_cli_codes (code_hash,account_id,challenge,redirect_uri,expires_at,mfa_verified)
			VALUES ($1,$2,$3,$4,$5,$6)`, digest, account.ID, input.Challenge, input.RedirectURI, now.Add(2*time.Minute), fresh.MFA)
		return err
	})
	if errors.Is(err, errCLIAuth) || errors.Is(err, pgx.ErrNoRows) {
		respond(w, http.StatusUnauthorized, map[string]string{"error": "cli-authorization"})
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}
	redirect.RawQuery = url.Values{"code": {code}, "state": {input.State}}.Encode()
	respond(w, http.StatusOK, map[string]string{"redirect": redirect.String()})
}

func lockPersonalCLIAccount(ctx context.Context, tx pgx.Tx, account int64) error {
	var id int64
	return tx.QueryRow(ctx, `SELECT a.id FROM phara_accounts a WHERE a.id=$1 AND a.activated_at IS NOT NULL AND NOT EXISTS (SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id) FOR UPDATE`, account).Scan(&id)
}

func (s *Service) exchangeCLICode(w http.ResponseWriter, r *http.Request) {
	var input struct{ RedirectURI, Code, Verifier string }
	if !readRequest(w, r, &input) {
		return
	}
	if _, ok := validCLIRedirect(input.RedirectURI); !ok || !validCLISecret(input.Code) || !pkceVerifier.MatchString(input.Verifier) {
		invalidLibraryInput(w, "cli-authorization")
		return
	}
	challenge := base64.RawURLEncoding.EncodeToString(hashToken(input.Verifier))
	token, digest := newToken()
	var expires time.Time
	var id int64
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var accountID int64
		if err := tx.QueryRow(ctx, `SELECT account_id FROM phara_cli_codes WHERE code_hash=$1 AND challenge=$2 AND redirect_uri=$3 AND expires_at>$4`, hashToken(input.Code), challenge, input.RedirectURI, s.now()).Scan(&accountID); err != nil {
			return err
		}
		if err := lockPersonalCLIAccount(ctx, tx, accountID); err != nil {
			return err
		}
		now := s.now()
		expires = now.Add(30 * 24 * time.Hour)
		err := tx.QueryRow(ctx, `WITH approved AS (
		DELETE FROM phara_cli_codes WHERE code_hash=$1 AND challenge=$2 AND redirect_uri=$3 AND expires_at>$4 AND account_id=$7
		RETURNING account_id,mfa_verified
	)
	INSERT INTO phara_cli_connections (account_id,token_hash,expires_at,mfa_verified)
	SELECT account_id,$5,$6,mfa_verified FROM approved RETURNING id,account_id`, hashToken(input.Code), challenge,
			input.RedirectURI, now, digest, expires, accountID).Scan(&id, &accountID)
		if err != nil {
			return err
		}
		return recordAudit(ctx, tx, now, auditEvent{actor: accountID, object: accountID, related: id, kind: "account", action: "cli.issue", origin: "cli"})
	})
	if errors.Is(err, pgx.ErrNoRows) {
		respond(w, http.StatusUnauthorized, map[string]string{"error": "cli-authorization"})
	} else if err != nil {
		internalError(w, err)
	} else {
		respond(w, http.StatusOK, cliCredential{ID: id, Token: token, ExpiresAt: &expires})
	}
}

type cliCredential struct {
	ID        int64      `json:"id"`
	Token     string     `json:"token"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
}

type cliConnection struct {
	ID        int64      `json:"id"`
	CreatedAt time.Time  `json:"createdAt"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
}

func cliBearer(r *http.Request) ([]byte, bool) {
	headers := r.Header.Values("Authorization")
	if len(headers) != 1 {
		return nil, false
	}
	scheme, raw, ok := strings.Cut(headers[0], " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || !validCLISecret(raw) {
		return nil, false
	}
	digest := sha256.Sum256([]byte(raw))
	return digest[:], true
}

func (s *Service) withCLI(r *http.Request, operation func(pgx.Tx, int64) error) error {
	digest, ok := cliBearer(r)
	if !ok {
		return errCLIAuth
	}
	ctx := r.Context()
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var accountID int64
		err := tx.QueryRow(ctx, `SELECT c.account_id FROM phara_cli_connections c JOIN phara_accounts a ON a.id=c.account_id
			LEFT JOIN phara_service_accounts service ON service.account_id=a.id
			WHERE c.token_hash=$1 AND (c.expires_at IS NULL OR c.expires_at>$2)
			AND (a.activated_at IS NOT NULL OR service.account_id IS NOT NULL) FOR SHARE OF c`,
			digest, s.now()).Scan(&accountID)
		if errors.Is(err, pgx.ErrNoRows) {
			return errCLIAuth
		}
		if err != nil {
			return err
		}
		return operation(tx, accountID)
	})
}

func (s *Service) cliConnections(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	rows, err := s.db.Query(r.Context(), `SELECT id,created_at,expires_at FROM phara_cli_connections
		WHERE account_id=$1 AND expires_at>$2 ORDER BY id DESC`, account.ID, s.now())
	if err != nil {
		internalError(w, err)
		return
	}
	result, err := pgx.CollectRows(rows, pgx.RowToStructByPos[cliConnection])
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, result)
}

func (s *Service) revokePersonalCLI(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if ok {
		s.revokeCLIConnection(w, r, account.ID)
	}
}

func (s *Service) revokeCLIConnection(w http.ResponseWriter, r *http.Request, accountID int64) {
	id, err := positiveID(r.PathValue("connection"))
	if err != nil {
		libraryError(w, err)
		return
	}
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		rows, err := tx.Exec(ctx, "DELETE FROM phara_cli_connections WHERE id=$1 AND account_id=$2", id, accountID)
		if err != nil || rows.RowsAffected() == 0 {
			return err
		}
		return recordAudit(ctx, tx, s.now(), auditEvent{actor: accountID, object: accountID, related: id, kind: "account", action: "cli.revoke", origin: "web"})
	})
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, map[string]bool{"revoked": true})
}

func (s *Service) revokeCurrentCLI(w http.ResponseWriter, r *http.Request) {
	digest, ok := cliBearer(r)
	if !ok {
		cliError(w, errCLIAuth)
		return
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var id, accountID int64
		err := tx.QueryRow(ctx, `DELETE FROM phara_cli_connections WHERE token_hash=$1 AND expires_at IS NOT NULL
			RETURNING id,account_id`, digest).Scan(&id, &accountID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		return recordAudit(ctx, tx, s.now(), auditEvent{actor: accountID, object: accountID, related: id, kind: "account", action: "cli.revoke", origin: "cli"})
	})
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, map[string]bool{"revoked": true})
}
