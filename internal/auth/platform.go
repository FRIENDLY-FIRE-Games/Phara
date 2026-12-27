package auth

import (
	"context"
	"crypto/ed25519"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/platform"
)

// Register the default registry without exposing an internal ticket issuer.
// The optional platform process replaces this route at the gateway.
func (s *Service) registerPlatformRegistry(mux *http.ServeMux) {
	registry := func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.requireAccount(w, r); ok {
			respond(w, http.StatusOK, platform.Services(true, false, false))
		}
	}
	mux.HandleFunc("GET /api/platform/services", registry)
	mux.HandleFunc("GET /api/platform/v1/services", registry)
	mux.HandleFunc("POST /api/platform/v1/service-session", s.sameOrigin(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.requireAccount(w, r); !ok {
			return
		}
		var input struct {
			ServiceID string `json:"serviceId"`
		}
		if !readJSON(w, r, &input, 1024) {
			return
		}
		if input.ServiceID == "workspace" {
			respond(w, http.StatusOK, map[string]string{"serviceId": "workspace", "route": "/", "capabilityMode": "cookie"})
			return
		}
		if input.ServiceID == "messenger" {
			respond(w, http.StatusServiceUnavailable, map[string]string{"error": "service-disabled"})
			return
		}
		respond(w, http.StatusNotFound, map[string]string{"error": "service"})
	}))
}

// PlatformReader has no credential-encryption keys or business APIs. Its
// connection role may SELECT only the identity columns used below.
type PlatformReader struct {
	db     *pgxpool.Pool
	origin string
	secure bool
	now    func() time.Time
}

func NewPlatformReader(db *pgxpool.Pool, baseURL string) (*PlatformReader, error) {
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed == nil || parsed.Hostname() == "" || parsed.User != nil || parsed.Fragment != "" || parsed.RawQuery != "" || parsed.ForceQuery || (parsed.Path != "" && parsed.Path != "/") || parsed.Scheme != "https" && (parsed.Scheme != "http" || !loopbackHost(parsed.Hostname())) {
		return nil, errors.New("invalid platform public origin")
	}
	return &PlatformReader{db: db, origin: normalizeOrigin(parsed), secure: parsed.Scheme == "https", now: time.Now}, nil
}

type serviceSession struct {
	Capability platform.Capability
	Expires    time.Time
}

const platformSessionSelect = `SELECT a.id,w.platform_session_id::text,w.platform_session_epoch,w.expires_at,a.is_first_admin AND w.mfa_verified
 FROM phara_web_sessions w JOIN phara_accounts a ON a.id=w.account_id
 WHERE a.activated_at IS NOT NULL AND w.expires_at>$2 AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id)`

