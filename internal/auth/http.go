package auth

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

const activationEligibility = ` WHERE activation_hash = $1 AND activation_expires_at > $2 AND activated_at IS NULL
	AND (registration_domain IS NULL OR EXISTS (
		SELECT 1 FROM phara_registration_domains WHERE domain = registration_domain
	))`

func (s *Service) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/client-info", s.clientInfo)
	for route, handler := range map[string]http.HandlerFunc{
		"/api/auth/activation": s.activationDetails,
		"/api/auth/activate":   s.activate,
		"/api/auth/login":      s.login,
		"/api/auth/totp":       s.finishLogin,
		"/api/auth/logout":     s.logout,
	} {
		mux.HandleFunc("POST "+route, s.sameOrigin(handler))
	}
	mux.HandleFunc("GET /api/auth/session", s.session)
	mux.HandleFunc("GET "+ownCurrentSessionRoute, s.ownCurrentSessionMetadata)
	s.registerProfiles(mux)
	s.registerOrdinaryPresence(mux)
	s.registerOrdinaryWorkspaceAlerts(mux)
	s.registerOrdinaryWorkspaceQuietControl(mux)
	s.registerOrdinaryVirginEpochOperator(mux)
	if s.profileDetailsEnabled {
		s.registerProfileDetails(mux)
	}
	s.registerPlatformRegistry(mux)
	s.registerEmojiPicker(mux)
	mux.HandleFunc("GET /api/auth/admin/session-settings", s.getSessionSettings)
	mux.HandleFunc("GET /api/auth/password-policy", s.getPublicPasswordPolicy)
	mux.HandleFunc("GET /api/auth/admin/password-policy", s.getAdminPasswordPolicy)
	mux.HandleFunc("PUT /api/auth/admin/password-policy", s.sameOrigin(s.setPasswordPolicy))
	mux.HandleFunc("GET /api/auth/admin/overview", s.adminOverview)
	mux.HandleFunc("GET /api/auth/admin/audit", s.adminAudit)
	mux.HandleFunc("GET /api/auth/admin/users", s.adminUsers)
	mux.HandleFunc("GET /api/auth/admin/diagnostics", s.adminDiagnostics)
	mux.HandleFunc("PUT /api/auth/admin/session-settings", s.sameOrigin(s.setSessionSettings))
	mux.HandleFunc("GET /api/auth/teams", s.listTeams)
	mux.HandleFunc("POST /api/auth/teams", s.sameOrigin(s.createTeam))
	mux.HandleFunc("GET /api/auth/teams/{team}/members", s.teamRoster)
	mux.HandleFunc("PUT /api/auth/teams/{team}/members", s.sameOrigin(s.teamRoster))
	mux.HandleFunc("DELETE /api/auth/teams/{team}/members/{member}", s.sameOrigin(s.teamRoster))
	s.registerSpaces(mux)
	s.registerNavigation(mux)
	s.registerLibrary(mux)
	s.registerCalendar(mux)
	if s.visualBoardReadEnabled {
		s.registerVisualBoardRead(mux)
	}
	if s.visualBoardCommentsEnabled {
		s.registerVisualBoardComments(mux)
	}
	if s.visualBoardLiveHandler != nil {
		mux.Handle("POST /api/spaces/{space}/board/live", s.visualBoardLiveHandler)
	}
	if !s.tasksDisabled {
		s.registerTasks(mux)
	}
	s.registerCLI(mux)
	mux.HandleFunc("GET /api/audit", s.listAudit(false))
	mux.HandleFunc("GET /api/spaces/{space}/audit", s.listAudit(true))
}

func (s *Service) sameOrigin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if origins := r.Header.Values("Origin"); len(origins) != 1 || origins[0] != s.origin {
			respond(w, http.StatusForbidden, map[string]string{"error": "origin"})
			return
		}
		next(w, r)
	}
}

