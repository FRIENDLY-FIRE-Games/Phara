package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/auth"
)

func verifyAccountRecoverySecurity(t *testing.T, ctx context.Context, db *pgxpool.Pool, app *auth.Service, mux *http.ServeMux) {
	t.Helper()
	const origin = "http://127.0.0.1:8080"
	app.RegisterAccountMail(ctx, mux, auth.SMTP{})
	token := func(n byte) string { b := make([]byte, 32); b[0] = n; return base64.RawURLEncoding.EncodeToString(b) }
	hash := func(s string) []byte { b := sha256.Sum256([]byte(s)); return b[:] }
	var id int64
	if err := db.QueryRow(ctx, `INSERT INTO phara_accounts(email,activated_at) VALUES ('recovery-security@example.test',now()) RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	request := func(method, path, body, cookie, bearer string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequestWithContext(ctx, method, origin+path, strings.NewReader(body))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: "phara_session", Value: cookie})
		}
		if bearer != "" {
			r.Header.Set("Authorization", "Bearer "+bearer)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: HTTP %d want %d: %s", method, path, w.Code, want, w.Body)
		}
		return w
	}
	password := "initial synthetic password 1234"
	insertRecovery := func(raw string) {
		t.Helper()
		if _, err := db.Exec(ctx, `INSERT INTO phara_account_recovery(account_id,kind,token_hash,issued_at,expires_at) VALUES ($1,'password',$2,now(),now()+interval '1 hour')`, id, hash(raw)); err != nil {
			t.Fatal(err)
		}
	}
	completeReset := func(raw, password string, want int) {
		t.Helper()
		request("POST", "/api/auth/password-reset/complete", fmt.Sprintf(`{"token":%q,"password":%q,"confirmation":%q}`, raw, password, password), "", "", want)
	}
	login := func() string {
		t.Helper()
		w := request("POST", "/api/auth/login", fmt.Sprintf(`{"email":"recovery-security@example.test","password":%q}`, password), "", "", 200)
		for _, cookie := range w.Result().Cookies() {
			if cookie.Name == "phara_session" && cookie.Value != "" {
				return cookie.Value
			}
		}
		t.Fatal("fresh legitimate login did not issue a session")
		return ""
	}
	initial := token(201)
	insertRecovery(initial)
	completeReset(initial, password, 200)
	session := login()
	request("GET", "/api/auth/session", "", session, "", 200)
	verifier := token(202)
	challenge := base64.RawURLEncoding.EncodeToString(hash(verifier))
	redirect := "http://127.0.0.1:54321/callback"
	authorize := func() string {
		t.Helper()
		body := fmt.Sprintf(`{"redirectURI":%q,"challenge":%q,"state":%q}`, redirect, challenge, token(203))
		w := request("POST", "/api/auth/cli/authorize", body, session, "", 200)
		var v struct{ Redirect string }
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(v.Redirect)
		if err != nil {
			t.Fatal(err)
		}
		return u.Query().Get("code")
	}
	exchange := func(code string, want int) *httptest.ResponseRecorder {
		t.Helper()
		body := fmt.Sprintf(`{"redirectURI":%q,"code":%q,"verifier":%q}`, redirect, code, verifier)
		return request("POST", "/api/v1/auth/token", body, "", "", want)
	}
	issue := func() string {
		t.Helper()
		var credential struct{ Token string }
		if err := json.Unmarshal(exchange(authorize(), 200).Body.Bytes(), &credential); err != nil || credential.Token == "" {
			t.Fatal("credential issuance failed", err)
		}
		return credential.Token
	}
	credential := issue()
	pending := authorize()
	recovery := token(204)
	insertRecovery(recovery)
	challengeToken := token(205)
	if _, err := db.Exec(ctx, `INSERT INTO phara_login_challenges(token_hash,account_id,expires_at) VALUES($1,$2,now()+interval '1 hour')`, hash(challengeToken), id); err != nil {
		t.Fatal(err)
	}
	// Exercise the real platform outbox triggers in the same transaction.
	if _, err := db.Exec(ctx, `UPDATE phara_platform_config SET capture_enabled=true WHERE singleton`); err != nil {
		t.Fatal(err)
	}
	// Hold the disabling transaction open while both an authorization and a
	// PKCE exchange read their formerly valid credentials. PostgreSQL must
	// serialize them on the same account row, then reject both after commit.
	disabling, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer disabling.Rollback(ctx)
	if _, err = disabling.Exec(ctx, `UPDATE phara_accounts SET activated_at=NULL WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	results := make(chan int, 2)
	concurrent := func(path, body, cookie string) {
		r := httptest.NewRequestWithContext(ctx, http.MethodPost, origin+path, strings.NewReader(body))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: "phara_session", Value: cookie})
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		results <- w.Code
	}
	go concurrent("/api/auth/cli/authorize", fmt.Sprintf(`{"redirectURI":%q,"challenge":%q,"state":%q}`, redirect, challenge, token(207)), session)
	go concurrent("/api/v1/auth/token", fmt.Sprintf(`{"redirectURI":%q,"code":%q,"verifier":%q}`, redirect, pending, verifier), "")
	blocked := false
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		var waiting int
		if err = db.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND pid<>pg_backend_pid() AND wait_event_type='Lock' AND position('SELECT a.id FROM phara_accounts a WHERE a.id=' IN query)>0`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting == 2 {
			blocked = true
			break
		}
	}
	if !blocked {
		t.Fatal("both credential issuers must wait on the disabling account transaction")
	}
	if err = disabling.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		select {
		case status := <-results:
			if status != 401 {
				t.Fatal("concurrent credential issuance survived deactivation", status)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("concurrent credential issuance did not finish")
		}
	}
	request("GET", "/api/auth/session", "", session, "", 401)
	request("GET", "/api/v1/spaces/1/tasks", "", "", credential, 401)
	for _, kind := range []string{"identity.account.disabled", "identity.session.revoked"} {
		var events int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM phara_platform_outbox WHERE event_type=$1 AND payload->>'accountId'=$2::bigint::text`, kind, id).Scan(&events); err != nil || events != 1 {
			t.Fatal("missing transactional platform event", kind, events, err)
		}
	}
	if _, err := db.Exec(ctx, `UPDATE phara_platform_config SET capture_enabled=false WHERE singleton`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `UPDATE phara_accounts SET activated_at=now() WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	request("GET", "/api/auth/session", "", session, "", 401)
	request("GET", "/api/v1/spaces/1/tasks", "", "", credential, 401)
	exchange(pending, 401)
	completeReset(recovery, "must not win synthetic recovery", 400)
	var challengeCount int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM phara_login_challenges WHERE token_hash=$1`, hash(challengeToken)).Scan(&challengeCount); err != nil || challengeCount != 0 {
		t.Fatal("old login challenge survived", challengeCount, err)
	}
	fresh := login()
	if fresh == session {
		t.Fatal("session was reused")
	}
	session = fresh
	request("GET", "/api/auth/session", "", session, "", 200)
	credential = issue()
	pending = authorize()
	recovery = token(206)
	insertRecovery(recovery)
	completeReset(recovery, "new synthetic password 1234", 200)
	request("GET", "/api/auth/session", "", session, "", 401)
	exchange(pending, 401)
	request("GET", "/api/v1/spaces/1/tasks", "", "", credential, 401)
	var count int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM phara_cli_connections WHERE account_id=$1`, id).Scan(&count); err != nil || count != 0 {
		t.Fatal("recovery must revoke CLI connections", count, err)
	}
}

// Exercise the actual forward migration against a synthetic schema representing
// version 65, including old disabled credential rows and unaffected identities.
// This helper is called only at the end of the unique TestTaskCards schema.
func verifyDeactivationMigrationCleanup(t *testing.T, ctx context.Context, db *pgxpool.Pool) {
	t.Helper()
	var schema, database string
	if err := db.QueryRow(ctx, `SELECT current_schema(),current_database()`).Scan(&schema, &database); err != nil || !isTaskMigrationFixture(database, schema) {
		t.Fatal("expected isolated task fixture schema", err)
	}
	if _, err := db.Exec(ctx, `DROP TABLE phara_draft_voice_runtime_bindings; DROP TABLE phara_draft_voice_supervised_device_diagnostics; DROP TABLE phara_draft_voice_canary_owner_actions;
 DROP TRIGGER phara_rank_rail_revision ON phara_navigation_preferences; DROP FUNCTION phara_rank_rail_revision(); DROP FUNCTION phara_rank_rail_visible(text[]); ALTER TABLE phara_navigation_preferences DROP COLUMN tab_order,DROP COLUMN tabs_version;
 DROP TRIGGER phara_rank_tree_folder ON phara_folders; DROP TRIGGER phara_rank_tree_document ON phara_documents; DROP FUNCTION phara_rank_tree_sync(); DROP TABLE phara_tree_rank;
 DROP TRIGGER phara_rank_kanban_task ON phara_tasks; DROP TRIGGER phara_rank_kanban_status ON phara_task_statuses; DROP FUNCTION phara_rank_kanban_sync(); DROP FUNCTION phara_rank_kanban_status(); DROP TABLE phara_kanban_rank; DROP TABLE phara_kanban_rank_bucket;
 DROP TRIGGER phara_account_deactivation_revoke ON phara_accounts;
 DROP FUNCTION phara_account_deactivation_revoke(); DROP TABLE phara_account_profile_details; DELETE FROM phara_schema_migrations WHERE version IN (66,67,68,69)`); err != nil {
		t.Fatal(err)
	}
	if version, err := readSchemaVersion(ctx, db); err != nil || version != 65 {
		t.Fatal("fixture version", version, err)
	}
	seed := func(name string, active, service bool) int64 {
		t.Helper()
		var id int64
		if err := db.QueryRow(ctx, `INSERT INTO phara_accounts(email,activated_at) VALUES($1,CASE WHEN $2 THEN now() END) RETURNING id`, name+"@deactivation-migration.test", active).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if service {
			if _, err := db.Exec(ctx, `INSERT INTO phara_service_accounts(account_id,name) VALUES($1,$2)`, id, name); err != nil {
				t.Fatal(err)
			}
		}
		hash := sha256.Sum256([]byte(name))
		statements := []string{
			`INSERT INTO phara_web_sessions(account_id,token_hash,expires_at) VALUES($1,$2,now()+interval '1 hour')`,
			`INSERT INTO phara_login_challenges(account_id,token_hash,expires_at) VALUES($1,$2,now()+interval '1 hour')`,
			`INSERT INTO phara_cli_codes(account_id,code_hash,challenge,redirect_uri,expires_at) VALUES($1,$2,'fixture','http://127.0.0.1:12345/callback',now()+interval '1 hour')`,
			`INSERT INTO phara_account_recovery(account_id,kind,token_hash,issued_at,expires_at) VALUES($1,'password',$2,now(),now()+interval '1 hour')`,
		}
		if !service {
			statements = append(statements, `INSERT INTO phara_cli_connections(account_id,token_hash,expires_at) VALUES($1,$2,now()+interval '1 hour')`)
		} else {
			statements = append(statements, `INSERT INTO phara_cli_connections(account_id,token_hash) VALUES($1,$2)`)
		}
		for _, sql := range statements {
			if _, err := db.Exec(ctx, sql, id, hash[:]); err != nil {
				t.Fatal(err)
			}
		}
		return id
	}
	disabled := seed("disabled", false, false)
	active := seed("active", true, false)
	service := seed("service", false, true)
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if version, err := readSchemaVersion(ctx, db); err != nil || version != schemaVersion {
		t.Fatal("fixture upgrade version", version, err)
	}
	for _, table := range []string{"phara_web_sessions", "phara_login_challenges", "phara_cli_codes", "phara_cli_connections", "phara_account_recovery"} {
		for _, identity := range []struct {
			id   int64
			want int
		}{{disabled, 0}, {active, 1}, {service, 1}} {
			var count int
			if err := db.QueryRow(ctx, `SELECT count(*) FROM `+table+` WHERE account_id=$1`, identity.id).Scan(&count); err != nil || count != identity.want {
				t.Fatal("migration scope", table, identity.id, count, identity.want, err)
			}
		}
	}
	// Reactivate the cleaned identity; the migration must not resurrect old data.
	if _, err := db.Exec(ctx, `UPDATE phara_accounts SET activated_at=now() WHERE id=$1`, disabled); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM phara_cli_connections WHERE account_id=$1`, disabled).Scan(&count); err != nil || count != 0 {
		t.Fatal("reactivation restored obsolete CLI credentials", count, err)
	}
}
