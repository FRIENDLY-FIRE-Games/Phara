package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/auth"
)

func TestProfileDetailsMigrationAndProductionMux(t *testing.T) {
	dsn := os.Getenv("PHARA_TEST_TASKS_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires an isolated local synthetic migration fixture")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.Database != "phara_tasks_fixture" || len(cfg.ConnConfig.Fallbacks) > 0 {
		t.Fatal("expected exact local phara_tasks_fixture")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	base, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer base.Close()
	schema := fmt.Sprintf("profile_067_%d", time.Now().UnixNano())
	if _, err = base.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if _, err := base.Exec(cleanup, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	}()
	config := cfg.Copy()
	config.ConnConfig.RuntimeParams["search_path"] = schema
	config.MaxConns = 4
	db, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// Reconstruct the genuine version-66 schema from the historical ordered files.
	// Seed existing accounts before invoking the actual embedded 067 migration.
	files, err := filepath.Glob("migrations/*.sql")
	if err != nil || len(files) != 67 {
		t.Fatal("unexpected migration inventory", len(files), err)
	}
	for i, file := range files[:66] {
		if !strings.HasPrefix(filepath.Base(file), fmt.Sprintf("%03d_", i+1)) {
			t.Fatal("migration order", file)
		}
		raw, e := os.ReadFile(file)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = db.Exec(ctx, string(raw)); e != nil {
			t.Fatalf("version-66 fixture %s: %v", file, e)
		}
	}
	if v, e := readSchemaVersion(ctx, db); e != nil || v != 66 {
		t.Fatal("pre-upgrade schema", v, e)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	var absent bool
	if err = db.QueryRow(ctx, `SELECT to_regclass('phara_account_profile_details') IS NULL`).Scan(&absent); err != nil || !absent {
		t.Fatal("067 table present in schema 66", err)
	}
	exec(`INSERT INTO phara_accounts(email,activated_at,totp_secret,is_first_admin) VALUES ('owner-login@example.test',now(),'',false),('peer-login@example.test',now(),'',false),('admin-login@example.test',now(),'',true),('inactive-login@example.test',now(),'',false),('service-login@example.test',now(),'',false); INSERT INTO phara_service_accounts(account_id,name) VALUES (5,'Synthetic'); UPDATE phara_accounts SET activated_at=NULL WHERE id=4`)
	tokens := make([]string, 6)
	for id := 1; id <= 5; id++ {
		b := make([]byte, 32)
		b[0] = byte(id)
		tokens[id] = base64.RawURLEncoding.EncodeToString(b)
		digest := sha256.Sum256([]byte(tokens[id]))
		exec(`INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES($1,$2,now()+interval '1 hour',$3)`, digest[:], id, id == 3)
	}
	var scope string
	if err = db.QueryRow(ctx, `SELECT server_scope::text FROM phara_platform_config WHERE singleton`).Scan(&scope); err != nil {
		t.Fatal(err)
	}
	cliRaw := make([]byte, 32)
	cliRaw[0] = 91
	cliToken := base64.RawURLEncoding.EncodeToString(cliRaw)
	cliHash := sha256.Sum256([]byte(cliToken))
	exec(`INSERT INTO phara_cli_connections(account_id,token_hash,expires_at) VALUES(1,$1,now()+interval '1 hour')`, cliHash[:])
	const origin = "http://127.0.0.1:8080"
	app, err := auth.New(db, origin, base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	prod := http.NewServeMux()
	app.Register(prod)
	const path = "/api/auth/profile-details"
	call := func(mux *http.ServeMux, actor int, header, method, url, body, requestOrigin string, changes ...func(*http.Request)) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(ctx, method, origin+url, bytes.NewBufferString(body))
		if actor > 0 {
			req.AddCookie(&http.Cookie{Name: "phara_session", Value: tokens[actor]})
		}
		if header != "" {
			req.Header.Set("X-Phara-Account", header)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", requestOrigin)
		req.Header.Set("X-Phara-Profile-Scope", scope)
		for _, change := range changes {
			change(req)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	expect := func(rec *httptest.ResponseRecorder, status int) map[string]any {
		t.Helper()
		if rec.Code != status {
			t.Fatalf("status %d want %d response %s", rec.Code, status, rec.Body.String())
		}
		if status != 404 || rec.Header().Get("Content-Type") == "application/json" {
			if rec.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("cacheable profile response")
			}
		}
		var out map[string]any
		if status == 200 {
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
		}
		return out
	}
	expect(call(prod, 1, "1", "GET", path, "", origin), 404)
	beforeIdentity := expect(call(prod, 1, "1", "GET", "/api/auth/profile", "", origin), 200)
	beforeSession := expect(call(prod, 1, "1", "GET", "/api/auth/session", "", origin), 200)
	if _, ok := beforeSession["profileDetailsScope"]; ok {
		t.Fatal("pre-migration capability")
	}
	if err = migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err = migrate(ctx, db); err != nil {
		t.Fatal("idempotent migration", err)
	}
	if v, e := readSchemaVersion(ctx, db); e != nil || v != 67 {
		t.Fatal("post-upgrade schema", v, e)
	}
	var initialRows int
	if err = db.QueryRow(ctx, `SELECT count(*) FROM phara_account_profile_details`).Scan(&initialRows); err != nil || initialRows != 0 {
		t.Fatal("profile data must not be backfilled", err)
	}
	expect(call(prod, 1, "1", "GET", path, "", origin), 404)
	if _, ok := expect(call(prod, 1, "1", "GET", "/api/auth/session", "", origin), 200)["profileDetailsScope"]; ok {
		t.Fatal("disabled flag advertises profile details")
	}
	enabledApp, err := auth.New(db, origin, base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	enabledApp.EnableProfileDetails()
	mux := http.NewServeMux()
	enabledApp.Register(mux)
	if enabled := expect(call(mux, 1, "1", "GET", "/api/auth/session", "", origin), 200); enabled["profileDetailsScope"] != scope {
		t.Fatal("missing current scope capability", enabled)
	}
	bearer := func(req *http.Request) { req.Header.Set("Authorization", "Bearer "+cliToken) }
	expect(call(mux, 0, "1", "GET", path, "", origin, bearer), 401)
	expect(call(mux, 1, "1", "GET", path, "", origin, bearer), 401)
	expect(call(mux, 1, "1", "GET", path, "", origin, func(req *http.Request) { req.Header.Del("X-Phara-Profile-Scope") }), 401)
	expect(call(mux, 1, "1", "GET", path, "", origin, func(req *http.Request) { req.Header.Add("X-Phara-Profile-Scope", scope) }), 401)
	expect(call(mux, 1, "1", "GET", path, "", origin, func(req *http.Request) {
		req.Header.Set("X-Phara-Profile-Scope", "12345678-9abc-4def-8123-456789abcdef")
	}), 401)
	expect(call(mux, 1, "1", "GET", path, "", "https://foreign.invalid"), 403)
	expect(call(mux, 1, "1", "GET", path+"?unknown=1", "", origin), 400)
	expect(call(mux, 1, "1", "GET", path, "{}", origin), 400)
	get := func(actor int, header, url string, status int) map[string]any {
		return expect(call(mux, actor, header, "GET", url, "", origin), status)
	}
	put := func(actor int, header, url, body string, status int) map[string]any {
		return expect(call(mux, actor, header, "PUT", url, body, origin), status)
	}
	baseDetails := get(1, "1", path, 200)
	if baseDetails["version"] != float64(0) || baseDetails["workEmail"] != "" || baseDetails["workEmailVisible"] != false {
		t.Fatalf("default %+v", baseDetails)
	}
	const body = `{"version":0,"title":"Engineer","team":"Studio","bio":"About","timezone":"Europe/Amsterdam","status":"Working","availability":"busy","workEmail":"public-work@example.test","workPhone":"+31 123 456","workMessenger":"Telegram: @work","workEmailVisible":false,"workPhoneVisible":false,"workMessengerVisible":false}`
	for _, actor := range []int{0, 4, 5} {
		get(actor, fmt.Sprint(actor), path, 401)
	}
	get(1, "", path, 401)
	get(1, "2", path, 401)
	get(2, "2", path+"/4", 404)
	get(2, "2", path+"/5", 404)
	get(2, "2", path+"/9999", 404)
	expect(call(mux, 1, "1", "PUT", path, body, "https://foreign.invalid"), 403)
	owner := put(1, "1", path, body, 200)
	if owner["version"] != float64(1) || owner["workEmail"] != "public-work@example.test" || owner["workEmailVisible"] != false {
		t.Fatalf("owner %+v", owner)
	}
	for _, actor := range []int{1, 2, 3} {
		member := get(actor, fmt.Sprint(actor), path+"/1", 200)
		if member["title"] != "Engineer" || member["team"] != "Studio" || member["timezone"] != "Europe/Amsterdam" || member["availability"] != "busy" {
			t.Fatalf("member %+v", member)
		}
		for _, key := range []string{"workEmail", "workPhone", "workMessenger", "email", "workEmailVisible", "version", "handle", "avatarUrl"} {
			if _, ok := member[key]; ok {
				t.Fatalf("private member field %q", key)
			}
		}
	}
	put(1, "1", path, body, 409)
	put(2, "1", path, body, 401)
	if code := call(mux, 3, "3", "PUT", path+"/1", body, origin).Code; code != 405 {
		t.Fatalf("foreign write %d", code)
	}
	reveal := strings.Replace(strings.Replace(body, `"version":0`, `"version":1`, 1), `"workEmailVisible":false`, `"workEmailVisible":true`, 1)
	put(1, "1", path, reveal, 200)
	member := get(2, "2", path+"/1", 200)
	if member["workEmail"] != "public-work@example.test" || member["workPhone"] != nil || member["workMessenger"] != nil {
		t.Fatalf("projection %+v", member)
	}
	// Visibility is independent for all three contacts. Toggling one hides the
	// previous one even when the caller is a privileged server member.
	phone := strings.Replace(strings.Replace(body, `"version":0`, `"version":2`, 1), `"workPhoneVisible":false`, `"workPhoneVisible":true`, 1)
	put(1, "1", path, phone, 200)
	member = get(3, "3", path+"/1", 200)
	if member["workEmail"] != nil || member["workPhone"] != "+31 123 456" || member["workMessenger"] != nil {
		t.Fatalf("phone-only projection %+v", member)
	}
	messenger := strings.Replace(strings.Replace(body, `"version":0`, `"version":3`, 1), `"workMessengerVisible":false`, `"workMessengerVisible":true`, 1)
	put(1, "1", path, messenger, 200)
	member = get(2, "2", path+"/1", 200)
	if member["workEmail"] != nil || member["workPhone"] != nil || member["workMessenger"] != "Telegram: @work" {
		t.Fatalf("messenger-only projection %+v", member)
	}
	// Compare-and-swap on two simultaneous authorized writes: exactly one wins.
	hidden := strings.Replace(body, `"version":0`, `"version":4`, 1)
	out := make(chan int, 2)
	for range 2 {
		go func() { out <- call(mux, 1, "1", "PUT", path, hidden, origin).Code }()
	}
	a, b := <-out, <-out
	if !((a == 200 && b == 409) || (a == 409 && b == 200)) {
		t.Fatalf("CAS %d/%d", a, b)
	}
	member = get(2, "2", path+"/1", 200)
	if member["workEmail"] != nil || member["workPhone"] != nil || member["workMessenger"] != nil {
		t.Fatal("hidden contact exposed")
	}
	if latest := get(1, "1", path, 200); latest["version"] != float64(5) {
		t.Fatalf("stale version %+v", latest)
	}
	ordinarySession := call(mux, 1, "1", "GET", "/api/auth/session", "", origin)
	if ordinarySession.Code != 200 || strings.Contains(ordinarySession.Body.String(), "public-work@example.test") || strings.Contains(ordinarySession.Body.String(), "Telegram: @work") {
		t.Fatal("draft contact leaked through existing session DTO")
	}
	afterIdentity := expect(call(prod, 1, "1", "GET", "/api/auth/profile", "", origin), 200)
	if afterIdentity["version"] != beforeIdentity["version"] || afterIdentity["handle"] != beforeIdentity["handle"] || afterIdentity["avatarRevision"] != beforeIdentity["avatarRevision"] || afterIdentity["email"] != beforeIdentity["email"] {
		t.Fatal("base identity was changed")
	}
	// Actual existing CLI path remains accessible, but profile details never accept bearer.
	cliReq := httptest.NewRequestWithContext(ctx, "GET", origin+"/api/v1/documents/search?q=fixture", nil)
	bearer(cliReq)
	cliResponse := httptest.NewRecorder()
	mux.ServeHTTP(cliResponse, cliReq)
	if cliResponse.Code != 200 {
		t.Fatal("existing CLI route", cliResponse.Code, cliResponse.Body.String())
	}
	if strings.Contains(cliResponse.Body.String(), "public-work@example.test") {
		t.Fatal("CLI private contact leak")
	}
	var count int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM phara_audit_events WHERE action='account.profile.details.update' AND actor_id=1 AND object_id=1`).Scan(&count); err != nil || count != 5 {
		t.Fatalf("audit %d %v", count, err)
	}
	exec(`DELETE FROM phara_web_sessions WHERE account_id=2`)
	get(2, "2", path+"/1", 401)
	exec(`UPDATE phara_accounts SET activated_at=NULL WHERE id=1`)
	get(3, "3", path+"/1", 404)
	get(1, "1", path, 401)
	cliResponse = httptest.NewRecorder()
	mux.ServeHTTP(cliResponse, cliReq)
	if cliResponse.Code != 401 {
		t.Fatal("deactivation did not revoke existing CLI credential", cliResponse.Code)
	}
}
