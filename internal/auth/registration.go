package auth

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

var errPublicMailLimit = errors.New("public account mail limit reached")

type publicMailRequest struct {
	Email string
	Reset bool
}

func (s *Service) RegisterAccountMail(ctx context.Context, mux *http.ServeMux, transport SMTP) {
	var requests chan publicMailRequest
	if transport.Validate() == nil {
		requests = make(chan publicMailRequest, 32)
		go s.sendPublicMail(ctx, transport, requests)
	}
	configured := requests != nil
	mux.HandleFunc("GET /api/auth/registration", func(w http.ResponseWriter, r *http.Request) {
		var enabled bool
		if configured {
			err := s.db.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM phara_registration_domains)`).Scan(&enabled)
			if err != nil {
				internalError(w, err)
				return
			}
		}
		respond(w, http.StatusOK, map[string]bool{"enabled": enabled})
	})
	mux.HandleFunc("POST /api/auth/register", s.sameOrigin(queueAccountMail(requests, false)))
	mux.HandleFunc("POST /api/auth/password-reset", s.sameOrigin(queueAccountMail(requests, true)))
	mux.HandleFunc("POST /api/auth/password-reset/complete", s.sameOrigin(s.completePasswordReset))
	mux.HandleFunc("POST /api/auth/totp-recovery/prepare", s.sameOrigin(s.totpRecovery(false)))
	mux.HandleFunc("POST /api/auth/totp-recovery/complete", s.sameOrigin(s.totpRecovery(true)))
	mux.HandleFunc("POST /api/auth/admin/owner-totp", s.sameOrigin(s.emailOwnerTOTP(transport)))
	mux.HandleFunc("GET /api/auth/admin/registration-domains", s.readRegistrationDomains)
	mux.HandleFunc("PUT /api/auth/admin/registration-domains", s.sameOrigin(s.setRegistrationDomains))
	mux.HandleFunc("POST /api/auth/admin/invite", s.sameOrigin(func(w http.ResponseWriter, r *http.Request) {
		account, ok := s.requireAdminAccount(w, r)
		if !ok {
			return
		}
		var input struct{ Email string }
		if !readRequest(w, r, &input) {
			return
		}
		email, err := address(input.Email)
		if err != nil {
			respond(w, http.StatusBadRequest, map[string]string{"error": "email"})
			return
		}
		if !configured {
			respond(w, http.StatusServiceUnavailable, map[string]string{"error": "mail"})
			return
		}
		link, err := s.issueEmployee(r.Context(), email, nil, account.ID)
		if err != nil {
			internalError(w, err)
			return
		}
		if link == "" {
			respond(w, http.StatusConflict, map[string]string{"error": "existing"})
			return
		}
		if err := transport.SendActivation(r.Context(), email, link, false); err != nil {
			log.Printf("invitation mail failed: %T", err)
			respond(w, http.StatusBadGateway, map[string]string{"error": "mail"})
			return
		}
		respond(w, http.StatusOK, map[string]bool{"sent": true})
	}))
}

func queueAccountMail(requests chan<- publicMailRequest, reset bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var input struct{ Email string }
		if !readRequest(w, r, &input) {
			return
		}
		email, err := address(input.Email)
		if err != nil || (!reset && registrationDomain(email) == "") {
			respond(w, http.StatusBadRequest, map[string]string{"error": "email"})
			return
		}
		if requests == nil {
			respond(w, http.StatusServiceUnavailable, map[string]string{"error": "mail"})
			return
		}
		select {
		case requests <- publicMailRequest{Email: email, Reset: reset}:
			respond(w, http.StatusAccepted, map[string]bool{"accepted": true})
		default:
			limited(w)
		}
	}
}

func registrationDomain(email string) string {
	return normalizedDomain(email[strings.LastIndexByte(email, '@')+1:])
}

func normalizedDomain(value string) string {
	domain := strings.ToLower(strings.TrimSpace(value))
	if len(domain) > 253 {
		return ""
	}
	for label := range strings.SplitSeq(domain, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return ""
		}
		for i := range len(label) {
			char := label[i]
			if !(char >= 'a' && char <= 'z' || char >= '0' && char <= '9' || char == '-') {
				return ""
			}
		}
	}
	return domain
}

func normalizeDomains(inputs []string) ([]string, bool) {
	if len(inputs) > 100 {
		return nil, false
	}
	domains := make([]string, 0, len(inputs))
	for _, input := range inputs {
		domain := normalizedDomain(input)
		if domain == "" {
			return nil, false
		}
		domains = append(domains, domain)
	}
	slices.Sort(domains)
	return slices.Compact(domains), true
}

func (s *Service) sendPublicMail(ctx context.Context, transport SMTP, requests <-chan publicMailRequest) {
	for {
		select {
		case <-ctx.Done():
			return
		case request := <-requests:
			attempt, cancel := context.WithTimeout(ctx, 20*time.Second)
			err := s.deliverPublicMail(attempt, transport, request)
			cancel()
			if err != nil && !errors.Is(err, errPublicMailLimit) {
				log.Printf("account mail delivery failed: %T", err)
			}
		}
	}
}

func (s *Service) deliverPublicMail(ctx context.Context, transport SMTP, request publicMailRequest) error {
	if request.Reset {
		link, err := s.issuePasswordReset(ctx, request.Email)
		if err != nil || link == "" {
			return err
		}
		return transport.sendPasswordReset(ctx, request.Email, link)
	}
	domain := registrationDomain(request.Email)
	link, err := s.issueEmployee(ctx, request.Email, &domain, 0)
	if err != nil || link == "" {
		return err
	}
	return transport.SendActivation(ctx, request.Email, link, false)
}

func (s *Service) issueEmployee(ctx context.Context, email string, domain *string, initiator int64) (string, error) {
	token, digest := newToken()
	now := s.now()
	issued := false
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var id int64
		err := tx.QueryRow(ctx, `INSERT INTO phara_accounts
			(email, registration_domain, activation_hash, activation_expires_at, activation_issued_at)
			SELECT $1::text, $2::text, $3::bytea, $4::timestamptz, $5::timestamptz WHERE $2::text IS NULL OR EXISTS (
				SELECT 1 FROM phara_registration_domains WHERE domain = $2
			)
			ON CONFLICT (email) DO UPDATE SET registration_domain = EXCLUDED.registration_domain,
				activation_hash = EXCLUDED.activation_hash, activation_expires_at = EXCLUDED.activation_expires_at,
				activation_issued_at = EXCLUDED.activation_issued_at
			WHERE NOT phara_accounts.is_first_admin AND phara_accounts.activated_at IS NULL AND (
				$2::text IS NULL OR phara_accounts.registration_domain IS NOT NULL AND
				phara_accounts.activation_issued_at <= $6
			) RETURNING id`, email, domain, digest, now.Add(activationLifetime), now, now.Add(-2*time.Minute)).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if domain != nil {
			if err := reservePublicMail(ctx, tx, now); err != nil {
				return err
			}
		}
		issued = true
		if initiator != 0 {
			return recordAudit(ctx, tx, now, auditEvent{actor: initiator, object: id, kind: "account", action: "account.invite", origin: "web"})
		}
		return nil
	})
	if err != nil || !issued {
		return "", err
	}
	return s.origin + "/#activate=" + token, nil
}

func reservePublicMail(ctx context.Context, tx pgx.Tx, now time.Time) error {
	window := now.Truncate(time.Minute)
	reserved, err := tx.Exec(ctx, `INSERT INTO phara_public_mail_rate (singleton, window_start, issued)
		VALUES (true, $1, 1) ON CONFLICT (singleton) DO UPDATE SET window_start = $1,
		issued = CASE WHEN phara_public_mail_rate.window_start = $1
			THEN phara_public_mail_rate.issued + 1 ELSE 1 END
		WHERE phara_public_mail_rate.window_start <> $1 OR phara_public_mail_rate.issued < 20`, window)
	if err != nil {
		return err
	}
	if reserved.RowsAffected() == 0 {
		return errPublicMailLimit
	}
	return nil
}

func (s *Service) requireAdmin(w http.ResponseWriter, r *http.Request) bool {
	_, ok := s.requireAdminAccount(w, r)
	return ok
}

func (s *Service) requireAdminAccount(w http.ResponseWriter, r *http.Request) (browserSession, bool) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return account, false
	}
	if !account.Admin {
		forbiddenAdmin(w)
		return account, false
	}
	return account, true
}

func forbiddenAdmin(w http.ResponseWriter) {
	respond(w, http.StatusForbidden, map[string]string{"error": "admin"})
}

func (s *Service) readRegistrationDomains(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	rows, err := s.db.Query(r.Context(), `SELECT domain FROM phara_registration_domains ORDER BY domain`)
	if err != nil {
		internalError(w, err)
		return
	}
	domains, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		internalError(w, err)
		return
	}
	if domains == nil {
		domains = []string{}
	}
	respond(w, http.StatusOK, map[string][]string{"domains": domains})
}

func (s *Service) setRegistrationDomains(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAdminAccount(w, r)
	if !ok {
		return
	}
	var input struct{ Domains []string }
	if !readRequest(w, r, &input) {
		return
	}
	domains, ok := normalizeDomains(input.Domains)
	if !ok || input.Domains == nil {
		respond(w, http.StatusBadRequest, map[string]string{"error": "domains"})
		return
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `LOCK TABLE phara_registration_domains IN SHARE ROW EXCLUSIVE MODE`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM phara_registration_domains`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO phara_registration_domains (domain) SELECT unnest($1::text[])`, domains); err != nil {
			return err
		}
		return recordAudit(ctx, tx, s.now(), auditEvent{actor: account.ID, action: "registration.domains", origin: "web"})
	})
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, map[string][]string{"domains": domains})
}
