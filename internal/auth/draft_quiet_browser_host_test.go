//go:build phara_quiet_hours_fixture

package auth

// TEST ONLY: GitHub-hosted disposable loopback browser-to-owner host. No
// production mux registration, credentials, data, migration or grants. Only
// exact known static fixtures and actual auth/draft handlers are reachable.
import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestDraftQuietBrowserHost(t *testing.T) {
	if os.Getenv("PHARA_TEST_QUIET_BROWSER_HOST") != "1" {
		t.Skip("requires explicitly isolated hosted browser fixture")
	}
	if os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || os.Getenv("PHARA_LOCAL_SYNTHETIC") != "1" || os.Getenv("PHARA_TEST_QUIET_BROWSER_ARTIFACTS") != "/fixture" {
		t.Fatal("not exact hosted loopback browser fixture")
	}
	dsn := os.Getenv("PHARA_TEST_QUIET_BROWSER_URL")
	cfg, e := pgxpool.ParseConfig(dsn)
	if dsn == "" || e != nil || cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.Database != "phara_quiet_browser_fixture" || len(cfg.ConnConfig.Fallbacks) != 0 {
		t.Fatal("not exact disposable browser DB")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	db, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	var empty bool
	var schemaVersion int
	if e = db.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM phara_accounts),(SELECT max(version) FROM phara_schema_migrations)`).Scan(&empty, &schemaVersion); e != nil || !empty {
		t.Fatal("browser fixture requires fresh empty migrated DB", e)
	}
	const fixtureSchema = 67 // pinned exact candidate base, never inferred from DB
	if schemaVersion != fixtureSchema {
		t.Fatal("unexpected fixture migration base")
	}
	probe := &Service{db: db}
	if off, e := (&Service{}).quietOwnerCandidate(ctx, quietOwnerGate{}); e != nil || off != nil {
		t.Fatal("disabled gate touched DB or installed routes", e)
	}
	if candidate, e := probe.quietOwnerCandidate(ctx, quietOwnerGate{enabled: true, exactSchema: fixtureSchema}); !errors.Is(e, errQuietOwnerUnavailable) || candidate != nil {
		t.Fatal("old schema without quiet tables accepted", e)
	}
	for _, file := range []string{"drafts-notification-quiet-hours.sql", "drafts-notification-quiet-hours-step-up.sql"} {
		raw, e := os.ReadFile(filepath.Join("../../docs", file))
		if e != nil {
			t.Fatal(e)
		}
		if _, e = db.Exec(ctx, string(raw)); e != nil {
			t.Fatal(e)
		}
	}
	assets := map[string]struct {
		mime string
		raw  []byte
	}{}
	for _, asset := range []struct{ path, file, mime string }{{"/", "fixture.html", "text/html; charset=utf-8"}, {"/fixture.js", "fixture.js", "text/javascript; charset=utf-8"}, {"/fixture.css", "fixture.css", "text/css; charset=utf-8"}} {
		raw, e := os.ReadFile(filepath.Join("/fixture", asset.file))
		if e != nil || len(raw) == 0 || len(raw) > 3<<20 {
			t.Fatal("invalid bounded static browser fixture", asset.file, e)
		}
		assets[asset.path] = struct {
			mime string
			raw  []byte
		}{asset.mime, raw}
	}
	listener, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer listener.Close()
	origin := "http://" + listener.Addr().String()
	var clock atomic.Int64
	initial := time.Unix(time.Now().Unix()/30*30+5, 0).UTC()
	clock.Store(initial.UnixNano())
	now := func() time.Time { return time.Unix(0, clock.Load()).UTC() }
	s, e := New(db, origin, base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if e != nil {
		t.Fatal(e)
	}
	s.now = now
	if candidate, e := s.quietOwnerCandidate(ctx, quietOwnerGate{enabled: true, exactSchema: fixtureSchema + 1}); !errors.Is(e, errQuietOwnerUnavailable) || candidate != nil {
		t.Fatal("unregistered future schema accepted", e)
	}
	candidate, e := s.quietOwnerCandidate(ctx, quietOwnerGate{enabled: true, exactSchema: fixtureSchema})
	if e != nil || candidate == nil {
		t.Fatal("synthetic owner gate unavailable", e)
	}
	normal := http.NewServeMux()
	s.Register(normal)
	for _, x := range []struct{ method, path string }{{"POST", draftQuietStepPrepare}, {"POST", draftQuietStepApply}, {"GET", draftQuietAdminRoute}} {
		r := httptest.NewRequest(x.method, x.path, nil)
		if _, pattern := normal.Handler(r); pattern != "" {
			t.Fatal("candidate leaked into ordinary server")
		}
		got, baseline := httptest.NewRecorder(), httptest.NewRecorder()
		normal.ServeHTTP(got, r)
		http.NewServeMux().ServeHTTP(baseline, r)
		if got.Code != 404 || got.Code != baseline.Code || got.Body.String() != baseline.Body.String() || got.Header().Get("Content-Type") != baseline.Header().Get("Content-Type") {
			t.Fatal("ordinary missing-route behavior changed")
		}
	}
	t.Log("quiet owner gate: OFF without DB, old schema without tables and wrong ledger rejected; candidate routes absent from ordinary Service.Register")
	// Test-only deterministic credentials, never actual account material. The
	// browser runner computes synthetic TOTP locally, never receives a secret.
	const email = "quiet-connected-admin@example.test"
	const password = "fixture-only long password!"
	secret := bytes.Repeat([]byte{77}, 20)
	hash, e := newPassword(password)
	if e != nil {
		t.Fatal(e)
	}
	sealed := s.secrets.Seal(nil, nil, secret, []byte(email))
	clear(secret)
	var adminID int64
	if e = db.QueryRow(ctx, `INSERT INTO phara_accounts(email,activated_at,totp_secret,password_hash,is_first_admin) VALUES($1,$2,$3,$4,true) RETURNING id`, email, now(), sealed, hash).Scan(&adminID); e != nil {
		t.Fatal(e)
	}
	clear(hash)
	clear(sealed)
	controlKey, _ := newToken()
	finished := make(chan struct{})
	var once sync.Once
	var prepareCalls, applyCalls atomic.Int64
	type fixtureState struct {
		Now          time.Time `json:"now"`
		AccountID    int64     `json:"accountId"`
		Version      int64     `json:"version"`
		Mandatory    bool      `json:"mandatory"`
		Role         bool      `json:"role"`
		LastStep     int64     `json:"lastStep"`
		Attempts     int       `json:"attempts"`
		Sessions     int       `json:"sessions"`
		Successes    int       `json:"successes"`
		PrepareCalls int64     `json:"prepareCalls"`
		ApplyCalls   int64     `json:"applyCalls"`
	}
	state := func(c context.Context) (fixtureState, error) {
		var x fixtureState
		x.Now = now()
		x.AccountID = adminID
		x.PrepareCalls = prepareCalls.Load()
		x.ApplyCalls = applyCalls.Load()
		e := db.QueryRow(c, `SELECT p.version,p.mandatory,a.is_first_admin,a.last_totp_step,a.failed_attempts,(SELECT count(*) FROM phara_web_sessions WHERE account_id=a.id),(SELECT count(*) FROM phara_audit_events WHERE action=$2 AND outcome='success') FROM phara_accounts a CROSS JOIN phara_draft_notification_quiet_policy p WHERE a.id=$1 AND p.singleton`, adminID, draftQuietStepAudit).Scan(&x.Version, &x.Mandatory, &x.Role, &x.LastStep, &x.Attempts, &x.Sessions, &x.Successes)
		return x, e
	}
	control := func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.RawQuery != "" || r.URL.ForceQuery || len(r.Header.Values("Origin")) != 0 || len(r.Header.Values("X-Phara-Fixture-Control")) != 1 || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Phara-Fixture-Control")), []byte(controlKey)) != 1 {
			respond(w, 403, map[string]string{"error": "fixture-control"})
			return
		}
		var input struct {
			Operation string `json:"operation"`
		}
		if !readJSON(w, r, &input, 128) {
			return
		}
		var e error
		switch input.Operation {
		case "state":
		case "next-step":
			clock.Add(int64(30 * time.Second))
		case "expire":
			clock.Add(int64(3 * time.Minute))
		case "revoke-session":
			_, e = db.Exec(r.Context(), `DELETE FROM phara_web_sessions WHERE account_id=$1`, adminID)
		case "revoke-role":
			_, e = db.Exec(r.Context(), `UPDATE phara_accounts SET is_first_admin=false WHERE id=$1`, adminID)
		case "fail-audit":
			_, e = db.Exec(r.Context(), `CREATE FUNCTION phara_draft_browser_fail_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.action='settings.notification-quiet-hours-mandatory' AND NEW.outcome='success' THEN RAISE EXCEPTION 'synthetic browser audit failure'; END IF; RETURN NEW; END $$; CREATE TRIGGER phara_draft_browser_fail_audit BEFORE INSERT ON phara_audit_events FOR EACH ROW EXECUTE FUNCTION phara_draft_browser_fail_audit()`)
		case "restore-audit":
			_, e = db.Exec(r.Context(), `DROP TRIGGER phara_draft_browser_fail_audit ON phara_audit_events; DROP FUNCTION phara_draft_browser_fail_audit()`)
		case "finish":
			x, err := state(r.Context())
			if err != nil || x.Version != 3 || x.Mandatory || x.Role || x.Successes != 2 || x.ApplyCalls < 7 || x.PrepareCalls < 7 {
				respond(w, 409, map[string]string{"error": "fixture-incomplete"})
				return
			}
			respond(w, 200, x)
			once.Do(func() { close(finished) })
			return
		default:
			respond(w, 400, map[string]string{"error": "fixture-control"})
			return
		}
		if e != nil {
			respond(w, 500, map[string]string{"error": "fixture-control"})
			return
		}
		x, e := state(r.Context())
		if e != nil {
			respond(w, 500, map[string]string{"error": "fixture-control"})
			return
		}
		respond(w, 200, x)
	}
	mux := http.NewServeMux()
	for path, asset := range assets {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != path || r.URL.RawQuery != "" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", asset.mime)
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Referrer-Policy", "no-referrer")
			w.Header().Set("Content-Security-Policy", "default-src 'self'; connect-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; form-action 'self'; frame-ancestors 'none'")
			_, _ = w.Write(asset.raw)
		})
	}
	// Exact real login handlers, never a fake login result or a generalized
	// production server with unrelated routes. All fixture endpoints expire
	// when the hosted test ends; ordinary Service.Register is unchanged.
	mux.HandleFunc("POST /api/auth/login", s.sameOrigin(s.login))
	mux.HandleFunc("POST /api/auth/totp", s.sameOrigin(s.finishLogin))
	mux.HandleFunc("GET /api/auth/session", s.session)
	mux.Handle("GET "+draftQuietAdminRoute, candidate)
	mux.HandleFunc("GET /fixture-clock", func(w http.ResponseWriter, r *http.Request) { respond(w, 200, map[string]time.Time{"now": now()}) })
	wrap := func(apply bool) http.HandlerFunc {
		actual := candidate.ServeHTTP
		return func(w http.ResponseWriter, r *http.Request) {
			if apply {
				applyCalls.Add(1)
			} else {
				prepareCalls.Add(1)
			}
			select {
			case <-r.Context().Done():
				return
			case <-time.After(200 * time.Millisecond):
			}
			actual(w, r)
		}
	}
	mux.HandleFunc("POST "+draftQuietStepPrepare, wrap(false))
	mux.HandleFunc("POST "+draftQuietStepApply, wrap(true))
	mux.HandleFunc("POST /fixture-control", control)
	restricted := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil || host != "127.0.0.1" || r.Host != listener.Addr().String() {
			respond(w, 403, map[string]string{"error": "fixture-host"})
			return
		}
		mux.ServeHTTP(w, r)
	})
	server := &http.Server{Handler: restricted, ReadHeaderTimeout: 2 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 5 * time.Second, MaxHeaderBytes: 8192}
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()
	defer func() { _ = server.Close() }()
	ready, e := json.Marshal(map[string]string{"origin": origin, "controlKey": controlKey, "kind": "synthetic-quiet-owner-browser"})
	if e != nil {
		t.Fatal(e)
	}
	// Ephemeral runner-only control key; never logged, exposed to page, or used
	// outside this disposable fixture. Node removes no user data or secrets.
	if e = os.WriteFile("/fixture/ready.tmp", ready, 0644); e != nil {
		t.Fatal(e)
	}
	if e = os.Rename("/fixture/ready.tmp", "/fixture/ready.json"); e != nil {
		t.Fatal(e)
	}
	select {
	case <-finished:
	case err := <-serveErr:
		if !errors.Is(err, http.ErrServerClosed) {
			t.Fatal("fixture host failed", err)
		}
		t.Fatal("fixture host closed early")
	case <-ctx.Done():
		t.Fatal("connected browser fixture did not finish")
	}
	closeCtx, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	if e = server.Shutdown(closeCtx); e != nil {
		t.Fatal(e)
	}
	var latestSchema, clean int
	if e = db.QueryRow(ctx, `SELECT max(version) FROM phara_schema_migrations`).Scan(&latestSchema); e != nil || latestSchema != schemaVersion {
		t.Fatal("registered migration changed", e)
	}
	if e = db.QueryRow(ctx, `SELECT count(*) FROM phara_audit_events WHERE action=$1 AND outcome='success' AND actor_id=$2 AND origin='web' AND space_id IS NULL AND object_kind IS NULL AND object_id IS NULL AND related_id IS NULL AND role IS NULL AND window_start IS NULL`, draftQuietStepAudit, adminID).Scan(&clean); e != nil || clean != 2 {
		t.Fatal("metadata-only actual audit mismatch", e)
	}
	t.Log("connected browser host: actual same-origin login/session and owner step-up, two committed policy changes, metadata-only audit, revoked role and unchanged schema version " + strconv.Itoa(schemaVersion))
}
