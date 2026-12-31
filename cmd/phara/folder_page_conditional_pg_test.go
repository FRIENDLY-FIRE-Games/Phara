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
func TestFolderPageConditionalActualPG(t *testing.T) {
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
	db, cleanup := newMigrationFixtureDB(t, ctx, admin, cfg.Copy(), "conditional_folder_page")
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
		if conditional {
			r.Header.Set("X-Phara-Folder-Page-Cache", "1")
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
	const library = "/api/spaces/1/library"
	const folders = "/api/spaces/1/folders"
	const documents = "/api/spaces/1/documents"
	created := request(1, http.MethodPost, folders, `{"name":"Synthetic folder"}`, "", false)
	exact(created, 201)
	var folder struct{ ID int64 }
	if json.Unmarshal(created.Body.Bytes(), &folder) != nil || folder.ID <= 0 {
		t.Fatal("wrong created folder")
	}
	path := fmt.Sprintf("%s?folder=%d", library, folder.ID)
	first := request(2, http.MethodGet, path, "", "", true)
	exact(first, 200)
	tag := first.Header().Get("ETag")
	if tag == "" || first.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("authorized folder missing validator")
	}
	match := request(2, http.MethodGet, path, "", tag, true)
	exact(match, 304)
	if match.Body.Len() != 0 || match.Header().Get("ETag") != tag || match.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("wrong same folder match")
	}
	root := request(2, http.MethodGet, library, "", tag, true)
	exact(root, 200)
	if root.Header().Get("ETag") == tag {
		t.Fatal("root selector reused child tag")
	}
	editor := request(1, http.MethodGet, path, "", tag, true)
	exact(editor, 200)
	editorTag := editor.Header().Get("ETag")
	if editorTag == "" || editorTag == tag {
		t.Fatal("cross role/account folder reused tag")
	}
	outsider := request(3, http.MethodGet, path, "", tag, true)
	exact(outsider, 404)
	if outsider.Header().Get("ETag") != "" {
		t.Fatal("outsider received validator")
	}
	privateTitle := "Synthetic private draft"
	draft := request(1, http.MethodPost, documents, fmt.Sprintf(`{"title":%q,"mode":"manual","folderId":%d}`, privateTitle, folder.ID), "", false)
	exact(draft, 201)
	var doc struct{ ID int64 }
	if json.Unmarshal(draft.Body.Bytes(), &doc) != nil || doc.ID <= 0 {
		t.Fatal("wrong created draft")
	}
	// The reader's representation is unchanged while the editor's own draft
	// becomes visible to that editor. Never leak private draft through 304.
	exact(request(2, http.MethodGet, path, "", tag, true), 304)
	editorChanged := request(1, http.MethodGet, path, "", editorTag, true)
	exact(editorChanged, 200)
	if editorChanged.Header().Get("ETag") == editorTag || !strings.Contains(editorChanged.Body.String(), privateTitle) {
		t.Fatal("editor own draft not represented")
	}
	readerFresh := request(2, http.MethodGet, path, "", editorChanged.Header().Get("ETag"), true)
	exact(readerFresh, 200)
	if strings.Contains(readerFresh.Body.String(), privateTitle) || readerFresh.Header().Get("ETag") != tag {
		t.Fatal("reader got private draft or changed validator")
	}
	// Genuine manual publication changes the authorized reader list.
	exact(request(1, http.MethodPost, fmt.Sprintf("%s/%d/publish", documents, doc.ID), `{"revision":1,"baseVersion":0,"generation":1}`, "", false), 200)
	published := request(2, http.MethodGet, path, "", tag, true)
	exact(published, 200)
	fresh := published.Header().Get("ETag")
	if fresh == "" || fresh == tag || !strings.Contains(published.Body.String(), privateTitle) {
		t.Fatal("publication did not change reader folder representation")
	}
	exact(request(2, http.MethodGet, path, "", fresh, true), 304)
	if _, err = db.Exec(ctx, `DELETE FROM phara_team_members WHERE team_id=2 AND account_id=3`); err != nil {
		t.Fatal(err)
	}
	revoked := request(2, http.MethodGet, path, "", fresh, true)
	exact(revoked, 404)
	if revoked.Header().Get("ETag") != "" {
		t.Fatal("revoked actor received validator")
	}
	t.Log("actual registered folder endpoint exact 304, root/account full response, private draft isolation, published visibility changes and revoked/outsider denial")
}