func respond(w http.ResponseWriter, code int, result any) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(result)
}

func readRequest(w http.ResponseWriter, r *http.Request, target any) bool {
	return readJSON(w, r, target, 16<<10)
}

func readJSON(w http.ResponseWriter, r *http.Request, target any, maxBytes int64) bool {
	contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if contentType != "application/json" {
		respond(w, http.StatusUnsupportedMediaType, map[string]string{"error": "json"})
		return false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBytes))
	decoder.DisallowUnknownFields()
	if decoder.Decode(target) != nil || decoder.Decode(new(any)) != io.EOF {
		respond(w, http.StatusBadRequest, map[string]string{"error": "request"})
		return false
	}
	return true
}

func internalError(w http.ResponseWriter, err error) {
	log.Printf("authentication operation failed: %T", err)
	respond(w, http.StatusInternalServerError, map[string]string{"error": "server"})
}

func invalidActivation(w http.ResponseWriter) {
	respond(w, http.StatusBadRequest, map[string]string{"error": "activation"})
}

func invalidCredentials(w http.ResponseWriter) {
	respond(w, http.StatusUnauthorized, map[string]string{"error": "credentials"})
}

func limited(w http.ResponseWriter) {
	respond(w, http.StatusTooManyRequests, map[string]string{"error": "rate"})
}

func (s *Service) acquirePasswordSlot() bool {
	select {
	case s.passwordSlots <- struct{}{}:
		return true
	default:
		return false
	}
}
func (s *Service) takePasswordSlot(w http.ResponseWriter) bool {
	if s.acquirePasswordSlot() {
		return true
	}
	limited(w)
	return false
}

func (s *Service) activationDetails(w http.ResponseWriter, r *http.Request) {
	var input struct{ Token string }
	if !readRequest(w, r, &input) {
		return
	}
	if !validToken(input.Token) {
		invalidActivation(w)
		return
	}
	var email string
	var requiresTOTP bool
	var encrypted []byte
	err := s.db.QueryRow(r.Context(), `SELECT email, is_first_admin, totp_secret FROM phara_accounts`+activationEligibility,
		hashToken(input.Token), s.now()).Scan(&email, &requiresTOTP, &encrypted)
	if errors.Is(err, pgx.ErrNoRows) {
		invalidActivation(w)
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}
	result := struct {
		Email        string `json:"email"`
		TOTPRequired bool   `json:"totpRequired"`
		Secret       string `json:"secret,omitempty"`
	}{Email: email, TOTPRequired: requiresTOTP}
	if requiresTOTP {
		secret, err := s.secrets.Open(nil, nil, encrypted, []byte(email))
		if err != nil {
			internalError(w, err)
			return
		}
		result.Secret = base32Secret.EncodeToString(secret)
	}
	respond(w, http.StatusOK, result)
}