func (p *PlatformReader) session(ctx context.Context, byID bool, value any) (serviceSession, error) {
	var s serviceSession
	var admin bool
	query := platformSessionSelect + " AND w.token_hash=$1"
	if byID {
		query = platformSessionSelect + " AND w.platform_session_id=$1::uuid"
	}
	err := p.db.QueryRow(ctx, query, value, p.now()).Scan(&s.Capability.Subject, &s.Capability.SessionID, &s.Capability.SessionEpoch, &s.Expires, &admin)
	s.Capability.Permissions = []string{"messenger:access"}
	if admin {
		s.Capability.Permissions = append(s.Capability.Permissions, "platform:admin")
	}
	return s, err
}
func (p *PlatformReader) fromRequest(r *http.Request) (serviceSession, error) {
	// Reuse the existing SameSite secure cookie naming and token hashing.
	service := Service{secure: p.secure}
	token := service.cookieToken(r, "phara_session")
	if token == "" {
		return serviceSession{}, pgx.ErrNoRows
	}
	session, err := p.session(r.Context(), false, hashToken(token))
	if err == nil {
		if bound := r.Header.Values("X-Phara-Account"); len(bound) > 1 || (len(bound) == 1 && bound[0] != strconv.FormatInt(session.Capability.Subject, 10)) {
			return serviceSession{}, pgx.ErrNoRows
		}
	}
	return session, err
}
func (p *PlatformReader) current(ctx context.Context, c platform.Capability) (bool, error) {
	actual, err := p.session(ctx, true, c.SessionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return actual.Capability.Subject == c.Subject && actual.Capability.SessionEpoch == c.SessionEpoch && actual.Capability.Has("platform:admin") == c.Has("platform:admin") && actual.Expires.Unix() >= c.ExpiresAt, nil
}

type PlatformConfig struct {
	Scope           string
	Signer          platform.Signer
	Keys            map[string]ed25519.PublicKey
	KeyNotAfter     map[string]time.Time
	GatewayKey      []byte
	ServiceKey      []byte
	WorkspaceOrigin string
	MessengerOrigin string
}
type PlatformFacade struct {
	reader                               *PlatformReader
	config                               PlatformConfig
	verify                               platform.Verifier
	workspaceReadyURL, messengerReadyURL string
	http                                 *http.Client
}

func NewPlatformFacade(reader *PlatformReader, config PlatformConfig) (*PlatformFacade, error) {
	if reader == nil || !platform.ValidID(config.Scope) || len(config.GatewayKey) != 32 || len(config.ServiceKey) != 32 || subtle.ConstantTimeCompare(config.GatewayKey, config.ServiceKey) == 1 || !platform.ValidKeyID(config.Signer.KeyID) || len(config.Signer.Key) != ed25519.PrivateKeySize {
		return nil, platform.ErrUnauthorized
	}
	key := config.Keys[config.Signer.KeyID]
	if len(key) != ed25519.PublicKeySize || subtle.ConstantTimeCompare(key, config.Signer.Key.Public().(ed25519.PublicKey)) != 1 {
		return nil, platform.ErrUnauthorized
	}
	workspace, err := platform.InternalEndpoint(config.WorkspaceOrigin, "app", "/readyz")
	if err != nil {
		return nil, err
	}
	messenger, err := platform.InternalEndpoint(config.MessengerOrigin, "messenger", "/readyz")
	if err != nil {
		return nil, err
	}
	return &PlatformFacade{reader: reader, config: config, verify: platform.Verifier{Scope: config.Scope, Audience: "messenger", Keys: config.Keys, KeyNotAfter: config.KeyNotAfter}, workspaceReadyURL: workspace, messengerReadyURL: messenger, http: platform.InternalClient(2 * time.Second)}, nil
}
func secretMatches(raw string, key []byte) bool {
	decoded, err := base64.StdEncoding.Strict().DecodeString(raw)
	return err == nil && len(decoded) == 32 && subtle.ConstantTimeCompare(decoded, key) == 1
}
func (f *PlatformFacade) serviceAuth(r *http.Request) bool {
	values := r.Header.Values("Authorization")
	if len(values) != 1 || len(values[0]) < 7 || values[0][:7] != "Bearer " {
		return false
	}
	return secretMatches(values[0][7:], f.config.ServiceKey)
}
func (f *PlatformFacade) ready(ctx context.Context, endpoint string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return false
	}
	res, err := f.http.Do(req)
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode == http.StatusOK
}
func (f *PlatformFacade) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { respond(w, http.StatusOK, map[string]bool{"ok": true}) })
	mux.HandleFunc("GET /readyz", f.readiness)
	mux.HandleFunc("GET /api/platform/services", f.registry)
	mux.HandleFunc("GET /api/platform/v1/services", f.registry)
	mux.HandleFunc("POST /api/platform/v1/service-session", f.serviceSession)
	mux.HandleFunc("GET /internal/platform/ticket", f.ticket)
	mux.HandleFunc("POST /internal/platform/introspect", f.introspect)
	mux.HandleFunc("POST /internal/platform/people", f.people)
	mux.HandleFunc("GET /internal/platform/snapshot/{kind}/{id}", f.snapshot)
	mux.HandleFunc("GET /internal/platform/outbox/stats", f.stats)
}
func (f *PlatformFacade) readiness(w http.ResponseWriter, r *http.Request) {
	var scope string
	err := f.reader.db.QueryRow(r.Context(), `SELECT server_scope::text FROM phara_platform_config WHERE singleton`).Scan(&scope)
	if err != nil || scope != f.config.Scope {
		respond(w, http.StatusServiceUnavailable, map[string]bool{"ok": false})
		return
	}
	respond(w, http.StatusOK, map[string]bool{"ok": true})
}
func platformDenied(w http.ResponseWriter) {
	respond(w, http.StatusUnauthorized, map[string]string{"error": "platform-session"})
}
func platformUnavailable(w http.ResponseWriter) {
	respond(w, http.StatusServiceUnavailable, map[string]string{"error": "platform-unavailable"})
}
func (f *PlatformFacade) registry(w http.ResponseWriter, r *http.Request) {
	if _, err := f.reader.fromRequest(r); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			platformDenied(w)
		} else {
			platformUnavailable(w)
		}
		return
	}
	workspace := make(chan bool, 1)
	go func() { workspace <- f.ready(r.Context(), f.workspaceReadyURL) }()
	messenger := f.ready(r.Context(), f.messengerReadyURL)
	respond(w, http.StatusOK, platform.Services(<-workspace, true, messenger))
}

