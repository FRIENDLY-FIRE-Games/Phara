package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/platform"
)

const restorationOrigin = "https://fixture.invalid:8443"

func fixtureSelection(view string, space int64) workspaceRestorationSelection {
	return workspaceRestorationSelection{profileID: "00000000-0000-4000-8000-000000000001", tabID: "00000000-0000-4000-8000-000000000002", view: view, spaceID: space}
}
func restorationRequest(account int64, token string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, restorationOrigin+"/api/auth/workspace-restoration-proof", nil)
	r.Header.Set("Origin", restorationOrigin)
	r.Header.Set("X-Phara-Account", strconv.FormatInt(account, 10))
	r.AddCookie(&http.Cookie{Name: "__Host-phara_session", Value: token})
	return r
}

func TestWorkspaceRestorationRequestBoundary(t *testing.T) {
	s := &Service{secure: true, origin: restorationOrigin}
	token := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	v := fixtureSelection("overview", 1)
	if id, value, err := s.restorationRequestIdentity(restorationRequest(7, token), v); err != nil || id != 7 || value != token {
		t.Fatal("valid request shape rejected")
	}
	for name, change := range map[string]func(*http.Request){
		"missing-origin": func(r *http.Request) { r.Header.Del("Origin") }, "wrong-port": func(r *http.Request) { r.Header.Set("Origin", "https://fixture.invalid:8444") }, "duplicate-origin": func(r *http.Request) { r.Header.Add("Origin", restorationOrigin) }, "wrong-method": func(r *http.Request) { r.Method = http.MethodGet }, "missing-account": func(r *http.Request) { r.Header.Del("X-Phara-Account") }, "duplicate-account": func(r *http.Request) { r.Header.Add("X-Phara-Account", "7") }, "noncanonical-account": func(r *http.Request) { r.Header.Set("X-Phara-Account", "07") }, "too-large-account": func(r *http.Request) { r.Header.Set("X-Phara-Account", "9007199254740992") }, "bearer-mixed": func(r *http.Request) { r.Header.Set("Authorization", "Bearer fixture") }, "wrong-cookie": func(r *http.Request) { r.Header.Set("Cookie", "phara_session="+token) }, "duplicate-cookie": func(r *http.Request) { r.AddCookie(&http.Cookie{Name: "__Host-phara_session", Value: token}) }, "invalid-cookie": func(r *http.Request) { r.Header.Set("Cookie", "__Host-phara_session="+strings.Repeat("!", 43)) },
	} {
		t.Run(name, func(t *testing.T) {
			r := restorationRequest(7, token)
			change(r)
			if _, _, err := s.restorationRequestIdentity(r, v); !errors.Is(err, errRestorationDenied) {
				t.Fatal("invalid boundary accepted")
			}
		})
	}
	for _, bad := range []workspaceRestorationSelection{fixtureSelection("launcher", 1), fixtureSelection("system-console", 1), fixtureSelection("settings", 1), fixtureSelection("overview", 0), {profileID: v.profileID, tabID: v.tabID, view: "overview", spaceID: 1, documentID: 1}, {profileID: v.profileID, tabID: v.tabID, view: "documents", spaceID: 1, documentID: 1, folderID: 1}, {profileID: "legacy", tabID: v.tabID, view: "overview", spaceID: 1}, {profileID: v.profileID, tabID: v.tabID, view: "tasks", spaceID: restorationMaxSafeInteger + 1}} {
		if _, _, err := s.restorationRequestIdentity(restorationRequest(7, token), bad); !errors.Is(err, errRestorationDenied) {
			t.Fatal("invalid selection accepted")
		}
	}
	s.secure = false
	if _, _, err := s.restorationRequestIdentity(restorationRequest(7, token), v); !errors.Is(err, errRestorationDenied) {
		t.Fatal("insecure transport accepted")
	}
}

func TestWorkspaceRestorationDerivedBindingIsNonsecretScopedAndNoPublicRoute(t *testing.T) {
	scope := "00000000-0000-4000-8000-000000000003"
	profile := fixtureSelection("overview", 1).profileID
	raw := "c6191f70-6b16-4158-a596-eac714d52788"
	first, err := restorationSessionBinding(restorationOrigin, scope, profile, raw, 7, 3)
	if err != nil || !platform.ValidID(first) || first == raw {
		t.Fatal("invalid derived binding")
	}
	same, err := restorationSessionBinding(restorationOrigin, scope, profile, raw, 7, 3)
	if err != nil || same != first {
		t.Fatal("binding unstable")
	}
	for _, variant := range []struct {
		origin, scope, profile, session string
		account, epoch                  int64
	}{{restorationOrigin, scope, profile, raw, 8, 3}, {restorationOrigin, scope, profile, raw, 7, 4}, {"https://fixture.invalid:8444", scope, profile, raw, 7, 3}, {restorationOrigin, "00000000-0000-4000-8000-000000000004", profile, raw, 7, 3}, {restorationOrigin, scope, "00000000-0000-4000-8000-000000000005", raw, 7, 3}, {restorationOrigin, scope, profile, "e82c7292-d5d0-44dd-878d-62789d7aac2b", 7, 3}} {
		alias, e := restorationSessionBinding(variant.origin, variant.scope, variant.profile, variant.session, variant.account, variant.epoch)
		if e != nil || alias == first {
			t.Fatal("cross-scope binding collision")
		}
	}
	if _, err = restorationSessionBinding(restorationOrigin, scope, profile, "00000000-0000-1000-8000-000000000001", 7, 3); err == nil {
		t.Fatal("non-random UUID accepted")
	}
	rawJSON, err := json.Marshal(workspaceRestorationAdmission{serverScope: scope, sessionBinding: first, accountID: 7, sessionEpoch: 3})
	if err != nil || string(rawJSON) != "{}" {
		t.Fatal("internal admission serialized")
	}
	mux := http.NewServeMux()
	s := &Service{secure: true, origin: restorationOrigin}
	s.Register(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, restorationRequest(7, strings.Repeat("A", 43)))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unexpected public proof route status %d", rec.Code)
	}
}