func (s *Service) activate(w http.ResponseWriter, r *http.Request) {
	var input struct{ Token, Password, Code string }
	if !readRequest(w, r, &input) {
		return
	}
	if !validToken(input.Token) {
		invalidActivation(w)
		return
	}
	if !s.takePasswordSlot(w) {
		return
	}
	defer func() { <-s.passwordSlots }()
	ctx, now := r.Context(), s.now()
	outcome := "activation"
	minimum := defaultPasswordMinimum
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var id int64
		var email string
		var requiresTOTP bool
		var encrypted []byte
		err := tx.QueryRow(ctx, `SELECT id, email, is_first_admin, totp_secret FROM phara_accounts`+activationEligibility+` FOR UPDATE`,
			hashToken(input.Token), now).Scan(&id, &email, &requiresTOTP, &encrypted)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		step := int64(-1)
		if requiresTOTP {
			secret, err := s.secrets.Open(nil, nil, encrypted, []byte(email))
			if err != nil {
				return err
			}
			var ok bool
			step, ok = matchTOTP(secret, input.Code, now, -1)
			if !ok {
				outcome = "totp"
				return nil
			}
		}
		policy, err := readPasswordPolicy(ctx, tx, true)
		if err != nil {
			return err
		}
		minimum = policy.MinimumLength
		password, err := newPasswordWithMinimum(input.Password, minimum)
		if err != nil {
			outcome = "password"
			return nil
		}
		_, err = tx.Exec(ctx, `UPDATE phara_accounts SET password_hash = $2, activated_at = $3,
			last_totp_step = $4, activation_hash = NULL, activation_expires_at = NULL WHERE id = $1`, id, password, now, step)
		outcome = ""
		if err != nil {
			return err
		}
		return recordAudit(ctx, tx, now, auditEvent{actor: id, object: id, kind: "account", action: "account.activate", origin: "web"})
	})
	if err != nil {
		internalError(w, err)
		return
	}
	if outcome == "password" {
		writePasswordPolicyError(w, minimum)
		return
	}
	if outcome != "" {
		respond(w, http.StatusBadRequest, map[string]string{"error": outcome})
		return
	}
	respond(w, http.StatusOK, map[string]bool{"activated": true})
}

