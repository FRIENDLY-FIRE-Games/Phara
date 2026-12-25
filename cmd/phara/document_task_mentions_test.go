package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/antst/go-yjs/crdt"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/auth"
	"phara/internal/collaboration"
)

func TestDocumentTaskMentionsAPI(t *testing.T) {
	dsn := os.Getenv("PHARA_TEST_TASKS_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires isolated local PostgreSQL")
	}
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if config.ConnConfig.Host != "127.0.0.1" || config.ConnConfig.Database != "phara_tasks_fixture" {
		t.Fatal("expected isolated local PostgreSQL")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	admin, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := fmt.Sprintf("document_tasks_%d", time.Now().UnixNano())
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if _, err := admin.Exec(cleanup, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	}()
	fixture := config.Copy()
	fixture.ConnConfig.RuntimeParams["search_path"] = schema
	db, err := pgxpool.NewWithConfig(ctx, fixture)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `INSERT INTO phara_accounts(email,activated_at,totp_secret) VALUES('owner@example.test',now(),''),('editor@example.test',now(),''),('reader@example.test',now(),''),('outsider@example.test',now(),'');
        INSERT INTO phara_spaces(name,owner_id) VALUES('Docs',1);
        INSERT INTO phara_teams(name) VALUES('Editors'),('Readers');
        INSERT INTO phara_team_members(team_id,account_id) VALUES(1,1),(1,2),(2,3);
        INSERT INTO phara_space_domains(space_id,domain) VALUES(1,'example.test');
        INSERT INTO phara_space_teams(space_id,team_id,role) VALUES(1,1,'editor'),(1,2,'reader')`); err != nil {
		t.Fatal(err)
	}
	const origin = "http://127.0.0.1:8080"
	tokens := make([]string, 4)
	for i := range tokens {
		raw := make([]byte, 32)
		raw[0] = byte(i + 1)
		tokens[i] = base64.RawURLEncoding.EncodeToString(raw)
		hash := sha256.Sum256([]byte(tokens[i]))
		if _, err = db.Exec(ctx, `INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES($1,$2,now()+interval '1 hour',$3)`, hash[:], i+1, i == 0); err != nil {
			t.Fatal(err)
		}
	}
	app, err := auth.New(db, origin, base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	app.Register(mux)
	send := func(actor int, method, path, body, media string, capable bool, status int) []byte {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, method, origin+path, strings.NewReader(body))
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", media)
		if capable {
			req.Header.Set("X-Phara-Document-People", "1")
			req.Header.Set("X-Phara-Document-Tasks", "1")
		}
		req.AddCookie(&http.Cookie{Name: "phara_session", Value: tokens[actor-1]})
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s %s actor %d: %d want %d: %s", method, path, actor, rec.Code, status, rec.Body.String())
		}
		return rec.Body.Bytes()
	}
	request := func(actor int, method, path, body string, status int) []byte {
		return send(actor, method, path, body, "application/json", true, status)
	}
	// The target project is accessible to editors but not source readers. The
	// outsider can neither resolve via the source project nor search it.
	if _, err = db.Exec(ctx, `INSERT INTO phara_spaces(name,owner_id) VALUES('Target',1);
        INSERT INTO phara_space_domains(space_id,domain) VALUES(2,'example.test');
        INSERT INTO phara_space_teams(space_id,team_id,role) VALUES(2,1,'editor')`); err != nil {
		t.Fatal(err)
	}
	request(1, "PUT", "/api/spaces/1/tasks/settings", `{"code":"SRC"}`, 200)
	request(1, "PUT", "/api/spaces/2/tasks/settings", `{"code":"DEST"}`, 200)
	type target struct {
		ID, SpaceID   int64
		Number, Title string
	}
	var local, remote target
	if err = json.Unmarshal(request(2, "POST", "/api/spaces/1/tasks", `{"title":"Duplicate title"}`, 201), &local); err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(request(2, "POST", "/api/spaces/2/tasks", `{"title":"Duplicate title"}`, 201), &remote); err != nil {
		t.Fatal(err)
	}
	type lookup struct {
		Scope string
		Tasks []target
	}
	route := "/api/spaces/1/rich-task-targets"
	lookupResult := func(actor int, query string, status int) lookup {
		t.Helper()
		var x lookup
		if err := json.Unmarshal(request(actor, "GET", route+query, "", status), &x); err != nil {
			t.Fatal(err)
		}
		return x
	}
	x := lookupResult(2, "?q=duplicate", 200)
	if len(x.Tasks) != 2 || x.Scope == "" {
		t.Fatalf("duplicate search %+v", x)
	}
	scope := x.Scope
	x = lookupResult(2, "?q="+strings.ToLower(remote.Number), 200)
	if len(x.Tasks) != 1 || x.Tasks[0].ID != remote.ID || x.Tasks[0].SpaceID != 2 {
		t.Fatalf("exact key %+v", x)
	}
	lookupResult(3, "?q=duplicate", 403)
	lookupResult(4, "?ids=1", 404)
	ids := fmt.Sprintf("?ids=%d,%d", local.ID, remote.ID)
	x = lookupResult(3, ids, 200)
	if len(x.Tasks) != 1 || x.Tasks[0].ID != local.ID {
		t.Fatalf("reader sees inaccessible target %+v", x)
	}
	lookupResult(2, "?ids=0", 400)
	lookupResult(2, "?q=x&ids=1", 400)
	if len(lookupResult(2, "?ids=", 200).Tasks) != 0 {
		t.Fatal("blank ID resolution not empty")
	}
	type detail struct {
		ID, Version, Generation int64
		Draft                   *struct {
			Revision int64
			Body     json.RawMessage
		}
		Published *struct{ Body json.RawMessage }
	}
	decode := func(data []byte) detail {
		t.Helper()
		var d detail
		if err := json.Unmarshal(data, &d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	create := func(title string) string {
		d := decode(request(2, "POST", "/api/spaces/1/documents", fmt.Sprintf(`{"title":%q,"mode":"manual"}`, title), 201))
		return fmt.Sprintf("/api/spaces/1/documents/%d", d.ID)
	}
	atom := func(id, space int64, key, server string) string {
		return fmt.Sprintf(`{"type":"taskMention","attrs":{"taskId":%d,"spaceId":%d,"keySnapshot":%q,"serverScope":%q}}`, id, space, key, server)
	}
	body := func(atom string) string {
		return `{"type":"doc","content":[{"type":"paragraph","content":[` + atom + `]}]}`
	}
	draft := func(body string, base, rev int64) string {
		return fmt.Sprintf(`{"title":"Linked task","body":%s,"baseVersion":%d,"revision":%d,"generation":1}`, body, base, rev)
	}
	linked := body(atom(remote.ID, 2, remote.Number, scope))
	path := create("Linked task")
	request(2, "PUT", path+"/draft", draft(body(atom(remote.ID, 1, remote.Number, scope)), 0, 1), 400)
	request(2, "PUT", path+"/draft", draft(body(atom(remote.ID, 2, "DEST-999", scope)), 0, 1), 400)
	request(2, "PUT", path+"/draft", draft(body(atom(remote.ID, 2, remote.Number, "11111111-2222-3333-4444-555555555555")), 0, 1), 400)
	request(2, "PUT", path+"/draft", draft(linked, 0, 1), 200)
	// A prior client can render neither the atom nor its target and must not
	// overwrite it as plain text in a draft.
	send(2, "PUT", path+"/draft", draft(`{"type":"doc","content":[{"type":"paragraph"}]}`, 0, 2), "application/json", false, 409)
	published := decode(request(2, "POST", path+"/publish", `{"baseVersion":0,"revision":2,"generation":1}`, 200))
	if published.Version != 1 || !strings.Contains(string(published.Published.Body), `"taskMention"`) {
		t.Fatal("publication lost atom")
	}
	shared := decode(request(2, "POST", "/api/spaces/1/documents", `{"title":"Shared task link","mode":"collaborative"}`, 201))
	sharedPath := fmt.Sprintf("/api/spaces/1/documents/%d", shared.ID)
	syncPath := sharedPath + "/sync?client=aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee&generation=1"
	var checkpoint struct {
		Update   []byte
		Revision int64
	}
	if err = json.Unmarshal(request(2, "GET", syncPath, "", 200), &checkpoint); err != nil {
		t.Fatal(err)
	}
	sharedEdit := func(next string, capable bool, status int) {
		t.Helper()
		doc, err := collaboration.Open(checkpoint.Update)
		if err != nil {
			t.Fatal(err)
		}
		defer doc.Destroy()
		if err = collaboration.EditBody(doc, json.RawMessage(next)); err != nil {
			t.Fatal(err)
		}
		update, err := crdt.EncodeStateAsUpdate(doc, nil)
		if err != nil {
			t.Fatal(err)
		}
		response := send(2, "POST", syncPath, string(update), "application/octet-stream", capable, status)
		if status == 200 {
			if err = json.Unmarshal(response, &checkpoint); err != nil {
				t.Fatal(err)
			}
		}
	}
	sharedEdit(linked, true, 200)
	sharedEdit(`{"type":"doc","content":[{"type":"paragraph"}]}`, false, 409)
	readShared := decode(request(3, "GET", sharedPath, "", 200))
	if !strings.Contains(string(readShared.Published.Body), `"taskMention"`) {
		t.Fatal("collaborative update lost atom")
	}
	// CLI Markdown export is a lossless phara-node block. A new CLI can
	// round-trip it, while an older CLI cannot strip it accidentally.
	rawCLI := make([]byte, 32)
	rawCLI[0] = 91
	cliToken := base64.RawURLEncoding.EncodeToString(rawCLI)
	hashCLI := sha256.Sum256([]byte(cliToken))
	if _, err = db.Exec(ctx, `INSERT INTO phara_cli_connections(account_id,token_hash,expires_at) VALUES(2,$1,now()+interval '1 hour')`, hashCLI[:]); err != nil {
		t.Fatal(err)
	}
	cliPath := fmt.Sprintf("/api/v1/documents/%d/markdown", shared.ID)
	cliReq := func(method, body, version string, capable bool, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, method, origin+cliPath, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+cliToken)
		req.Header.Set("Content-Type", "text/markdown")
		if version != "" {
			req.Header.Set("If-Match", version)
		}
		if capable {
			req.Header.Set("X-Phara-Document-Tasks", "1")
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("CLI %s status=%d want %d %s", method, rec.Code, status, rec.Body.String())
		}
		return rec
	}
	result := cliReq("GET", "", "", false, 200)
	var exported struct{ Markdown string }
	if err = json.Unmarshal(result.Body.Bytes(), &exported); err != nil || !strings.Contains(exported.Markdown, "phara-node") {
		t.Fatal("CLI export lost task mention")
	}
	cliReq("PUT", "plain text", result.Header().Get("ETag"), false, 409)
	cliReq("PUT", exported.Markdown+"\n\nAdded text\n", result.Header().Get("ETag"), true, 200)
	if !strings.Contains(string(decode(request(3, "GET", sharedPath, "", 200)).Published.Body), `"taskMention"`) {
		t.Fatal("CLI update lost task ref")
	}
	// Renaming title changes live resolution, not the document snapshot.
	if _, err = db.Exec(ctx, "UPDATE phara_tasks SET title='Renamed' WHERE id=$1", remote.ID); err != nil {
		t.Fatal(err)
	}
	x = lookupResult(2, ids, 200)
	found := false
	for _, task := range x.Tasks {
		if task.ID == remote.ID {
			found = task.Title == "Renamed"
		}
	}
	if !found {
		t.Fatal("title resolution did not update")
	}
	pending := create("Pending task")
	request(2, "PUT", pending+"/draft", draft(linked, 0, 1), 200)
	request(1, "DELETE", "/api/spaces/2/teams/1", "", 200)
	x = lookupResult(2, ids, 200)
	if len(x.Tasks) != 1 || x.Tasks[0].ID != local.ID {
		t.Fatalf("revoked target leaks %+v", x)
	}
	// A draft preserves a validated snapshot while editing, but publication
	// must recheck the access of a new target. The original published binding
	// remains editable, even though its current title cannot be resolved.
	request(2, "PUT", pending+"/draft", draft(linked, 0, 2), 200)
	request(2, "POST", pending+"/publish", `{"baseVersion":0,"revision":3,"generation":1}`, 400)
	request(2, "PUT", path+"/draft", draft(linked, 1, 0), 200)
	request(2, "POST", path+"/publish", `{"baseVersion":1,"revision":1,"generation":1}`, 200)
	newDoc := create("New unauthorized reference")
	request(2, "PUT", newDoc+"/draft", draft(linked, 0, 1), 400)
	var count int
	if err = db.QueryRow(ctx, "SELECT count(*) FROM phara_document_person_notifications").Scan(&count); err != nil || count != 0 {
		t.Fatalf("task ref triggered person notification %d %v", count, err)
	}
}
