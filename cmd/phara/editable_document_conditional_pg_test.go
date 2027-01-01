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
func TestEditableDocumentConditionalActualPG(t *testing.T) {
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
	db, cleanup := newMigrationFixtureDB(t, ctx, admin, cfg.Copy(), "conditional_edit_doc")
	defer cleanup()
	if err = migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `INSERT INTO phara_accounts(email,activated_at,totp_secret)
        VALUES ('owner@example.test',now(),''),('editor@example.test',now(),''),('reader@example.test',now(),''),('outsider@example.test',now(),''),('othereditor@example.test',now(),'');
        INSERT INTO phara_spaces(name,owner_id) VALUES ('Operations',1);
        INSERT INTO phara_teams(name) VALUES ('Editors'),('Readers');
        INSERT INTO phara_team_members(team_id,account_id) VALUES (1,2),(2,3),(1,5);
        INSERT INTO phara_space_domains(space_id,domain) VALUES (1,'example.test');
        INSERT INTO phara_space_teams(space_id,team_id,role) VALUES (1,1,'editor'),(1,2,'reader')`); err != nil {
		t.Fatal(err)
	}
	tokens := make([]string, 5)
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
			r.Header.Set("X-Phara-Editable-Document-Page-Cache", "1")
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
	created := request(1, http.MethodPost, documents, `{"title":"Initial private fixture","mode":"manual"}`, "", false)
	exact(created, 201)
	var doc struct{ ID int64 }
	if json.Unmarshal(created.Body.Bytes(), &doc) != nil || doc.ID <= 0 {
		t.Fatal("wrong created draft")
	}
	path := fmt.Sprintf("%s/%d", documents, doc.ID)
	tagFor := func(w *httptest.ResponseRecorder, old string) string {
		t.Helper()
		exact(w, 200)
		tag := w.Header().Get("ETag")
		if !strings.HasPrefix(tag, `"phara-editable-document-page-v1-`) || tag == old || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("wrong editable validator")
		}
		return tag
	}
	exact304 := func(w *httptest.ResponseRecorder, tag string) {
		t.Helper()
		exact(w, 304)
		if w.Body.Len() != 0 || w.Header().Get("ETag") != tag || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("wrong exact editable match")
		}
	}
	noTag := func(w *httptest.ResponseRecorder, status int) {
		t.Helper()
		exact(w, status)
		if w.Header().Get("ETag") != "" {
			t.Fatal("ineligible editable validator")
		}
	}
	first := request(1, http.MethodGet, path, "", "", true)
	tag := tagFor(first, "")
	if !strings.Contains(first.Body.String(), "Initial private fixture") {
		t.Fatal("own initial draft absent")
	}
	audits := func() int {
		var n int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM phara_audit_events WHERE actor_id=2 AND space_id=1 AND object_kind='document' AND object_id=$1 AND action='document.read' AND origin='web'`, doc.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := audits()
	if before < 1 {
		t.Fatal("ordinary audit absent")
	}
	exact304(request(1, http.MethodGet, path, "", tag, true), tag)
	if audits() != before+1 {
		t.Fatal("304 skipped read audit")
	}
	noTag(request(4, http.MethodGet, path, "", tag, true), 404)
	noTag(request(2, http.MethodGet, path, "", tag, true), 404)
	noTag(request(3, http.MethodGet, path, "", tag, true), 404)
	exact(request(1, http.MethodPost, path+"/publish", `{"revision":1,"baseVersion":0,"generation":1}`, "", false), 200)
	pub := tagFor(request(1, http.MethodGet, path, "", tag, true), tag)
	exact(request(1, http.MethodPut, path+"/draft", `{"title":"Own current private save","body":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"current"}]}]},"baseVersion":1,"revision":0,"generation":1}`, "", false), 200)
	changed := request(1, http.MethodGet, path, "", pub, true)
	own := tagFor(changed, pub)
	if !strings.Contains(changed.Body.String(), "Own current private save") {
		t.Fatal("own draft absent")
	}
	exact304(request(1, http.MethodGet, path, "", own, true), own)
	peer := request(4, http.MethodGet, path, "", own, true)
	_ = tagFor(peer, own)
	if strings.Contains(peer.Body.String(), "Own current private save") {
		t.Fatal("foreign editor saw draft")
	}
	reader := request(2, http.MethodGet, path, "", own, true)
	noTag(reader, 200)
	if strings.Contains(reader.Body.String(), "Own current private save") {
		t.Fatal("reader saw draft")
	}
	noTag(request(1, http.MethodGet, path+"?extra=1", "", own, true), 200)
	exact(request(1, http.MethodPost, path+"/publish", `{"revision":1,"baseVersion":1,"generation":1}`, "", false), 200)
	v2 := tagFor(request(1, http.MethodGet, path, "", own, true), own)
	exact304(request(1, http.MethodGet, path, "", v2, true), v2)
	shared := request(1, http.MethodPost, documents, `{"title":"Collaborative fixture","mode":"collaborative"}`, "", false)
	exact(shared, 201)
	var collab struct{ ID int64 }
	if json.Unmarshal(shared.Body.Bytes(), &collab) != nil || collab.ID <= 0 {
		t.Fatal("wrong collaborative document")
	}
	noTag(request(1, http.MethodGet, fmt.Sprintf("%s/%d", documents, collab.ID), "", v2, true), 200)
	// Current editor entitlement is removed, with reader-only visibility retained.
	if _, err = db.Exec(ctx, `DELETE FROM phara_team_members WHERE team_id=1 AND account_id=2; INSERT INTO phara_team_members(team_id,account_id) VALUES(2,2)`); err != nil {
		t.Fatal(err)
	}
	noTag(request(1, http.MethodGet, path, "", v2, true), 200)
	if _, err = db.Exec(ctx, `DELETE FROM phara_team_members WHERE team_id=2 AND account_id=2`); err != nil {
		t.Fatal(err)
	}
	noTag(request(1, http.MethodGet, path, "", v2, true), 404)
	t.Log("actual registered editable manual own draft initial/changed 304, audit increment, foreign editor/reader isolation, new publication, collaborator bypass and role downgrade/revoke denied")
}