func (s *Service) login(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Email, Password string
		RememberMe      bool
	}
	if !readRequest(w, r, &input) {
		return
	}
	email, err := address(input.Email)
	if err != nil || len(input.Password) > maxPasswordBytes {
		invalidCredentials(w)
		return
	}
	if !s.takePasswordSlot(w) {
		return
	}
	defer func() { <-s.passwordSlots }()
	ctx, now := r.Context(), s.now()
	var authenticated, locked, requiresTOTP, needsEnrollment bool
	lifetime := sessionLifetime
	token, digest := newToken()
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var id int64
		var password []byte
		var admin, enrolled bool
		err := tx.QueryRow(ctx, `SELECT id, password_hash, is_first_admin, totp_secret IS NOT NULL,
			COALESCE(failed_attempts >= 5 AND attempts_reset_at > $2, false)
			FROM phara_accounts WHERE email = $1 AND activated_at IS NOT NULL
			AND NOT EXISTS (SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=phara_accounts.id) FOR UPDATE`, email, now).
			Scan(&id, &password, &admin, &enrolled, &locked)
		if errors.Is(err, pgx.ErrNoRows) || locked {
			_ = matchesPassword(s.dummyPassword, input.Password)
			return recordAudit(ctx, tx, now, auditEvent{actor: id, action: "login", origin: "web", denied: true})
		}
		if err != nil {
			return err
		}
		if !matchesPassword(password, input.Password) {
			return deniedLogin(ctx, tx, id, now)
		}
		requiresTOTP = admin
		if !admin {
			requiresTOTP, err = isSpaceOwner(ctx, tx, id)
			if err != nil {
				return err
			}
		}
		if !requiresTOTP {
			if _, err := tx.Exec(ctx, `UPDATE phara_accounts SET failed_attempts = 0, attempts_reset_at = NULL WHERE id = $1`, id); err != nil {
				return err
			}
			lifetime, err = loginLifetime(ctx, tx, input.RememberMe)
			if err != nil {
				return err
			}
			authenticated = true
			return createSession(ctx, tx, id, digest, now, false, lifetime)
		}
		if !enrolled {
			authenticated, needsEnrollment = true, true
			return nil
		}
		if _, err := tx.Exec(ctx, `DELETE FROM phara_login_challenges WHERE expires_at <= $1`, now); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO phara_login_challenges (token_hash, account_id, expires_at, remember_me)
			VALUES ($1, $2, $3, $4)`, digest, id, now.Add(challengeLifetime), input.RememberMe)
		authenticated = true
		return err
	})
	if err != nil {
		internalError(w, err)
		return
	}
	if !authenticated {
		invalidCredentials(w)
		return
	}
	if needsEnrollment {
		respond(w, http.StatusOK, map[string]bool{"totpRequired": true, "totpEnrollmentRequired": true})
		return
	}
	if requiresTOTP {
		s.setCookie(w, "phara_totp", token, challengeLifetime)
	} else {
		s.setCookie(w, "phara_totp", "", -time.Second)
		s.setCookie(w, "phara_session", token, lifetime)
	}
	respond(w, http.StatusOK, map[string]bool{"totpRequired": requiresTOTP})
}

func (s *Service) finishLogin(w http.ResponseWriter, r *http.Request) {
	var input struct{ Code string }
	if !readRequest(w, r, &input) {
		return
	}
	challenge := s.cookieToken(r, "phara_totp")
	if challenge == "" {
		invalidCredentials(w)
		return
	}
	ctx, now := r.Context(), s.now()
	var authenticated bool
	lifetime := sessionLifetime
	token, digest := newToken()
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var id, lastStep int64
		var email string
		var encrypted []byte
		var locked, remember bool
		err := tx.QueryRow(ctx, `SELECT a.id, a.email, a.totp_secret, a.last_totp_step, c.remember_me,
			COALESCE(a.failed_attempts >= 5 AND a.attempts_reset_at > $2, false)
			FROM phara_login_challenges c JOIN phara_accounts a ON a.id = c.account_id
		WHERE c.token_hash = $1 AND c.expires_at > $2 AND a.totp_secret IS NOT NULL
		AND a.activated_at IS NOT NULL AND NOT EXISTS (SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id) FOR UPDATE OF a`, hashToken(challenge), now).
			Scan(&id, &email, &encrypted, &lastStep, &remember, &locked)
		if errors.Is(err, pgx.ErrNoRows) || locked {
			return recordAudit(ctx, tx, now, auditEvent{actor: id, action: "login", origin: "web", denied: true})
		}
		if err != nil {
			return err
		}
		secret, err := s.secrets.Open(nil, nil, encrypted, []byte(email))
		if err != nil {
			return err
		}
		step, ok := matchTOTP(secret, input.Code, now, lastStep)
		if !ok {
			return deniedLogin(ctx, tx, id, now)
		}
		deleted, err := tx.Exec(ctx, `DELETE FROM phara_login_challenges WHERE token_hash = $1`, hashToken(challenge))
		if err != nil || deleted.RowsAffected() != 1 {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE phara_accounts SET last_totp_step = $2,
			failed_attempts = 0, attempts_reset_at = NULL WHERE id = $1`, id, step); err != nil {
			return err
		}
		lifetime, err = loginLifetime(ctx, tx, remember)
		if err != nil {
			return err
		}
		authenticated = true
		return createSession(ctx, tx, id, digest, now, true, lifetime)
	})
	if err != nil {
		internalError(w, err)
		return
	}
	if !authenticated {
		invalidCredentials(w)
		return
	}
	s.setCookie(w, "phara_totp", "", -time.Second)
	s.setCookie(w, "phara_session", token, lifetime)
	respond(w, http.StatusOK, map[string]bool{"authenticated": true})
}