// Browser-facing service selection never exposes the signed capability.
// The trusted gateway issues a fresh ticket on the subsequent API request.
func (f *PlatformFacade) serviceSession(w http.ResponseWriter, r *http.Request) {
	origins := r.Header.Values("Origin")
	if len(origins) != 1 || origins[0] != f.reader.origin {
		respond(w, http.StatusForbidden, map[string]string{"error": "origin"})
		return
	}
	if _, err := f.reader.fromRequest(r); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			platformDenied(w)
		} else {
			platformUnavailable(w)
		}
		return
	}
	var input struct {
		ServiceID string `json:"serviceId"`
	}
	if !readJSON(w, r, &input, 1024) {
		return
	}
	switch input.ServiceID {
	case "workspace":
		if !f.ready(r.Context(), f.workspaceReadyURL) {
			platformUnavailable(w)
			return
		}
		respond(w, http.StatusOK, map[string]string{"serviceId": "workspace", "route": "/", "capabilityMode": "cookie"})
	case "messenger":
		if !f.ready(r.Context(), f.messengerReadyURL) {
			platformUnavailable(w)
			return
		}
		respond(w, http.StatusOK, map[string]string{"serviceId": "messenger", "route": "/messenger/", "capabilityMode": "gateway"})
	default:
		respond(w, http.StatusNotFound, map[string]string{"error": "service"})
	}
}
func (f *PlatformFacade) ticket(w http.ResponseWriter, r *http.Request) {
	values := r.Header.Values("X-Phara-Gateway-Key")
	if len(values) != 1 || !secretMatches(values[0], f.config.GatewayKey) {
		platformDenied(w)
		return
	}
	// When forwarded by trusted same-origin gateway, the existing signed-in
	// cookie is the only input. Never trust a supplied account/role/identity.
	session, err := f.reader.fromRequest(r)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			platformDenied(w)
		} else {
			platformUnavailable(w)
		}
		return
	}
	ticket, err := f.config.Signer.Issue(session.Capability, f.reader.now(), f.config.Scope, session.Expires)
	if err != nil {
		platformDenied(w)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Phara-Capability", ticket)
	w.WriteHeader(http.StatusNoContent)
}
func (f *PlatformFacade) introspect(w http.ResponseWriter, r *http.Request) {
	if !f.serviceAuth(r) {
		platformDenied(w)
		return
	}
	var input struct {
		Ticket string `json:"ticket"`
	}
	if !readJSON(w, r, &input, 4096) {
		return
	}
	cap, err := f.verify.Verify(input.Ticket, f.reader.now())
	if err != nil {
		platformDenied(w)
		return
	}
	authorized, err := f.reader.current(r.Context(), cap)
	if err != nil {
		platformUnavailable(w)
		return
	}
	if !authorized {
		platformDenied(w)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}
func (f *PlatformFacade) stats(w http.ResponseWriter, r *http.Request) {
	if !f.serviceAuth(r) {
		platformDenied(w)
		return
	}
	stats, err := (platform.Outbox{DB: f.reader.db}).Stats(r.Context())
	if err != nil {
		platformUnavailable(w)
		return
	}
	respond(w, http.StatusOK, stats)
}
func (f *PlatformFacade) snapshot(w http.ResponseWriter, r *http.Request) {
	if !f.serviceAuth(r) {
		platformDenied(w)
		return
	}
	// Snapshot values and their version are selected from one database snapshot.
	// No password hashes, email addresses, private emoji categories, or task data.
	kind, id := r.PathValue("kind"), r.PathValue("id")
	ctx := r.Context()
	switch kind {
	case "account":
		number, err := strconv.ParseInt(id, 10, 64)
		if err != nil || number <= 0 {
			respond(w, http.StatusBadRequest, map[string]string{"error": "id"})
			return
		}
		var snapshot struct {
			AccountID      int64  `json:"accountId"`
			Version        int64  `json:"version"`
			Active         bool   `json:"active"`
			DisplayName    string `json:"displayName,omitempty"`
			Handle         string `json:"handle,omitempty"`
			AvatarRevision int64  `json:"avatarRevision,omitempty"`
		}
		snapshot.AccountID = number
		err = f.reader.db.QueryRow(ctx, `SELECT COALESCE(v.version,0),COALESCE(a.activated_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id),false),
   CASE WHEN a.activated_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id) THEN COALESCE(p.display_name,'') ELSE '' END,
   CASE WHEN a.activated_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id) THEN COALESCE(p.handle,'') ELSE '' END,
   CASE WHEN a.activated_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id) THEN COALESCE(p.avatar_revision,0) ELSE 0 END
   FROM (SELECT $1::bigint AS id) requested LEFT JOIN phara_accounts a ON a.id=requested.id
   LEFT JOIN phara_account_profiles p ON p.account_id=a.id LEFT JOIN phara_platform_aggregate_versions v ON v.aggregate_id='account:'||requested.id`, number).
			Scan(&snapshot.Version, &snapshot.Active, &snapshot.DisplayName, &snapshot.Handle, &snapshot.AvatarRevision)
		if err != nil {
			platformUnavailable(w)
			return
		}
		respond(w, http.StatusOK, snapshot)
	case "team":
		number, err := strconv.ParseInt(id, 10, 64)
		if err != nil || number <= 0 {
			respond(w, http.StatusBadRequest, map[string]string{"error": "id"})
			return
		}
		var snapshot struct {
			TeamID  int64 `json:"teamId"`
			Version int64 `json:"version"`
			Exists  bool  `json:"exists"`
		}
		snapshot.TeamID = number
		err = f.reader.db.QueryRow(ctx, `SELECT COALESCE(v.version,0),t.id IS NOT NULL FROM (SELECT $1::bigint AS id) requested LEFT JOIN phara_teams t ON t.id=requested.id LEFT JOIN phara_platform_aggregate_versions v ON v.aggregate_id='team:'||requested.id`, number).Scan(&snapshot.Version, &snapshot.Exists)
		if err != nil {
			platformUnavailable(w)
			return
		}
		respond(w, http.StatusOK, snapshot)
	case "emoji":
		if len(id) != 22 || !platform.ValidKeyID(id) {
			respond(w, http.StatusBadRequest, map[string]string{"error": "id"})
			return
		}
		var snapshot struct {
			EmojiID  string `json:"emojiId"`
			Version  int64  `json:"version"`
			Exists   bool   `json:"exists"`
			Archived bool   `json:"archived"`
			Name     string `json:"name,omitempty"`
		}
		snapshot.EmojiID = id
		err := f.reader.db.QueryRow(ctx, `SELECT COALESCE(v.version,0),e.public_id IS NOT NULL,COALESCE(e.archived,false),COALESCE(e.name,'') FROM (SELECT $1::text AS id) requested LEFT JOIN phara_custom_emojis e ON e.public_id=requested.id LEFT JOIN phara_platform_aggregate_versions v ON v.aggregate_id='emoji:'||requested.id`, id).Scan(&snapshot.Version, &snapshot.Exists, &snapshot.Archived, &snapshot.Name)
		if err != nil {
			platformUnavailable(w)
			return
		}
		respond(w, http.StatusOK, snapshot)
	default:
		respond(w, http.StatusNotFound, map[string]string{"error": "snapshot"})
	}
}
