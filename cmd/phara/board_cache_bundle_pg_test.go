package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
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
func TestBoardCacheBundleActualPG(t *testing.T) {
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
	db, cleanup := newMigrationFixtureDB(t, ctx, admin, cfg.Copy(), "conditional_board_page")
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
	if err = app.EnableVisualBoardRead(ctx); err != nil {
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
			r.Header.Set("X-Phara-Board-Page-Cache", "1")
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
	exec := func(q string) {
		t.Helper()
		if _, e := db.Exec(ctx, q); e != nil {
			t.Fatal(e)
		}
	}
	exec(`INSERT INTO phara_board_policy(space_id,enabled,allow_view,allow_comment,allow_edit) VALUES(1,true,true,true,true);
 INSERT INTO phara_visual_boards(id,space_id,generation,revision) VALUES('10000000-0000-4000-8000-000000000001',1,1,1);
 INSERT INTO phara_board_objects(board_id,id,kind,revision,x,y,width,height,rotation) VALUES('10000000-0000-4000-8000-000000000001','10000000-0000-4000-8000-000000000002','sticky',1,0,0,100,50,0);
 INSERT INTO phara_board_labels(board_id,object_id,label,color) VALUES('10000000-0000-4000-8000-000000000001','10000000-0000-4000-8000-000000000002','Synthetic board label','sky')`)
	const path = "/api/spaces/1/board/cache-snapshot"
	call := func(actor int, tag string, want int) *httptest.ResponseRecorder {
		t.Helper()
		w := request(actor, http.MethodGet, path, "", tag, true)
		exact(w, want)
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("cache header")
		}
		if want != 200 && want != 304 && w.Header().Get("ETag") != "" {
			t.Fatal("denial validator")
		}
		return w
	}
	first := call(2, "", 200)
	tag := first.Header().Get("ETag")
	if tag == "" || !strings.Contains(first.Body.String(), "Synthetic board label") {
		t.Fatal("missing authorized scene")
	}
	if w := call(2, tag, 304); w.Body.Len() != 0 || w.Header().Get("ETag") != tag {
		t.Fatal("invalid 304")
	}
	if w := call(1, tag, 200); w.Header().Get("ETag") == tag {
		t.Fatal("account replay")
	}
	call(3, tag, 404)
	exec(`UPDATE phara_board_labels SET label='Changed board label' WHERE board_id='10000000-0000-4000-8000-000000000001'; UPDATE phara_visual_boards SET revision=2 WHERE space_id=1`)
	changed := call(2, tag, 200)
	fresh := changed.Header().Get("ETag")
	if fresh == tag || !strings.Contains(changed.Body.String(), "Changed board label") {
		t.Fatal("stale scene")
	}
	call(2, fresh, 304)
	exec(`INSERT INTO phara_board_objects(board_id,id,kind,revision,x,y,width,height,rotation)
 SELECT '10000000-0000-4000-8000-000000000001',('20000000-0000-4000-8000-'||lpad(to_hex(n),12,'0'))::uuid,'sticky',2,n,0,100,50,0 FROM generate_series(1,200)n`)
	call(2, fresh, 409)
	exact(request(2, http.MethodGet, "/api/spaces/1/board/snapshot?limit=1", "", "", false), 200)
	exec(`DELETE FROM phara_team_members WHERE team_id=2 AND account_id=3`)
	call(2, fresh, 404)
	exec(`DELETE FROM phara_web_sessions WHERE account_id=2`)
	call(1, fresh, 401)
	t.Log("actual current Board aggregate, 304, separate actor, changed label, overlarge pagination fallback, membership and session revocation")
}