func createSession(ctx context.Context, tx pgx.Tx, account int64, digest []byte, now time.Time, mfa bool, lifetime time.Duration) error {
	if _, err := tx.Exec(ctx, `DELETE FROM phara_web_sessions WHERE expires_at <= $1`, now); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO phara_web_sessions (token_hash, account_id, expires_at, mfa_verified)
		VALUES ($1, $2, $3, $4)`, digest, account, now.Add(lifetime), mfa); err != nil {
		return err
	}
	return recordAudit(ctx, tx, now, auditEvent{actor: account, action: "login", origin: "web"})
}

func deniedLogin(ctx context.Context, tx pgx.Tx, account int64, now time.Time) error {
	if err := recordFailedAttempt(ctx, tx, account, now); err != nil {
		return err
	}
	return recordAudit(ctx, tx, now, auditEvent{actor: account, action: "login", origin: "web", denied: true})
}

type browserSession struct {
	ID    int64  `json:"-"`
	Email string `json:"email"`
	Admin bool   `json:"admin"`
	MFA   bool   `json:"-"`
}

func (s *Service) findSession(r *http.Request) (browserSession, error) {
	return s.querySession(r, s.db)
}

func (s *Service) querySession(r *http.Request, db interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}) (browserSession, error) {
	token := s.cookieToken(r, "phara_session")
	var account browserSession
	if token == "" {
		return account, pgx.ErrNoRows
	}
	err := db.QueryRow(r.Context(), `SELECT a.id, a.email, a.is_first_admin AND w.mfa_verified, w.mfa_verified FROM phara_web_sessions w
		JOIN phara_accounts a ON a.id = w.account_id WHERE w.token_hash = $1 AND w.expires_at > $2
		AND a.activated_at IS NOT NULL AND NOT EXISTS (SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id)`,
		hashToken(token), s.now()).Scan(&account.ID, &account.Email, &account.Admin, &account.MFA)
	// An older native tab must not use a newer account's cookie after a
	// different tab logs in. Omitted by legacy web/native clients.
	if err == nil {
		if bound := r.Header.Values("X-Phara-Account"); len(bound) > 1 || (len(bound) == 1 && bound[0] != strconv.FormatInt(account.ID, 10)) {
			return browserSession{}, pgx.ErrNoRows
		}
	}
	return account, err
}

func (s *Service) session(w http.ResponseWriter, r *http.Request) {
	if account, ok := s.requireAccount(w, r); ok {
		profile, err := ownProfile(r.Context(), s.db, account.ID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			internalError(w, err)
			return
		}
		var identity *accountProfile
		if err == nil {
			identity = &profile
		}
		// The authenticated server identity scopes device-local settings even
		// when profile-details is unavailable. It is not a capability grant.
		var serverScope, profileDetailsScope string
		if err := s.db.QueryRow(r.Context(), `SELECT server_scope::text FROM phara_platform_config WHERE singleton`).Scan(&serverScope); err != nil {
			internalError(w, err)
			return
		}
		if s.profileDetailsEnabled {
			profileDetailsScope = serverScope
		}
		leaf := ordinaryBoardLeafFeatures(s.visualBoardLiveHandler != nil)
		alertCap := s.currentOrdinaryWorkspaceAlertCapability(r, account.ID)
		respond(w, http.StatusOK, struct {
			browserSession
			TasksEnabled                 bool            `json:"tasksEnabled"`
			AccountID                    int64           `json:"accountId"`
			Profile                      *accountProfile `json:"profile,omitempty"`
				ServerScope                 string          `json:"serverScope"`
		ProfileDetailsScope          string          `json:"profileDetailsScope,omitempty"`
			VisualBoardReadEnabled       bool            `json:"visualBoardReadEnabled,omitempty"`
			VisualBoardCommentsEnabled   bool            `json:"visualBoardCommentsEnabled,omitempty"`
			VisualBoardLiveEnabled       bool            `json:"visualBoardLiveEnabled,omitempty"`
			VisualBoardRootCreateEnabled bool            `json:"visualBoardRootCreateEnabled,omitempty"`
			VisualBoardRootLabelEnabled  bool            `json:"visualBoardRootLabelEnabled,omitempty"`
			VisualBoardRootDeleteEnabled bool            `json:"visualBoardRootDeleteEnabled,omitempty"`
			VisualBoardConnectorCreateEnabled bool        `json:"visualBoardConnectorCreateEnabled,omitempty"`
			VisualBoardConnectorMutationEnabled bool `json:"visualBoardConnectorMutationEnabled,omitempty"`
			VisualBoardConnectorReanchorEnabled bool `json:"visualBoardConnectorReanchorEnabled,omitempty"`
			VisualBoardChildCreateEnabled bool `json:"visualBoardChildCreateEnabled,omitempty"`
			VisualBoardLeafReparentEnabled bool `json:"visualBoardLeafReparentEnabled,omitempty"`
			VisualBoardLeafGroupEnabled bool `json:"visualBoardLeafGroupEnabled,omitempty"`
			VisualBoardLeafUngroupEnabled bool `json:"visualBoardLeafUngroupEnabled,omitempty"`
			VisualBoardLeafInverseEnabled bool `json:"visualBoardLeafInverseEnabled,omitempty"`
			VisualBoardHistoryEnabled bool `json:"visualBoardHistoryEnabled,omitempty"`
			PresenceReview *presenceReviewCapability `json:"presenceReview,omitempty"`
			WorkspaceAlertReview *ordinaryWorkspaceAlertCapability `json:"workspaceAlertReview,omitempty"`
			WorkspaceQuietControl *ordinaryWorkspaceQuietCapability `json:"workspaceQuietControl,omitempty"`
			VirginEpochOperator *virginEpochCapability `json:"virginEpochOperator,omitempty"`
		}{account, !s.tasksDisabled, account.ID, identity, serverScope, profileDetailsScope, s.visualBoardReadEnabled, s.visualBoardCommentsEnabled, s.visualBoardLiveHandler != nil, s.visualBoardLiveHandler != nil, s.visualBoardLiveHandler != nil, s.visualBoardLiveHandler != nil, s.visualBoardLiveHandler != nil, s.visualBoardLiveHandler != nil, s.visualBoardLiveHandler != nil, leaf.ChildCreate, leaf.Reparent, leaf.Group, leaf.Ungroup, leaf.Inverse, s.visualBoardReadEnabled, s.currentOrdinaryPresenceCapability(r, account.ID), alertCap, s.currentWorkspaceQuietCapability(alertCap), s.currentVirginEpochCapability(r,account)})
	}
}

func (s *Service) requireAccount(w http.ResponseWriter, r *http.Request) (browserSession, bool) {
	account, err := s.findSession(r)
	if errors.Is(err, pgx.ErrNoRows) {
		invalidCredentials(w)
		return account, false
	}
	if err != nil {
		internalError(w, err)
		return account, false
	}
	return account, true
}

func (s *Service) logout(w http.ResponseWriter, r *http.Request) {
	if len(r.Header.Values("X-Phara-Account")) != 0 {
		if _, ok := s.requireAccount(w, r); !ok {
			return
		}
	}
	ctx := r.Context()
	if token := s.cookieToken(r, "phara_session"); token != "" {
		if _, err := s.db.Exec(ctx, `DELETE FROM phara_web_sessions WHERE token_hash = $1`, hashToken(token)); err != nil {
			internalError(w, err)
			return
		}
	}
	if token := s.cookieToken(r, "phara_totp"); token != "" {
		if _, err := s.db.Exec(ctx, `DELETE FROM phara_login_challenges WHERE token_hash = $1`, hashToken(token)); err != nil {
			internalError(w, err)
			return
		}
	}
	s.setCookie(w, "phara_session", "", -time.Second)
	s.setCookie(w, "phara_totp", "", -time.Second)
	respond(w, http.StatusOK, map[string]bool{"signedOut": true})
}

func (s *Service) cookieName(name string) string {
	if s.secure {
		return "__Host-" + name
	}
	return name
}

func (s *Service) cookieToken(r *http.Request, name string) string {
	cookies := r.CookiesNamed(s.cookieName(name))
	if len(cookies) != 1 || !validToken(cookies[0].Value) {
		return ""
	}
	return cookies[0].Value
}

func (s *Service) setCookie(w http.ResponseWriter, name, token string, lifetime time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name: s.cookieName(name), Value: token, Path: "/", HttpOnly: true,
		Secure: s.secure, SameSite: http.SameSiteStrictMode, MaxAge: int(lifetime.Seconds()),
	})
}
