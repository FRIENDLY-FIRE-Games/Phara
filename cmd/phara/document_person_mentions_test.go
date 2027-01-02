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

func TestDocumentPersonMentionsAPI(t *testing.T) {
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
	db, cleanupDB := newMigrationFixtureDB(t, ctx, admin, config, "document_people")
	defer cleanupDB()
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
	type detail struct {
		ID, Version, Generation, SyncRevision int64
		Draft                                 *struct {
			Revision int64
			Body     json.RawMessage
		}
		Published *struct{ Body json.RawMessage }
	}
	decode := func(data []byte) detail {
		var d detail
		if err := json.Unmarshal(data, &d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	manual := decode(request(2, "POST", "/api/spaces/1/documents", `{"title":"Identity doc","mode":"manual"}`, 201))
	path := fmt.Sprintf("/api/spaces/1/documents/%d", manual.ID)
	var result struct {
		Scope  string
		People map[string]auth.PersonRef
	}
	if err = json.Unmarshal(request(2, "GET", path+"/people", "", 200), &result); err != nil || result.Scope == "" {
		t.Fatalf("scope %+v %v", result, err)
	}
	scope := result.Scope
	body := func(id int, server string) string {
		return fmt.Sprintf(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"userMention","attrs":{"accountId":%d,"handleSnapshot":"reader","serverScope":"%s"}}]}]}`, id, server)
	}
	draft := func(id int, server string, base, rev int64) string {
		return fmt.Sprintf(`{"title":"Identity doc","body":%s,"baseVersion":%d,"revision":%d,"generation":1}`, body(id, server), base, rev)
	}
	request(2, "PUT", path+"/draft", draft(4, scope, 0, 1), 400)
	request(2, "PUT", path+"/draft", draft(3, "11111111-2222-3333-4444-555555555555", 0, 1), 400)
	request(2, "PUT", path+"/draft", strings.Replace(draft(3, scope, 0, 1), `"handleSnapshot":"reader"`, `"handleSnapshot":"forged"`, 1), 400)
	request(2, "PUT", path+"/draft", draft(3, scope, 0, 1), 200)
	send(2, "PUT", path+"/draft", draft(3, scope, 0, 2), "application/json", false, 409)
	request(3, "GET", path, "", 404)
	request(4, "GET", path+"/people", "", 404)
	inbox := func(actor int) []struct {
		Source     string
		ID         int64
		DocumentID int64
		ReadAt     *time.Time
	} {
		var x struct {
			Notifications []struct {
				Source     string
				ID         int64
				DocumentID int64
				ReadAt     *time.Time
			}
		}
		if err := json.Unmarshal(request(actor, "GET", "/api/content-notifications", "", 200), &x); err != nil {
			t.Fatal(err)
		}
		return x.Notifications
	}
	if len(inbox(3)) != 0 {
		t.Fatal("private draft emitted a notification")
	}
	request(3, "PUT", "/api/auth/profile", `{"handle":"reader.temporary","displayName":"Temporary Reader","version":1}`, 200)
	p := decode(request(2, "POST", path+"/publish", `{"revision":2,"baseVersion":0,"generation":1}`, 200))
	if p.Version != 1 {
		t.Fatalf("version %d", p.Version)
	}
	notes := inbox(3)
	if len(notes) != 1 || notes[0].Source != "document" || notes[0].DocumentID != manual.ID {
		t.Fatalf("publication inbox %+v", notes)
	}
	conditionalInbox:=func(actor int,query,tag string,status int)*httptest.ResponseRecorder{
		t.Helper()
		r:=httptest.NewRequestWithContext(ctx,http.MethodGet,origin+"/api/content-notifications"+query,nil)
		r.Header.Set("X-Phara-Personal-Page-Cache","1")
		r.Header.Set("If-None-Match",tag)
		if actor>0 {r.AddCookie(&http.Cookie{Name:"phara_session",Value:tokens[actor-1]})}
		w:=httptest.NewRecorder();mux.ServeHTTP(w,r)
		if w.Code!=status {t.Fatalf("conditional inbox actor %d: %d want %d",actor,w.Code,status)}
		return w
	}
	inboxTag:=conditionalInbox(3,"","",200).Header().Get("ETag")
	if inboxTag==""||conditionalInbox(3,"",inboxTag,304).Body.Len()!=0||conditionalInbox(4,"",inboxTag,200).Header().Get("ETag")==inboxTag||conditionalInbox(0,"",inboxTag,401).Header().Get("ETag")!="" {t.Fatal("conditional inbox identity mismatch")}
	unreadTag:=conditionalInbox(3,"?unread=1",inboxTag,200).Header().Get("ETag")
	if unreadTag==""||unreadTag==inboxTag||conditionalInbox(3,"?unread=1",unreadTag,304).Body.Len()!=0||conditionalInbox(3,"?summary=1",inboxTag,200).Header().Get("ETag")!="" {t.Fatal("unread filter and summary validator scope")}
	n := notes[0]
	request(4, "PUT", fmt.Sprintf("/api/content-notifications/document/%d/read", n.ID), "", 404)
	result.People = nil
	if err = json.Unmarshal(request(3, "GET", path+"/people?ids=3,4", "", 200), &result); err != nil || len(result.People) != 1 || result.People["3"].ID != 3 {
		t.Fatalf("invalid scoped resolution %+v %v", result, err)
	}
	request(3, "PUT", "/api/auth/profile", `{"handle":"renamed.reader","displayName":"Renamed Reader","version":2}`, 200)
	result.People = nil
	if err = json.Unmarshal(request(2, "GET", path+"/people?ids=3", "", 200), &result); err != nil || result.People["3"].DisplayName != "Renamed Reader" {
		t.Fatalf("rename not reflected %+v %v", result, err)
	}
	unchanged := decode(request(2, "GET", path, "", 200))
	if unchanged.Version != 1 || !strings.Contains(string(unchanged.Published.Body), `"reader"`) {
		t.Fatal("rename changed publication")
	}
	request(3, "PUT", "/api/content-notifications/read-all", "", 200)
	if conditionalInbox(3,"",inboxTag,200).Header().Get("ETag")==inboxTag||conditionalInbox(3,"?unread=1",unreadTag,200).Header().Get("ETag")==unreadTag {t.Fatal("read mutation kept stale inbox validator")}
	if inbox(3)[0].ReadAt == nil {
		t.Fatal("mark all did not include documents")
	}
	shared := decode(request(2, "POST", "/api/spaces/1/documents", `{"title":"Identity shared","mode":"collaborative"}`, 201))
	sharedPath := fmt.Sprintf("/api/spaces/1/documents/%d", shared.ID)
	syncPath := sharedPath + "/sync?client=aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee&generation=1"
	var checkpoint struct {
		Update   []byte
		Revision int64
	}
	if err = json.Unmarshal(request(2, "GET", syncPath, "", 200), &checkpoint); err != nil {
		t.Fatal(err)
	}
	// The replay cursor is not an admission bypass. Fill the per-account
	// active session budget, reject a fresh UUID, and keep the original usable.
	for i := 1; i <= 31; i++ {
		request(2, "GET", fmt.Sprintf("%s/sync?client=aaaaaaaa-bbbb-cccc-dddd-%012d&generation=1&after=1", sharedPath, i), "", 200)
	}
	extra := sharedPath + "/sync?client=aaaaaaaa-bbbb-cccc-dddd-000000000032&generation=1&after=1"
	request(2, "GET", extra, "", 429)
	request(2, "GET", syncPath, "", 200)
	request(2, "DELETE", sharedPath+"/sync?client=aaaaaaaa-bbbb-cccc-dddd-000000000001&generation=1", "", 204)
	request(2, "GET", extra, "", 200)

	saveShared := func(next string) {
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
		response := send(2, "POST", syncPath, string(update), "application/octet-stream", true, 200)
		if err = json.Unmarshal(response, &checkpoint); err != nil {
			t.Fatal(err)
		}
	}
	sharedBody := strings.Replace(body(3, scope), `"handleSnapshot":"reader"`, `"handleSnapshot":"renamed.reader"`, 1)
	saveShared(sharedBody)
	if len(inbox(3)) != 2 {
		t.Fatal("collaborative mention not delivered")
	}
	saveShared(strings.Replace(sharedBody, `"content":[{"type":"userMention"`, `"content":[{"type":"text","text":"Hello"},{"type":"userMention"`, 1))
	if len(inbox(3)) != 2 {
		t.Fatal("coalesced checkpoint duplicated mention")
	}
	visibleTag:=conditionalInbox(3,"","",200).Header().Get("ETag")
	if _, err = db.Exec(ctx, `DELETE FROM phara_team_members WHERE team_id=2 AND account_id=3`); err != nil {
		t.Fatal(err)
	}
	if visibleTag==""||conditionalInbox(3,"",visibleTag,200).Header().Get("ETag")==visibleTag {t.Fatal("revoked visible item retained stale validator")}
	if len(inbox(3)) != 0 {
		t.Fatal("revoked membership still exposes notifications")
	}
	request(3, "PUT", fmt.Sprintf("/api/content-notifications/document/%d/read", n.ID), "", 404)
	result.People = nil
	if err = json.Unmarshal(request(2, "GET", path+"/people?ids=3", "", 200), &result); err != nil || len(result.People) != 0 {
		t.Fatalf("revoked person resolved %+v", result)
	}
	// Existing historical ID survives edits after access loss; a brand-new source rejects it.
	request(2, "PUT", path+"/draft", draft(3, scope, 1, 0), 200)
	request(2, "POST", path+"/publish", `{"revision":1,"baseVersion":1,"generation":1}`, 200)
	var count int
	if err = db.QueryRow(ctx, `SELECT count(*) FROM phara_document_person_notifications WHERE document_id=$1`, manual.ID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("historical edit duplicated notification %d %v", count, err)
	}
}
