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

	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/auth"
)

// One exact actual registered HTTP endpoint test. Uses only FixedWorkspace
// marker-bound fresh synthetic DB, not an ordinary installation.
func TestPublishedDocumentConditionalActualPG(t *testing.T) {
	dsn := os.Getenv("PHARA_TEST_TASKS_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires disposable marked PostgreSQL fixture")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil || cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.Database != "phara_tasks_fixture" {
		t.Fatal("wrong fixture database")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	admin, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	db, cleanup := newMigrationFixtureDB(t, ctx, admin, cfg.Copy(), "conditional_published_document")
	defer cleanup()
	if err = migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `INSERT INTO phara_accounts(email,activated_at,totp_secret)
        VALUES ('owner@example.test',now(),''),('editor@example.test',now(),''),('reader@example.test',now(),''),('outsider@example.test',now(),'');
        INSERT INTO phara_spaces(name,owner_id) VALUES ('Operations',1);
        INSERT INTO phara_teams(name) VALUES ('Editors'),('Readers');
        INSERT INTO phara_team_members(team_id,account_id) VALUES (1,2),(2,3);
        INSERT INTO phara_space_domains(space_id,domain) VALUES (1,'example.test');
        INSERT INTO phara_space_teams(space_id,team_id,role) VALUES (1,1,'editor'),(1,2,'reader')`); err != nil {
		t.Fatal(err)
	}
	tokens := make([]string, 4)
	for i := range tokens {
		raw := make([]byte, 32)
		raw[0] = byte(i + 1)
		tokens[i] = base64.RawURLEncoding.EncodeToString(raw)
		hash := sha256.Sum256([]byte(tokens[i]))
		if _, err = db.Exec(ctx, `INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES ($1,$2,now()+interval '1 hour',$3)`, hash[:], i+1, i == 0); err != nil {
			t.Fatal(err)
		}
	}
	const origin = "http://127.0.0.1:8080"
	app, err := auth.New(db, origin, base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	app.Register(mux)
	request := func(actor int, method, path, body, tag string, conditional bool) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(ctx, method, origin+path, strings.NewReader(body))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		r.AddCookie(&http.Cookie{Name: "phara_session", Value: tokens[actor]})
		r.Header.Set("X-Phara-Account", fmt.Sprint(actor+1))
		r.Header.Set("X-Phara-Rich-Editor", "1")
		if conditional {
			r.Header.Set("X-Phara-Document-Page-Cache", "1")
			if tag != "" {
				r.Header.Set("If-None-Match", tag)
			}
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	exact := func(w *httptest.ResponseRecorder, want int) {
		t.Helper()
		if w.Code != want {
			t.Fatalf("unexpected HTTP status %d, want %d", w.Code, want)
		}
	}
	const documents = "/api/spaces/1/documents"
	created := request(1, http.MethodPost, documents, `{"title":"Published reader fixture","mode":"manual"}`, "", false)
	exact(created, 201)
	var doc struct{ ID int64 }
	if json.Unmarshal(created.Body.Bytes(), &doc) != nil || doc.ID <= 0 {
		t.Fatal("wrong created draft")
	}
	path := fmt.Sprintf("%s/%d", documents, doc.ID)
	unpublished := request(2, http.MethodGet, path, "", "", true)
	exact(unpublished, 404)
	if unpublished.Header().Get("ETag") != "" {
		t.Fatal("unpublished document validator")
	}
	editorDraft := request(1, http.MethodGet, path, "", "", true)
	exact(editorDraft, 200)
	if editorDraft.Header().Get("ETag") != "" {
		t.Fatal("editor draft validator")
	}
	exact(request(1, http.MethodPost, path+"/publish", `{"revision":1,"baseVersion":0,"generation":1}`, "", false), 200)
	first := request(2, http.MethodGet, path, "", "", true)
	exact(first, 200)
	tag := first.Header().Get("ETag")
	if tag == "" || first.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("published reader missing validator")
	}
	audits := func() int {
		var n int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM phara_audit_events WHERE actor_id=3 AND space_id=1 AND object_kind='document' AND object_id=$1 AND action='document.read' AND origin='web'`, doc.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := audits()
	if before < 1 {
		t.Fatal("ordinary document read audit missing")
	}
	match := request(2, http.MethodGet, path, "", tag, true)
	exact(match, 304)
	if match.Body.Len() != 0 || match.Header().Get("ETag") != tag || match.Header().Get("Cache-Control") != "no-store" || audits() != before+1 {
		t.Fatal("wrong conditional representation or missing actual read audit")
	}
	editor := request(1, http.MethodGet, path, "", tag, true)
	exact(editor, 200)
	if editor.Header().Get("ETag") != "" {
		t.Fatal("editor received validator")
	}
	outsider := request(3, http.MethodGet, path, "", tag, true)
	exact(outsider, 404)
	if outsider.Header().Get("ETag") != "" {
		t.Fatal("outsider received validator")
	}
	query := request(2, http.MethodGet, path+"?extra=1", "", tag, true)
	exact(query, 200)
	if query.Header().Get("ETag") != "" {
		t.Fatal("noncanonical query received validator")
	}
	// Genuine own private draft does not change the reader publication.
	exact(request(1, http.MethodPut, path+"/draft", `{"title":"Synthetic revised private draft","body":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"new"}]}]},"baseVersion":1,"revision":0,"generation":1}`, "", false), 200)
	still := request(2, http.MethodGet, path, "", tag, true)
	exact(still, 304)
	editorChanged := request(1, http.MethodGet, path, "", tag, true)
	exact(editorChanged, 200)
	if editorChanged.Header().Get("ETag") != "" || !strings.Contains(editorChanged.Body.String(), "Synthetic revised private draft") {
		t.Fatal("editor lost own draft or received validator")
	}
	exact(request(1, http.MethodPost, path+"/publish", `{"revision":1,"baseVersion":1,"generation":1}`, "", false), 200)
	changed := request(2, http.MethodGet, path, "", tag, true)
	exact(changed, 200)
	fresh := changed.Header().Get("ETag")
	if fresh == "" || fresh == tag || !strings.Contains(changed.Body.String(), "Synthetic revised private draft") {
		t.Fatal("new publication failed to invalidate old version")
	}
	exact(request(2, http.MethodGet, path, "", fresh, true), 304)
	// A collaborative published document is readable, but never cached here.
	shared := request(1, http.MethodPost, documents, `{"title":"Collaborative fixture","mode":"collaborative"}`, "", false)
	exact(shared, 201)
	var collab struct{ ID int64 }
	if json.Unmarshal(shared.Body.Bytes(), &collab) != nil || collab.ID <= 0 {
		t.Fatal("wrong collaborative document")
	}
	cread := request(2, http.MethodGet, fmt.Sprintf("%s/%d", documents, collab.ID), "", fresh, true)
	exact(cread, 200)
	if cread.Header().Get("ETag") != "" {
		t.Fatal("collaborative reader received validator")
	}
	if _, err = db.Exec(ctx, `DELETE FROM phara_team_members WHERE team_id=2 AND account_id=3`); err != nil {
		t.Fatal(err)
	}
	revoked := request(2, http.MethodGet, path, "", fresh, true)
	exact(revoked, 404)
	if revoked.Header().Get("ETag") != "" {
		t.Fatal("revoked actor received validator")
	}
	t.Log("actual registered published manual reader 304 with real read audit, editor/private draft and collaborative not cached, publication version full200/new304, outsider/revoked denied")
}
