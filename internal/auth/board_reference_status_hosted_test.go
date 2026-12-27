package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/visualboard"
)

// Real existing workspace schema (not stub task tables), actual auth/service
// and canonical task mutation. Only the same private hosted Unix-socket DB.
func TestBoardLinkedTaskStatusHostedDraft(t *testing.T) {
	socket, database := os.Getenv("PHARA_BOARD_BROWSER_SOCKET"), os.Getenv("PHARA_BOARD_BROWSER_DB")
	if socket == "" && database == "" {
		t.Skip("explicit isolated hosted task status fixture")
	}
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || !regexp.MustCompile(`^/tmp/phara-board-browser\.[A-Za-z0-9]{8}/socket$`).MatchString(socket) || !regexp.MustCompile(`^phara_visual_board_browser_[0-9a-f]{12}$`).MatchString(database) {
		t.Fatal("refuse non-fixture database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cfg, e := pgxpool.ParseConfig("host=" + socket + " port=55689 user=phara password=fixture dbname=" + database + " sslmode=disable")
	if e != nil {
		t.Fatal(e)
	}
	cfg.MaxConns = 4
	cfg.ConnConfig.RuntimeParams["search_path"] = "visualboard_status_fixture,pg_catalog"
	pool, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer pool.Close()
	var safe bool
	e = pool.QueryRow(ctx, `SELECT current_database()=$1 AND inet_server_addr() IS NULL AND inet_server_port() IS NULL AND current_setting('listen_addresses')='' AND to_regclass('public.phara_spaces') IS NULL AND to_regclass('public.phara_accounts') IS NULL AND NOT EXISTS(SELECT 1 FROM pg_namespace WHERE nspname='visualboard_status_fixture')`, database).Scan(&safe)
	if e != nil || !safe {
		t.Fatal("fixture identity refused", e)
	}
	run := func(query string, args ...any) {
		t.Helper()
		if _, e := pool.Exec(ctx, query, args...); e != nil {
			t.Fatal(e)
		}
	}
	run(`CREATE SCHEMA visualboard_status_fixture`)
	files, e := filepath.Glob(filepath.Join("cmd", "phara", "migrations", "*.sql"))
	if e != nil || len(files) != 66 {
		t.Fatal("expected exact workspace schema 66", len(files), e)
	}
	for i, file := range files {
		if !strings.HasPrefix(filepath.Base(file), fmt.Sprintf("%03d_", i+1)) {
			t.Fatal("nonsequential workspace migration")
		}
		raw, e := os.ReadFile(file)
		if e != nil {
			t.Fatal(e)
		}
		run(string(raw))
	}
	raw, e := os.ReadFile(filepath.Join("internal", "visualboard", "sql", "schema_draft.sql"))
	if e != nil {
		t.Fatal(e)
	}
	run(string(raw))
	run(`INSERT INTO phara_accounts(email,activated_at,totp_secret) VALUES('owner@example.test',now(),''),('editor@example.test',now(),''),('reader@example.test',now(),''),('outsider@example.test',now(),'');
 INSERT INTO phara_spaces(name,owner_id) VALUES('Board',1),('Foreign',1);
 INSERT INTO phara_teams(name) VALUES('Editors'),('Readers'),('Foreign editors'); INSERT INTO phara_team_members(team_id,account_id) VALUES(1,2),(2,3),(3,4);
 INSERT INTO phara_space_domains(space_id,domain) VALUES(1,'example.test'),(2,'example.test'); INSERT INTO phara_space_teams(space_id,team_id,role) VALUES(1,1,'editor'),(1,2,'reader'),(2,3,'editor');
 INSERT INTO phara_task_spaces(space_id,code,restrict_transitions,last_number) VALUES(1,'BOARD',true,1),(2,'FOREIGN',false,1);
 INSERT INTO phara_task_statuses(space_id,name,position,is_start,is_completed) VALUES(1,'Todo',1,true,false),(1,'Done',2,false,true),(1,'Blocked',3,false,false),(2,'Foreign',1,true,false);
 INSERT INTO phara_task_transitions(space_id,from_status_id,to_status_id) VALUES(1,1,2);
 INSERT INTO phara_tasks(space_id,number,status_id,title,author_id,description) VALUES(1,1,1,'Original title',2,'PRIVATE BODY'),(2,1,4,'FOREIGN TITLE',4,'FOREIGN BODY');
 INSERT INTO phara_task_versions(task_id,version,title,status_id,status,author_id,created_at) VALUES(1,1,'Original title',1,'Todo',2,now()),(2,1,'FOREIGN TITLE',4,'Foreign',4,now());
 INSERT INTO phara_board_policy(space_id,enabled,allow_view,allow_edit,allow_cross_space_references) VALUES(1,true,true,true,true)`)
	const origin = "https://board.example.test"
	service, e := New(pool, origin, base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if e != nil {
		t.Fatal(e)
	}
	tokens := map[int]string{}
	for _, account := range []int{2, 3, 4} {
		b := make([]byte, 32)
		b[0] = byte(account)
		token := base64.RawURLEncoding.EncodeToString(b)
		tokens[account] = token
		run(`INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES($1,$2,now()+interval '1 hour',true)`, hashToken(token), account)
	}
	newReq := func(account int, body string) *http.Request {
		r := httptest.NewRequest("POST", origin+"/api/spaces/1/board/reference/status", strings.NewReader(body))
		r.SetPathValue("space", "1")
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Phara-Account", fmt.Sprint(account))
		r.AddCookie(&http.Cookie{Name: service.cookieName("phara_session"), Value: tokens[account]})
		return r
	}
	repo, e := service.boardRepository(newReq(2, ""), visualboard.Scope{AccountID: 2, SpaceID: 1})
	if e != nil {
		t.Fatal(e)
	}
	board, e := repo.Open(ctx, visualboard.Scope{AccountID: 2, SpaceID: 1})
	if e != nil {
		t.Fatal(e)
	}
	run(`UPDATE phara_visual_boards SET revision=1 WHERE id=$1::uuid`, string(board.ID))
	ids := []visualboard.ID{"10000000-0000-4000-8000-000000000811", "10000000-0000-4000-8000-000000000812", "10000000-0000-4000-8000-000000000813"}
	for i, id := range ids {
		slot := fmt.Sprintf("10000000-0000-4000-8000-00000000091%d", i+1)
		run(`INSERT INTO phara_board_objects(board_id,id,kind,revision,x,y,width,height,rotation,reference_slot) VALUES($1::uuid,$2::uuid,'reference',1,0,0,150,90,0,$3::uuid)`, string(board.ID), string(id), slot)
		kind := "task"
		space, target := 1, 1
		if i == 1 {
			space, target = 2, 2
		}
		if i == 2 {
			kind = "document"
		}
		run(`INSERT INTO phara_board_references(board_id,object_id,slot,source_kind,source_space_id,target_id) VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5,$6)`, string(board.ID), string(id), slot, kind, space, target)
	}
	body := func(object int, version, status int64) string {
		b, _ := json.Marshal(boardStatusWire{BoardID: board.ID, Generation: board.Generation, BoardRevision: 1, ObjectID: ids[object], ObjectRevision: 1, SourceVersion: version, StatusID: status})
		return string(b)
	}
	handler := service.boardReferenceStatusHandler(true)
	call := func(r *http.Request, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		handler(w, r)
		if w.Code != want {
			t.Fatalf("status=%d want=%d response=%s", w.Code, want, w.Body.String())
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("cacheable source mutation")
		}
		if strings.Contains(w.Body.String(), "TITLE") || strings.Contains(w.Body.String(), "PRIVATE") || strings.Contains(w.Body.String(), "example.test") {
			t.Fatal("private payload")
		}
		if want == 200 && strings.TrimSpace(w.Body.String()) != `{"sourceVersion":2}` {
			t.Fatal("unexpected response", w.Body.String())
		}
	}
	call(newReq(3, body(0, 1, 2)), 404)
	call(newReq(4, body(0, 1, 2)), 404)
	call(newReq(2, body(1, 1, 2)), 404)
	call(newReq(2, body(2, 1, 2)), 404)
	call(newReq(2, body(0, 1, 3)), 400)
	call(newReq(2, body(0, 1, 4)), 400)
	call(newReq(2, body(0, 2, 2)), 409)
	r := newReq(2, body(0, 1, 2))
	r.Header.Set("X-Phara-Account", "3")
	call(r, 401)
	r = newReq(2, body(0, 1, 2))
	r.Header.Del("Origin")
	call(r, 403)
	call(newReq(2, strings.TrimSuffix(body(0, 1, 2), "}")+`,"targetId":2}`), 400)
	run(`UPDATE phara_board_policy SET allow_edit=false WHERE space_id=1`)
	call(newReq(2, body(0, 1, 2)), 404)
	run(`UPDATE phara_board_policy SET allow_edit=true WHERE space_id=1`)
	run(`UPDATE phara_tasks SET archived=true WHERE id=1`)
	call(newReq(2, body(0, 1, 2)), 409)
	run(`UPDATE phara_tasks SET archived=false WHERE id=1`)
	run(`UPDATE phara_visual_boards SET revision=2 WHERE space_id=1`)
	call(newReq(2, body(0, 1, 2)), 409)
	run(`UPDATE phara_visual_boards SET revision=1 WHERE space_id=1`)
	// Two actual requests contend on the canonical task row, both same CAS.
	results := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() { w := httptest.NewRecorder(); handler(w, newReq(2, body(0, 1, 2))); results <- w }()
	}
	a, b := <-results, <-results
	if !(a.Code == 200 && b.Code == 409 || a.Code == 409 && b.Code == 200) {
		t.Fatalf("concurrent CAS: %d %d", a.Code, b.Code)
	}
	call(newReq(2, body(0, 1, 2)), 409) // lost ACK retry cannot write again
	run(`DELETE FROM phara_team_members WHERE team_id=1 AND account_id=2`)
	call(newReq(2, body(0, 2, 2)), 404)
	run(`INSERT INTO phara_team_members(team_id,account_id) VALUES(1,2); UPDATE phara_accounts SET activated_at=NULL WHERE id=2`)
	call(newReq(2, body(0, 2, 2)), 401)
	var good bool
	e = pool.QueryRow(ctx, `SELECT (SELECT version=2 AND status_id=2 AND description='PRIVATE BODY' AND title='Original title' FROM phara_tasks WHERE id=1) AND (SELECT version=1 AND status_id=4 FROM phara_tasks WHERE id=2) AND (SELECT count(*)=2 FROM phara_task_versions WHERE task_id=1) AND (SELECT count(*)=1 FROM phara_task_versions WHERE task_id=1 AND version=2 AND author_id=2 AND status_id=2 AND status='Done') AND (SELECT revision=1 FROM phara_visual_boards WHERE space_id=1) AND (SELECT count(*)=0 FROM phara_board_operations)`).Scan(&good)
	if e != nil || !good {
		t.Fatal("actual canonical source history / no Board or foreign mutation", e)
	}
}
