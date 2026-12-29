//go:build phara_quiet_hours_fixture

package main

// Actual ordinary run("serve") assembly with a tagged, exact disposable
// startup seam only. No production config/route/migration, real media, or
// network outside the isolated loopback fixture.
import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/auth"
)

func TestDraftQuietOrdinaryStartupIntegration(t *testing.T) {
	if os.Getenv("PHARA_TEST_QUIET_STARTUP_URL") == "" {
		t.Skip("requires explicit hosted normal startup fixture")
	}
	if os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || os.Getenv("PHARA_LOCAL_SYNTHETIC") != "1" {
		t.Fatal("not exact hosted synthetic startup fixture")
	}
	dsn := os.Getenv("PHARA_TEST_QUIET_STARTUP_URL")
	cfg, e := pgxpool.ParseConfig(dsn)
	if e != nil || cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.Database != "phara_quiet_startup_fixture" || len(cfg.ConnConfig.Fallbacks) != 0 {
		t.Fatal("not exact disposable startup DB")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 70*time.Second)
	defer cancel()
	db, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if e = migrate(ctx, db); e != nil {
		t.Fatal(e)
	}
	var schema int
	var empty bool
	if e = db.QueryRow(ctx, `SELECT (SELECT max(version) FROM phara_schema_migrations),NOT EXISTS(SELECT 1 FROM phara_accounts)`).Scan(&schema, &empty); e != nil || schema != 67 || !empty {
		t.Fatal("wrong fixture base", e)
	}
	bind, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	address := bind.Addr().String()
	_ = bind.Close()
	origin := "http://" + address
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	// Only test-created static files and data paths. Mail/AI/task workers are
	// disabled before invoking the ordinary startup and nothing leaves loopback.
	dir := t.TempDir()
	web := filepath.Join(dir, "web")
	for _, file := range []string{"index.html", "messenger/index.html", "messenger/app.js", "messenger/voice-shell.js", "messenger/voice-panel.css", "messenger/voice-social.css", "messenger/messenger.css", "messenger/message-actions.css", "app.css", "app.js", "emoji-catalog.json", "phara-icon.svg", "workspace-shell-worker.js"} {
		path := filepath.Join(web, file)
		if e = os.MkdirAll(filepath.Dir(path), 0750); e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(path, []byte("synthetic static fixture"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	releases := filepath.Join(dir, "releases")
	if e = os.Mkdir(releases, 0750); e != nil {
		t.Fatal(e)
	}
	for name, value := range map[string]string{"DATABASE_URL": dsn, "PHARA_BASE_URL": origin, "PHARA_ADDR": address, "PHARA_AUTH_KEY": key, "PHARA_DATA_DIR": filepath.Join(dir, "data"), "PHARA_WEB_DIR": web, "PHARA_CLIENT_RELEASE_DIR": releases, "PHARA_TASKS_ENABLED": "0", "PHARA_PROFILE_DETAILS_ENABLED": "0", "PHARA_AGENT_PREVIEW": "0", "PHARA_OPENAI_API_KEY": "", "PHARA_SMTP_ADDRESS": "", "PHARA_SMTP_FROM": "", "PHARA_SMTP_USER": "", "PHARA_SMTP_PASSWORD": "", "PHARA_SERVER_NAME": "", "PHARA_TEST_QUIET_STARTUP": "0"} {
		t.Setenv(name, value)
	}
	client := &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	type result struct {
		body    []byte
		cookies []*http.Cookie
		header  http.Header
		status  int
	}
	call := func(method, path string, body any, cookie *http.Cookie, account int64, requestOrigin string, want int) result {
		t.Helper()
		var raw []byte
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		req, e := http.NewRequestWithContext(ctx, method, origin+path, bytes.NewReader(raw))
		if e != nil {
			t.Fatal(e)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if requestOrigin != "" {
			req.Header.Set("Origin", requestOrigin)
		}
		if account > 0 {
			req.Header.Set("X-Phara-Account", fmt.Sprint(account))
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		resp, e := client.Do(req)
		if e != nil {
			t.Fatalf("actual server request failed: %s %s", method, path)
		}
		defer resp.Body.Close()
		data, e := io.ReadAll(io.LimitReader(resp.Body, 8193))
		if e != nil || len(data) > 8192 || resp.StatusCode != want {
			t.Fatalf("%s %s status=%d want=%d", method, path, resp.StatusCode, want)
		}
		return result{data, resp.Cookies(), resp.Header, resp.StatusCode}
	}
	start := func() func() {
		t.Helper()
		serverCtx, stop := context.WithCancel(ctx)
		done := make(chan error, 1)
		go func() { done <- run(serverCtx, []string{"serve"}) }()
		deadline := time.Now().Add(5 * time.Second)
		ready := false
		for time.Now().Before(deadline) {
			select {
			case e := <-done:
				stop()
				t.Fatal("ordinary startup exited before ready", e)
			default:
			}
			request, e := http.NewRequestWithContext(ctx, "GET", origin+"/readyz", nil)
			if e != nil {
				t.Fatal(e)
			}
			response, e := client.Do(request)
			if e == nil {
				data, _ := io.ReadAll(io.LimitReader(response.Body, 32))
				response.Body.Close()
				if response.StatusCode == 200 && string(data) == "ready\n" {
					ready = true
					break
				}
			}
			time.Sleep(20 * time.Millisecond)
		}
		if !ready {
			stop()
			t.Fatal("ordinary startup never became ready")
		}
		stopped := false
		shutdown := func() {
			if stopped {
				return
			}
			stopped = true
			stop()
			select {
			case e := <-done:
				if e != nil {
					t.Fatal("ordinary shutdown failed", e)
				}
			case <-time.After(4 * time.Second):
				t.Fatal("ordinary shutdown timeout")
			}
		}
		t.Cleanup(shutdown)
		return shutdown
	}
	const policy = "/api/auth/admin/notification-quiet-hours-default"
	const prepare = "/api/auth/admin/draft/quiet-hours-mandatory/prepare"
	const apply = "/api/auth/admin/draft/quiet-hours-mandatory/apply"
	// Actual ordinary server startup, flag OFF, no candidate table or routes.
	stopOff := start()
	for _, x := range []struct{ method, path string }{{"GET", policy}, {"POST", prepare}, {"POST", apply}, {"GET", auth.QuietStartupActivityRoute}} {
		r := call(x.method, x.path, nil, nil, 0, origin, 404)
		if string(r.body) != "404 page not found\n" {
			t.Fatal("ordinary unmatched response changed")
		}
	}
	stopOff()
	// Explicit synthetic opt-in on old schema without review tables must abort
	// the actual ordinary startup before listening/background queue registration.
	t.Setenv("PHARA_TEST_QUIET_STARTUP", "1")
	failCtx, stopFail := context.WithTimeout(ctx, 3*time.Second)
	e = run(failCtx, []string{"serve"})
	stopFail()
	if e == nil || !strings.Contains(e.Error(), "quiet review") {
		t.Fatal("old schema startup did not fail closed", e)
	}
	if conn, e := net.DialTimeout("tcp", address, 150*time.Millisecond); e == nil {
		conn.Close()
		t.Fatal("failed startup still listening")
	}
	// Exact disposable draft DDL only; no migration entry or runtime table creation.
	for _, name := range []string{"drafts-notification-quiet-hours.sql", "drafts-notification-quiet-hours-step-up.sql"} {
		raw, e := os.ReadFile("../../docs/" + name)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = db.Exec(ctx, string(raw)); e != nil {
			t.Fatal(e)
		}
	}
	if _, e = db.Exec(ctx, `CREATE TABLE phara_fixture_quiet_activity_generation(singleton boolean PRIMARY KEY DEFAULT true CHECK(singleton),generation bigint NOT NULL CHECK(generation>0),policy_version bigint NOT NULL CHECK(policy_version>0));INSERT INTO phara_fixture_quiet_activity_generation SELECT true,1,version FROM phara_draft_notification_quiet_policy WHERE singleton`); e != nil {
		t.Fatal(e)
	}
	seed, e := auth.New(db, origin, key)
	if e != nil {
		t.Fatal(e)
	}
	adminID, memberID, e := seed.SeedQuietStartupFixture(ctx, address)
	if e != nil {
		t.Fatal(e)
	}
	stopOn := start()
	pickCookie := func(r result, name string) *http.Cookie {
		t.Helper()
		for _, c := range r.cookies {
			if c.Name == name && c.Value != "" {
				return c
			}
		}
		t.Fatal("missing actual login cookie")
		return nil
	}
	// Avoid a TOTP boundary during the actual previous/current-window test.
	if remain := 30 - time.Now().Unix()%30; remain <= 5 {
		time.Sleep(time.Duration(remain+1) * time.Second)
	}
	step := time.Now().Unix() / 30
	login := func(email string) result {
		return call("POST", "/api/auth/login", map[string]string{"email": email, "password": auth.QuietStartupFixturePassword}, nil, 0, origin, 200)
	}
	adminChallenge := pickCookie(login(auth.QuietStartupFixtureAdmin), "phara_totp")
	adminCookie := pickCookie(call("POST", "/api/auth/totp", map[string]string{"code": auth.QuietStartupFixtureCode(step - 1)}, adminChallenge, 0, origin, 200), "phara_session")
	memberCookie := pickCookie(login(auth.QuietStartupFixtureMember), "phara_session")
	denied := call("GET", policy, nil, memberCookie, memberID, origin, 403)
	if bytes.Contains(denied.body, []byte("schedule")) || bytes.Contains(denied.body, []byte("version")) {
		t.Fatal("private policy leaked")
	}
	call("GET", policy, nil, adminCookie, memberID, origin, 401)
	call("GET", policy, nil, adminCookie, adminID, origin, 200)
	now := time.Now().UTC()
	minute := now.Hour()*60 + now.Minute()
	intent := map[string]any{"expectedVersion": 1, "expectedMandatory": false, "mandatory": true, "schedule": map[string]any{"enabled": true, "zone": "UTC", "startMinute": (minute + 1439) % 1440, "endMinute": (minute + 2) % 1440}}
	call("POST", prepare, intent, adminCookie, adminID, "http://forged.example.test", 403)
	prepared := func() string {
		t.Helper()
		r := call("POST", prepare, intent, adminCookie, adminID, origin, 200)
		var v struct {
			Handle string `json:"handle"`
		}
		if json.Unmarshal(r.body, &v) != nil || v.Handle == "" || r.header.Get("Cache-Control") != "no-store" {
			t.Fatal("actual preview unavailable")
		}
		return v.Handle
	}
	submit := func(handle string, want int) {
		t.Helper()
		r := call("POST", apply, map[string]any{"handle": handle, "intent": intent, "password": auth.QuietStartupFixturePassword, "code": auth.QuietStartupFixtureCode(step)}, adminCookie, adminID, origin, want)
		if r.header.Get("Cache-Control") != "no-store" {
			t.Fatal("step-up cached")
		}
		if want == 204 && (len(r.body) != 0 || len(r.cookies) != 0) {
			t.Fatal("step-up issued reusable proof/session")
		}
	}
	type frame struct {
		Type       string `json:"type"`
		Generation int64  `json:"generation,omitempty"`
	}
	recv := func(conn *websocket.Conn, want string, gen int64) {
		t.Helper()
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		kind, raw, e := conn.ReadMessage()
		if e != nil || kind != websocket.TextMessage {
			t.Fatal("actual synthetic WS unavailable")
		}
		fields := map[string]json.RawMessage{}
		var f frame
		if json.Unmarshal(raw, &fields) != nil || json.Unmarshal(raw, &f) != nil || f.Type != want || f.Generation != gen || len(fields) != (map[bool]int{true: 2, false: 1}[gen > 0]) {
			t.Fatal("unexpected or private WS frame")
		}
	}
	dial := func() (*websocket.Conn, *http.Response, error) {
		h := http.Header{"Origin": []string{origin}, "Cookie": []string{memberCookie.Name + "=" + memberCookie.Value}}
		return websocket.DefaultDialer.DialContext(ctx, "ws"+strings.TrimPrefix(origin, "http")+auth.QuietStartupActivityRoute, h)
	}
	open := func(gen int64) *websocket.Conn {
		t.Helper()
		conn, _, e := dial()
		if e != nil {
			t.Fatal("actual synthetic WS handshake failed", e)
		}
		t.Cleanup(func() { _ = conn.Close() })
		recv(conn, "ready", gen)
		return conn
	}
	probe := func(conn *websocket.Conn, gen int64, want string, resultGen int64) {
		t.Helper()
		_ = conn.SetWriteDeadline(time.Now().Add(500 * time.Millisecond))
		if e := conn.WriteJSON(frame{Type: "probe", Generation: gen}); e != nil {
			t.Fatal("probe write")
		}
		recv(conn, want, resultGen)
	}
	current := func(wantPolicy, wantGeneration int64) {
		t.Helper()
		var p, g, pv int64
		if e := db.QueryRow(ctx, `SELECT p.version,g.generation,g.policy_version FROM phara_draft_notification_quiet_policy p CROSS JOIN phara_fixture_quiet_activity_generation g WHERE p.singleton AND g.singleton`).Scan(&p, &g, &pv); e != nil || p != wantPolicy || g != wantGeneration || pv != p {
			t.Fatal("policy/generation atomic mismatch", e)
		}
	}
	ws1 := open(1)
	probe(ws1, 1, "activity", 1)
	stale := prepared()
	if _, e = db.Exec(ctx, `UPDATE phara_accounts SET is_first_admin=false WHERE id=$1`, adminID); e != nil {
		t.Fatal(e)
	}
	submit(stale, 403)
	if _, e = db.Exec(ctx, `UPDATE phara_accounts SET is_first_admin=true WHERE id=$1`, adminID); e != nil {
		t.Fatal(e)
	}
	submit(stale, 409)
	current(1, 1)
	probe(ws1, 1, "activity", 1)
	// A valid fresh credential cannot commit if generation write is unavailable.
	// Roll back the exact owner transaction, then restore fixture singleton and
	// retry the same fresh proof; no OTP/challenge/policy consumption escaped.
	fresh := prepared()
	var watermark int64
	if e = db.QueryRow(ctx, `SELECT last_totp_step FROM phara_accounts WHERE id=$1`, adminID).Scan(&watermark); e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec(ctx, `DELETE FROM phara_fixture_quiet_activity_generation WHERE singleton`); e != nil {
		t.Fatal(e)
	}
	submit(fresh, 500)
	var p, last int64
	if e = db.QueryRow(ctx, `SELECT p.version,a.last_totp_step FROM phara_draft_notification_quiet_policy p CROSS JOIN phara_accounts a WHERE p.singleton AND a.id=$1`, adminID).Scan(&p, &last); e != nil || p != 1 || last != watermark {
		t.Fatal("failed generation transition committed policy/proof", e)
	}
	if _, e = db.Exec(ctx, `INSERT INTO phara_fixture_quiet_activity_generation VALUES(true,1,1)`); e != nil {
		t.Fatal(e)
	}
	submit(fresh, 204)
	current(2, 2)
	// Bound old connection cannot use old or guessed current generation. Fresh
	// connection authenticates now, but current mandatory quiet policy denies.
	probe(ws1, 1, "denied", 0)
	probe(ws1, 2, "denied", 0)
	ws2 := open(2)
	probe(ws2, 2, "denied", 0)
	digest := sha256.Sum256([]byte(memberCookie.Value))
	if _, e = db.Exec(ctx, `DELETE FROM phara_web_sessions WHERE token_hash=$1`, digest[:]); e != nil {
		t.Fatal(e)
	}
	probe(ws2, 2, "denied", 0)
	conn, resp, e := dial()
	if conn != nil {
		conn.Close()
	}
	if resp != nil {
		resp.Body.Close()
	}
	if e == nil || resp == nil || resp.StatusCode != 401 {
		t.Fatal("revoked session reconnected")
	}
	var latest, successes int
	if e = db.QueryRow(ctx, `SELECT max(version) FROM phara_schema_migrations`).Scan(&latest); e != nil || latest != 67 {
		t.Fatal("fixture ledger changed", e)
	}
	if e = db.QueryRow(ctx, `SELECT count(*) FROM phara_audit_events WHERE action='settings.notification-quiet-hours-mandatory' AND outcome='success'`).Scan(&successes); e != nil || successes != 1 {
		t.Fatal("unexpected committed owner audit", e)
	}
	_ = ws1.Close()
	_ = ws2.Close()
	stopOn()
	t.Log("actual ordinary startup fixture: OFF endpoints denied, old schema opt-in refuses startup, current admin MFA and role ABA denied, generation-write failure rolls back exact policy/proof, genuine fresh action commits generation, old/current-quiet/revoked recipient WS activity denied, schema67 unchanged")
}