func TestWorkspaceRestorationAdmissionFixture(t *testing.T) {
	dsn := os.Getenv("PHARA_TEST_RESTORATION_DATABASE_URL")
	if os.Getenv("PHARA_TEST_RESTORATION_FIXTURE") != "1" || dsn == "" {
		t.Skip("requires explicitly isolated migrated synthetic restoration fixture")
	}
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil || config.ConnConfig.Host != "127.0.0.1" || config.ConnConfig.Database != "phara_restoration_fixture" || config.ConnConfig.Port == 5432 {
		t.Fatal("expected dedicated non-default loopback fixture")
	}
	config.MaxConns = 2
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	db, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var database string
	var loopback bool
	var count int64
	var schema int
	if err = db.QueryRow(ctx, `SELECT current_database(),inet_server_addr()=inet '127.0.0.1',(SELECT count(*) FROM phara_accounts),(SELECT max(version) FROM phara_schema_migrations)`).Scan(&database, &loopback, &count, &schema); err != nil || database != "phara_restoration_fixture" || !loopback || count != 0 || schema < 66 {
		t.Fatal("fixture must be fresh, empty and migrated")
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := db.Exec(ctx, sql, args...); e != nil {
			t.Fatalf("synthetic fixture setup failed: %v", e)
		}
	}
	exec(`INSERT INTO phara_accounts(email,is_first_admin,activated_at,totp_secret) VALUES
      ('admin@example.test',true,now(),''),('owner@example.test',false,now(),''),('reader@example.test',false,now(),''),('editor@example.test',false,now(),''),('outside@example.test',false,now(),''),('robot@service.phara.invalid',false,now(),'');
      INSERT INTO phara_teams(name) VALUES('Readers'),('Editors'),('Other');
      INSERT INTO phara_team_members(team_id,account_id) VALUES(1,3),(2,4),(3,5);
      INSERT INTO phara_spaces(name,owner_id) VALUES('One',2),('Two',2);
      INSERT INTO phara_space_domains(space_id,domain) VALUES(1,'example.test'),(2,'example.test');
      INSERT INTO phara_space_teams(space_id,team_id,role) VALUES(1,1,'reader'),(1,2,'editor'),(2,3,'editor');
      INSERT INTO phara_service_accounts(account_id,name) VALUES(6,'fixture robot');
      INSERT INTO phara_service_space_grants(space_id,account_id,role) VALUES(1,6,'editor');
      INSERT INTO phara_folders(space_id,name) VALUES(1,'One folder'),(2,'Two folder');
      INSERT INTO phara_documents(space_id,version) VALUES(1,1),(1,0),(1,0),(2,1);
      INSERT INTO phara_document_versions(document_id,version,title,body,author_id) VALUES
       (1,1,'fixture publication','{"type":"doc","content":[{"type":"paragraph"}]}',4),(4,1,'other publication','{"type":"doc","content":[{"type":"paragraph"}]}',5);
      INSERT INTO phara_document_drafts(document_id,author_id,base_version,revision,title,body) VALUES
       (2,4,0,1,'own draft','{"type":"doc","content":[{"type":"paragraph"}]}'),(3,2,0,1,'other draft','{"type":"doc","content":[{"type":"paragraph"}]}');
      INSERT INTO phara_task_spaces(space_id,code) VALUES(1,'ONE'),(2,'TWO');
      INSERT INTO phara_task_statuses(space_id,name,position,is_start) VALUES(1,'Todo',1,true),(2,'Todo',1,true);
      INSERT INTO phara_tasks(space_id,number,status_id,title,author_id) VALUES(1,1,1,'fixture task',4),(2,1,2,'other task',5);`)
	cookies := make([]string, 7)
	expiry := time.Now().UTC().Add(time.Hour).Truncate(time.Microsecond)
	for id := 1; id <= 6; id++ {
		token, hash := newToken()
		cookies[id] = token
		exec(`INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES($1,$2,$3,$4)`, hash, id, expiry, id <= 2)
	}
	s := &Service{db: db, origin: restorationOrigin, secure: true, now: time.Now}
	admit := func(account int64, v workspaceRestorationSelection) workspaceRestorationAdmission {
		t.Helper()
		got, e := s.inspectWorkspaceRestoration(restorationRequest(account, cookies[account]), v)
		if e != nil {
			t.Fatalf("expected live admission for %s: %v", v.view, e)
		}
		return got
	}
	deny := func(account int64, v workspaceRestorationSelection) {
		t.Helper()
		got, e := s.inspectWorkspaceRestoration(restorationRequest(account, cookies[account]), v)
		if !errors.Is(e, errRestorationDenied) || got != (workspaceRestorationAdmission{}) {
			t.Fatal("denied selection released evidence")
		}
	}
	var before, after int64
	if err = db.QueryRow(ctx, `SELECT count(*) FROM phara_audit_events`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	overview := fixtureSelection("overview", 1)
	reader := admit(3, overview)
	editor := admit(4, overview)
	var scope, rawSession string
	var epoch int64
	var dbExpiry time.Time
	if err = db.QueryRow(ctx, `SELECT c.server_scope::text,w.platform_session_id::text,w.platform_session_epoch,w.expires_at FROM phara_platform_config c CROSS JOIN phara_web_sessions w WHERE c.singleton AND w.account_id=4`).Scan(&scope, &rawSession, &epoch, &dbExpiry); err != nil {
		t.Fatal(err)
	}
	expected, e := restorationSessionBinding(restorationOrigin, scope, overview.profileID, rawSession, 4, epoch)
	if e != nil || editor.serverScope != scope || editor.sessionBinding != expected || editor.sessionBinding == rawSession || editor.sessionEpoch != epoch || editor.accountID != 4 || !editor.sessionExpiresAt.Equal(dbExpiry) || reader.sessionBinding == editor.sessionBinding {
		t.Fatal("actual session/instance evidence mismatch")
	}
	for _, id := range []int64{1, 2, 5, 6} {
		deny(id, overview)
	} // admin/owner without role, outsider, service grant with browser cookie
	wrong := restorationRequest(3, cookies[4])
	if _, e = s.inspectWorkspaceRestoration(wrong, overview); !errors.Is(e, errRestorationDenied) {
		t.Fatal("forged account header admitted")
	}
	docs := fixtureSelection("documents", 1)
	docs.documentID = 1
	admit(3, docs)
	docs.documentID = 2
	admit(4, docs)
	deny(3, docs)
	docs.documentID = 3
	deny(4, docs)
	docs.documentID = 4
	deny(4, docs)
	docs.documentID = 0
	docs.folderID = 1
	admit(3, docs)
	docs.folderID = 2
	deny(4, docs)
	tasks := fixtureSelection("tasks", 1)
	admit(3, tasks)
	tasks.taskID = 1
	admit(3, tasks)
	tasks.taskID = 2
	deny(4, tasks)
	s.tasksDisabled = true
	deny(4, fixtureSelection("tasks", 1))
	s.tasksDisabled = false
	if err = db.QueryRow(ctx, `SELECT count(*) FROM phara_audit_events`).Scan(&after); err != nil || before != after {
		t.Fatal("read-only admission wrote audit data")
	}
	// Real ACL changes are visible now, but rejoin has no complete durable ACL
	// generation in this schema. The helper deliberately issues no full proof.
	exec(`DELETE FROM phara_space_teams WHERE space_id=1 AND team_id=2`)
	deny(4, overview)
	exec(`INSERT INTO phara_space_teams(space_id,team_id,role) VALUES(1,2,'editor')`)
	rejoined := admit(4, overview)
	if rejoined.sessionBinding != editor.sessionBinding || rejoined.sessionEpoch != editor.sessionEpoch {
		t.Fatal("session evidence unexpectedly relabeled as ACL generation")
	}
	exec(`DELETE FROM phara_space_domains WHERE space_id=1 AND domain='example.test'`)
	deny(4, overview)
	exec(`INSERT INTO phara_space_domains(space_id,domain) VALUES(1,'example.test')`)
	exec(`UPDATE phara_space_teams SET role='reader' WHERE space_id=1 AND team_id=2`)
	own := fixtureSelection("documents", 1)
	own.documentID = 2
	deny(4, own)
	exec(`UPDATE phara_space_teams SET role='editor' WHERE space_id=1 AND team_id=2`)
	admit(4, own)
	// Actual session epoch trigger on expiration mutation changes the binding;
	// disabled/re-enabled human and expired session never regain old access.
	exec(`UPDATE phara_web_sessions SET expires_at=expires_at+interval '1 minute' WHERE account_id=4`)
	renewed := admit(4, overview)
	if renewed.sessionEpoch != editor.sessionEpoch+1 || renewed.sessionBinding == editor.sessionBinding || !renewed.sessionExpiresAt.After(editor.sessionExpiresAt) {
		t.Fatal("real session epoch trigger not reflected")
	}
	exec(`UPDATE phara_accounts SET activated_at=NULL WHERE id=4`)
	deny(4, overview)
	exec(`UPDATE phara_accounts SET activated_at=now() WHERE id=4`)
	deny(4, overview)
	exec(`UPDATE phara_web_sessions SET expires_at=now()-interval '1 second' WHERE account_id=3`)
	deny(3, overview)
}
