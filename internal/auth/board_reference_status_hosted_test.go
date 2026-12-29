package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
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
	ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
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
	if e != nil || len(files) != 67 {
		t.Fatal("expected exact workspace schema 67", len(files), e)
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
	optionsHandler := service.boardReferenceStatusOptionsHandler(true)
	opts := func(account, object int, version int64, want int, names ...string) {
		t.Helper()
		q := url.Values{"boardId": {string(board.ID)}, "generation": {fmt.Sprint(board.Generation)}, "boardRevision": {"1"}, "objectId": {string(ids[object])}, "objectRevision": {"1"}, "sourceVersion": {fmt.Sprint(version)}}
		r := newReq(account, "")
		r.Method = "GET"
		r.URL.RawQuery = q.Encode()
		w := httptest.NewRecorder()
		optionsHandler(w, r)
		if w.Code != want {
			t.Fatalf("options status %d want %d %s", w.Code, want, w.Body.String())
		}
		if want != 200 {
			return
		}
		var result visualboard.TaskStatusOptions
		if json.Unmarshal(w.Body.Bytes(), &result) != nil || result.SourceVersion != version || len(result.Options) != len(names) {
			t.Fatal("wrong legal options", w.Body.String())
		}
		for i, name := range names {
			if result.Options[i].Name != name {
				t.Fatal("unapproved option", result)
			}
		}
		if strings.Contains(w.Body.String(), "targetId") || strings.Contains(w.Body.String(), "PRIVATE BODY") {
			t.Fatal("source fields leaked")
		}
	}
	opts(2, 0, 1, 200, "Done")
	opts(3, 0, 1, 404)
	opts(4, 0, 1, 404)
	opts(2, 1, 1, 404)
	opts(2, 2, 1, 404)
	opts(2, 0, 2, 409)
	run(`UPDATE phara_task_spaces SET restrict_transitions=false WHERE space_id=1`)
	opts(2, 0, 1, 200, "Done", "Blocked")
	run(`UPDATE phara_task_spaces SET restrict_transitions=true WHERE space_id=1`)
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
	opts(2, 0, 1, 409)
	opts(2, 0, 2, 200)
	run(`DELETE FROM phara_team_members WHERE team_id=1 AND account_id=2`)
	call(newReq(2, body(0, 2, 2)), 404)
	opts(2, 0, 2, 404)
	run(`INSERT INTO phara_team_members(team_id,account_id) VALUES(1,2); UPDATE phara_accounts SET activated_at=NULL WHERE id=2`)
	call(newReq(2, body(0, 2, 2)), 401)
	opts(2, 0, 2, 401)
	var good bool
	e = pool.QueryRow(ctx, `SELECT (SELECT version=2 AND status_id=2 AND description='PRIVATE BODY' AND title='Original title' FROM phara_tasks WHERE id=1) AND (SELECT version=1 AND status_id=4 FROM phara_tasks WHERE id=2) AND (SELECT count(*)=2 FROM phara_task_versions WHERE task_id=1) AND (SELECT count(*)=1 FROM phara_task_versions WHERE task_id=1 AND version=2 AND author_id=2 AND status_id=2 AND status='Done') AND (SELECT revision=1 FROM phara_visual_boards WHERE space_id=1) AND (SELECT count(*)=0 FROM phara_board_operations)`).Scan(&good)
	if e != nil || !good {
		t.Fatal("actual canonical source history / no Board or foreign mutation", e)
	}
	// Separate actual browser phase, after the independent CAS/ACL assertions.
	run(`UPDATE phara_accounts SET activated_at=now() WHERE id=2; INSERT INTO phara_task_transitions(space_id,from_status_id,to_status_id) VALUES(1,2,1); UPDATE phara_board_objects SET x=-220 WHERE id='10000000-0000-4000-8000-000000000811'; UPDATE phara_board_objects SET x=180 WHERE id='10000000-0000-4000-8000-000000000812'; UPDATE phara_board_objects SET x=380 WHERE id='10000000-0000-4000-8000-000000000813'`)
	fresh := make([]byte, 32)
	fresh[0] = 42
	token := base64.RawURLEncoding.EncodeToString(fresh)
	run(`INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES($1,2,now()+interval '1 hour',true)`, hashToken(token))
	mux := http.NewServeMux()
	server := httptest.NewUnstartedServer(mux)
	server.StartTLS()
	defer server.Close()
	app, e := New(pool, server.URL, base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if e != nil {
		t.Fatal(e)
	}
	mux.HandleFunc("GET /api/spaces/{space}/board/snapshot", app.boardSnapshotHandler(true))
	mux.HandleFunc("GET /api/spaces/{space}/board/reference", app.boardReferenceHandler(true))
	mux.HandleFunc("GET /api/spaces/{space}/board/reference/status-options", app.boardReferenceStatusOptionsHandler(true))
	mux.HandleFunc("POST /api/spaces/{space}/board/reference/status", app.boardReferenceStatusHandler(true))
	mux.HandleFunc("POST /fixture/revoke-editor", func(w http.ResponseWriter, r *http.Request) {
		if o := r.Header.Values("Origin"); len(o) != 1 || o[0] != server.URL {
			http.Error(w, "fixture", 403)
			return
		}
		a, ok := app.requireAccount(w, r)
		if !ok {
			return
		}
		if a.ID != 2 {
			http.Error(w, "fixture", 403)
			return
		}
		tag, e := pool.Exec(r.Context(), `DELETE FROM phara_team_members WHERE team_id=1 AND account_id=2`)
		if e != nil || tag.RowsAffected() != 1 {
			http.Error(w, "fixture", 500)
			return
		}
		w.WriteHeader(204)
	})
	cmd := exec.CommandContext(ctx, "node", "deploy/load/visual-board-real-status.mjs")
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"), "PHARA_BOARD_STATUS_ORIGIN=" + server.URL, "PHARA_BOARD_STATUS_HOSTED=1", "GITHUB_ACTIONS=true", "RUNNER_ENVIRONMENT=github-hosted"}
	for _, k := range []string{"PHARA_LOAD_BROWSER", "PLAYWRIGHT_BROWSERS_PATH"} {
		if value := os.Getenv(k); value != "" {
			cmd.Env = append(cmd.Env, k+"="+value)
		}
	}
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if e := cmd.Run(); e != nil {
		t.Fatal("real status picker fixture", e)
	}
	e = pool.QueryRow(ctx, `SELECT (SELECT version=3 AND status_id=1 AND description='PRIVATE BODY' FROM phara_tasks WHERE id=1) AND (SELECT count(*)=3 FROM phara_task_versions WHERE task_id=1) AND (SELECT count(*)=1 FROM phara_task_versions WHERE task_id=1 AND version=3 AND author_id=2 AND status_id=1 AND status='Todo') AND (SELECT version=1 FROM phara_tasks WHERE id=2) AND (SELECT revision=1 FROM phara_visual_boards WHERE space_id=1) AND NOT EXISTS(SELECT 1 FROM phara_team_members WHERE team_id=1 AND account_id=2)`).Scan(&good)
	if e != nil || !good {
		t.Fatal("actual browser task audit/revoke proof", e)
	}
	t.Log("actual Board status picker HTTPS -> canonical task CAS and audit, revoked write denied PASS")
	// Default-OFF production mux does not expose Board routes; explicit
	// enable refuses until the required additive read schema is present.
	offMux := http.NewServeMux()
	app.Register(offMux)
	off := httptest.NewRecorder()
	offMux.ServeHTTP(off, httptest.NewRequest("GET", server.URL+"/api/spaces/1/board/snapshot", nil))
	if off.Code != 404 || app.EnableVisualBoardRead(ctx) == nil || app.visualBoardReadEnabled {
		t.Fatal("Board runtime not fail-closed")
	}
	// Real migrated workspace + actual current browser cookie authorization,
	// independent from synthetic repository race/rollback fixtures. No endpoint.
	for _, name := range []string{"presentation_schema_draft.sql", "team_template_schema_draft.sql", "team_template_withdrawal_schema_draft.sql"} {
		raw, e := os.ReadFile(filepath.Join("internal", "visualboard", "sql", name))
		if e != nil {
			t.Fatal(e)
		}
		run(string(raw))
	}
	if e = app.EnableVisualBoardRead(ctx); e != nil {
		t.Fatal("approved synthetic read schema", e)
	}
	runtimeMux := http.NewServeMux()
	app.Register(runtimeMux)
	run(`INSERT INTO phara_team_members(team_id,account_id) VALUES(1,2); INSERT INTO phara_space_teams(space_id,team_id,role) VALUES(2,1,'editor'); INSERT INTO phara_board_policy(space_id,enabled,allow_view,allow_edit) VALUES(2,true,true,true)`)
	reqForTransfer := func(account int, session string) *http.Request {
		r := httptest.NewRequest("POST", server.URL+"/fixture/team-transfer", nil)
		r.Header.Set("Origin", server.URL)
		r.Header.Set("X-Phara-Account", fmt.Sprint(account))
		r.AddCookie(&http.Cookie{Name: app.cookieName("phara_session"), Value: session})
		return r
	}
	source, destination := visualboard.Scope{AccountID: 2, SpaceID: 1}, visualboard.Scope{AccountID: 2, SpaceID: 2}
	single, e := app.boardRepository(reqForTransfer(2, token), source)
	if e != nil {
		t.Fatal(e)
	}
	destRepo, e := app.boardRepository(reqForTransfer(2, token), destination)
	if e != nil {
		t.Fatal(e)
	}
	db, e := destRepo.Open(ctx, destination)
	if e != nil {
		t.Fatal(e)
	}
	id := func(s string) visualboard.ID { return visualboard.ID("10000000-0000-4000-8000-000000000" + s) }
	sourceOp := visualboard.OperationIdentity{Protocol: 1, BoardID: board.ID, Generation: board.Generation, BaseSeq: 1, ClientID: id("a10"), OpID: id("a11")}
	seeded, e := single.ApplyWorkflowTemplate(ctx, source, visualboard.WorkflowTemplateRequest{Operation: sourceOp, X: 300, Y: 300, FrameID: id("a12"), FirstID: id("a13"), SecondID: id("a14"), ArrowID: id("a15")})
	if e != nil || seeded.Seq != 2 {
		t.Fatal("actual auth source workflow", e, seeded)
	}
	runtimeGET := func(path, session string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", server.URL+path, nil)
		r.Header.Set("X-Phara-Account", "2")
		r.AddCookie(&http.Cookie{Name: app.cookieName("phara_session"), Value: session})
		w := httptest.NewRecorder()
		runtimeMux.ServeHTTP(w, r)
		return w
	}
	sessionFlag := runtimeGET("/api/auth/session", token)
	if sessionFlag.Code != 200 || !strings.Contains(sessionFlag.Body.String(), `"visualBoardReadEnabled":true`) || strings.Contains(sessionFlag.Body.String(), `"visualBoardLiveEnabled":true`) {
		t.Fatal("runtime flag missing", sessionFlag.Code)
	}
	snapshotRuntime := runtimeGET("/api/spaces/1/board/snapshot", token)
	if snapshotRuntime.Code != 200 {
		t.Fatal("registered runtime snapshot", snapshotRuntime.Code)
	}
	presentationRuntime := runtimeGET("/api/spaces/1/board/presentation?boardId="+string(board.ID)+"&generation=1&revision=2&kind=labels&limit=1", token)
	if presentationRuntime.Code != 200 || !strings.Contains(presentationRuntime.Body.String(), `"label":"Simple workflow"`) {
		t.Fatal("registered runtime presentation", presentationRuntime.Code, presentationRuntime.Body.String())
	}
	if w := runtimeGET("/api/spaces/1/board/snapshot", tokens[3]); w.Code == 200 {
		t.Fatal("wrong actor got runtime snapshot")
	}
	if w := runtimeGET("/api/spaces/1/board/versions?boardId="+string(board.ID)+"&generation=1", token); w.Code != 404 {
		t.Fatal("unexpected runtime route", w.Code)
	}
	mutationRequest := httptest.NewRequest("POST", server.URL+"/api/spaces/1/board/ops", strings.NewReader("{}"))
	rw := httptest.NewRecorder()
	runtimeMux.ServeHTTP(rw, mutationRequest)
	if rw.Code != 404 {
		t.Fatal("runtime mutation exposed", rw.Code)
	}

	teamCall := func(action boardTeamAction, method, query, body, session string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, server.URL+"/fixture/team-template"+query, strings.NewReader(body))
		r.SetPathValue("space", "1")
		r.Header.Set("Origin", server.URL)
		r.Header.Set("X-Phara-Account", "2")
		r.Header.Set("Content-Type", "application/json")
		r.AddCookie(&http.Cookie{Name: app.cookieName("phara_session"), Value: session})
		w := httptest.NewRecorder()
		app.boardTeamTemplateHandler(true, action).ServeHTTP(w, r)
		return w
	}
	// Current authorized selected-frame preview: default text OFF, then
	// deliberate opt-in and exact digest confirmation. No capture before save.
	captureQuery := url.Values{"boardId": {string(board.ID)}, "frameId": {string(id("a12"))}, "generation": {fmt.Sprint(board.Generation)}, "revision": {"2"}, "teamId": {"1"}}
	wCapture := teamCall(teamPreview, "GET", "?"+captureQuery.Encode(), "", token)
	var noText visualboard.TeamTemplatePreview
	if wCapture.Code != 200 || json.Unmarshal(wCapture.Body.Bytes(), &noText) != nil || noText.IncludeText || !noText.Omitted || len(noText.Layout.Labels) != 3 {
		t.Fatal("default text OFF preview", wCapture.Code, wCapture.Body.String())
	}
	for _, l := range noText.Layout.Labels {
		if l.Label != "" {
			t.Fatal("literal text leaked by default preview")
		}
	}
	captureQuery.Set("includeText", "true")
	wCapture = teamCall(teamPreview, "GET", "?"+captureQuery.Encode(), "", token)
	var reviewed visualboard.TeamTemplatePreview
	if wCapture.Code != 200 || json.Unmarshal(wCapture.Body.Bytes(), &reviewed) != nil || !reviewed.IncludeText || reviewed.Omitted || reviewed.LayoutSHA256 == noText.LayoutSHA256 || len(reviewed.Layout.Objects) != 3 || len(reviewed.Layout.Lines) != 1 {
		t.Fatal("actual selected native frame review", wCapture.Code)
	}
	var countBefore int
	if e = pool.QueryRow(ctx, `SELECT count(*) FROM phara_board_team_templates WHERE source_board_id=$1::uuid`, string(board.ID)).Scan(&countBefore); e != nil || countBefore != 0 {
		t.Fatal("preview mutated templates", e)
	}
	saveWire := boardTeamSaveWire{BoardID: board.ID, FrameID: id("a12"), TemplateID: id("a16"), Generation: board.Generation, Revision: 2, TeamID: 1, Name: "Actual team workflow", IncludeText: true, LayoutSHA256: reviewed.LayoutSHA256, Confirm: true}
	saveBody := func(v boardTeamSaveWire) string {
		raw, e := json.Marshal(v)
		if e != nil {
			t.Fatal(e)
		}
		return string(raw)
	}
	badSave := saveWire
	badSave.Confirm = false
	if wCapture = teamCall(teamSave, "POST", "", saveBody(badSave), token); wCapture.Code != 400 {
		t.Fatal("unconfirmed capture accepted", wCapture.Code)
	}
	badSave = saveWire
	badSave.LayoutSHA256 = noText.LayoutSHA256
	if wCapture = teamCall(teamSave, "POST", "", saveBody(badSave), token); wCapture.Code != 409 {
		t.Fatal("wrong preview digest accepted", wCapture.Code)
	}
	badSave = saveWire
	badSave.Revision--
	if wCapture = teamCall(teamSave, "POST", "", saveBody(badSave), token); wCapture.Code != 409 {
		t.Fatal("stale capture accepted", wCapture.Code)
	}
	wCapture = teamCall(teamSave, "POST", "", saveBody(saveWire), token)
	var meta visualboard.TeamTemplateMeta
	if wCapture.Code != 200 || json.Unmarshal(wCapture.Body.Bytes(), &meta) != nil || meta.ID != id("a16") || !meta.IncludeText || meta.Omitted {
		t.Fatal("actual explicit capture save", wCapture.Code, wCapture.Body.String())
	}
	wCapture = teamCall(teamSave, "POST", "", saveBody(saveWire), token)
	var captureRetry visualboard.TeamTemplateMeta
	if wCapture.Code != 200 || json.Unmarshal(wCapture.Body.Bytes(), &captureRetry) != nil || captureRetry != meta {
		t.Fatal("actual capture retry", wCapture.Code)
	}
	if e = pool.QueryRow(ctx, `SELECT count(*) FROM phara_board_team_templates WHERE source_board_id=$1::uuid`, string(board.ID)).Scan(&countBefore); e != nil || countBefore != 1 {
		t.Fatal("capture duplicate", e)
	}

	layout, e := single.ReadTeamTemplate(ctx, source, board.ID, board.Generation, 1, meta.ID)
	if e != nil || layout.LayoutSHA256 != reviewed.LayoutSHA256 || !reflect.DeepEqual(layout.Layout, reviewed.Layout) {
		t.Fatal("saved layout differs from preview", e)
	}
	q := visualboard.TeamTemplateTransfer{SourceBoardID: board.ID, TemplateID: meta.ID, SourceGeneration: board.Generation, SourceRevision: 2, TeamID: 1, LayoutSHA256: layout.LayoutSHA256, Operation: visualboard.OperationIdentity{Protocol: 1, BoardID: db.ID, Generation: db.Generation, BaseSeq: db.Revision, ClientID: id("a17"), OpID: id("a18")}, X: 50, Y: 50, FreshIDs: []visualboard.ID{id("a19"), id("a20"), id("a21"), id("a22")}, ShareIntoDestination: true}
	_, e = app.applyBoardTeamTransfer(reqForTransfer(2, tokens[3]), source, destination, q)
	if e == nil {
		t.Fatal("foreign cookie accepted")
	}
	// Run standalone picker against exact fixture source and destination with
	// same real cookie. Its deterministic request is subsequently replayed
	// by the HTTP and repository assertions below, not a second insertion.
	mux.Handle("GET /api/spaces/{space}/board/presentation", runtimeMux)
	mux.HandleFunc("GET /api/spaces/{space}/board/team-template/catalog", app.boardTeamTemplateHandler(true, teamCatalog))
	mux.HandleFunc("GET /api/spaces/{space}/board/team-template/read", app.boardTeamTemplateHandler(true, teamRead))
	mux.HandleFunc("POST /api/spaces/{space}/board/team-template/transfer", app.boardTeamTemplateHandler(true, teamTransfer))
	mux.HandleFunc("GET /api/spaces/{space}/board/team-template/preview-capture", app.boardTeamTemplateHandler(true, teamPreview))
	mux.HandleFunc("POST /api/spaces/{space}/board/team-template/save-capture", app.boardTeamTemplateHandler(true, teamSave))
	mux.HandleFunc("POST /api/spaces/{space}/board/team-template/withdraw", app.boardTeamTemplateHandler(true, teamWithdraw))

	// The malformed/stale transfer assertions below must precede the accepted
	// picker operation, so run the browser immediately before receipt replay.
	// Exercise the actual unregistered HTTP adapters with the migrated DB
	// and authenticated cookie, not a synthetic authorizer or fake UI.

	query := url.Values{"boardId": {string(board.ID)}, "generation": {fmt.Sprint(board.Generation)}, "teamId": {"1"}}
	w := teamCall(teamCatalog, "GET", "?"+query.Encode(), "", token)
	var listed struct {
		Items []visualboard.TeamTemplateCatalogEntry `json:"items"`
	}
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &listed) != nil || len(listed.Items) != 1 || listed.Items[0].Meta.ID != meta.ID || !listed.Items[0].CanWithdraw {
		t.Fatal("actual HTTP catalog", w.Code, w.Body.String())
	}
	query.Set("templateId", string(meta.ID))
	w = teamCall(teamRead, "GET", "?"+query.Encode(), "", token)
	var preview visualboard.TeamTemplate
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &preview) != nil || !reflect.DeepEqual(preview, layout) {
		t.Fatal("actual HTTP native preview", w.Code)
	}
	wire := boardTeamTransferWire{SourceBoardID: q.SourceBoardID, TemplateID: q.TemplateID, SourceGeneration: q.SourceGeneration, SourceRevision: q.SourceRevision, TeamID: q.TeamID, LayoutSHA256: preview.LayoutSHA256, DestinationSpaceID: destination.SpaceID, BoardID: q.Operation.BoardID, Protocol: q.Operation.Protocol, Generation: q.Operation.Generation, BaseSeq: &q.Operation.BaseSeq, ClientID: q.Operation.ClientID, OpID: q.Operation.OpID, X: &q.X, Y: &q.Y, FreshIDs: q.FreshIDs, ShareIntoDestination: true}
	bodyFor := func(v any) string {
		raw, e := json.Marshal(v)
		if e != nil {
			t.Fatal(e)
		}
		return string(raw)
	}
	transferBody := bodyFor(wire)
	wrongOrigin := httptest.NewRequest("POST", server.URL+"/fixture/team-template", strings.NewReader(transferBody))
	wrongOrigin.SetPathValue("space", "1")
	wrongOrigin.Header.Set("Content-Type", "application/json")
	wrongOrigin.Header.Set("Origin", "https://foreign.invalid")
	wrongOrigin.Header.Set("X-Phara-Account", "2")
	wrongOrigin.AddCookie(&http.Cookie{Name: app.cookieName("phara_session"), Value: token})
	w = httptest.NewRecorder()
	app.boardTeamTemplateHandler(true, teamTransfer).ServeHTTP(w, wrongOrigin)
	if w.Code != 403 {
		t.Fatal("cross-origin transfer accepted", w.Code)
	}

	for _, bad := range []string{strings.Replace(transferBody, `"shareIntoDestination":true`, `"shareIntoDestination":false`, 1), strings.TrimSuffix(transferBody, "}") + `,"sourceId":7}`, strings.TrimSuffix(transferBody, "}") + `,"teamId":1}`} {
		if w = teamCall(teamTransfer, "POST", "", bad, token); w.Code != 400 {
			t.Fatal("invalid HTTP transfer accepted", w.Code)
		}
	}
	staleWire := wire
	staleWire.SourceRevision--
	if w = teamCall(teamTransfer, "POST", "", bodyFor(staleWire), token); w.Code != 409 {
		t.Fatal("stale source revision accepted", w.Code)
	}
	dupeWire := wire
	dupeWire.FreshIDs = append([]visualboard.ID(nil), wire.FreshIDs...)
	dupeWire.FreshIDs[1] = dupeWire.FreshIDs[0]
	if w = teamCall(teamTransfer, "POST", "", bodyFor(dupeWire), token); w.Code != 400 {
		t.Fatal("duplicate fresh IDs accepted", w.Code)
	}
	badWire := wire
	badWire.LayoutSHA256 = strings.Repeat("a", 64)
	if w = teamCall(teamTransfer, "POST", "", bodyFor(badWire), token); w.Code != 409 {
		t.Fatal("bad digest accepted", w.Code)
	}
	if w = teamCall(teamTransfer, "POST", "", transferBody, tokens[3]); w.Code == 200 {
		t.Fatal("foreign HTTP cookie accepted")
	}
	teamBrowser := exec.CommandContext(ctx, "node", "deploy/load/visual-board-real-team-template.mjs")
	teamBrowser.Env = cmd.Env
	teamBrowser.Stdout = os.Stdout
	teamBrowser.Stderr = os.Stderr
	if e = teamBrowser.Run(); e != nil {
		t.Fatal("actual team picker", e)
	}
	w = teamCall(teamTransfer, "POST", "", transferBody, token)
	var ack visualboard.StructuralAck
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &ack) != nil || ack.Seq != db.Revision+1 || len(ack.Targets) != 4 {
		t.Fatal("actual HTTP cross-space decision", w.Code, w.Body.String())
	}
	w = teamCall(teamTransfer, "POST", "", transferBody, token)
	var retryAck visualboard.StructuralAck
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &retryAck) != nil || !reflect.DeepEqual(ack, retryAck) {
		t.Fatal("actual HTTP transfer receipt retry", w.Code)
	}

	// Destination grant revoked with source still current; prior receipt denied.
	run(`DELETE FROM phara_space_teams WHERE space_id=2 AND team_id=1`)
	_, e = app.applyBoardTeamTransfer(reqForTransfer(2, token), source, destination, q)
	if !errors.Is(e, visualboard.ErrForbidden) {
		t.Fatal("destination revoke", e)
	}
	run(`INSERT INTO phara_space_teams(space_id,team_id,role) VALUES(2,1,'editor'); DELETE FROM phara_team_members WHERE team_id=1 AND account_id=2`)
	_, e = app.applyBoardTeamTransfer(reqForTransfer(2, token), source, destination, q)
	if !errors.Is(e, visualboard.ErrForbidden) {
		t.Fatal("source team revoke", e)
	}
	run(`INSERT INTO phara_team_members(team_id,account_id) VALUES(1,2)`)
	catalog, e := single.ListTeamTemplates(ctx, source, board.ID, board.Generation, 1)
	if e != nil || len(catalog) != 1 || !catalog[0].CanWithdraw || catalog[0].Meta.ID != meta.ID {
		t.Fatal("actual authorized template catalog", e)
	}
	withdrawBody := bodyFor(boardTeamWithdrawWire{BoardID: board.ID, TemplateID: meta.ID, Generation: board.Generation, TeamID: 1, LayoutSHA256: catalog[0].LayoutSHA256, Confirm: true})
	if w = teamCall(teamWithdraw, "POST", "", withdrawBody, token); w.Code != 204 {
		t.Fatal("actual HTTP withdrawal", w.Code, w.Body.String())
	}
	if w = teamCall(teamWithdraw, "POST", "", withdrawBody, token); w.Code != 204 {
		t.Fatal("HTTP withdrawal retry", w.Code)
	}
	if w = teamCall(teamRead, "GET", "?"+query.Encode(), "", token); w.Code != 404 {
		t.Fatal("withdrawn HTTP preview", w.Code)
	}
	if w = teamCall(teamTransfer, "POST", "", transferBody, token); w.Code != 404 {
		t.Fatal("withdrawn HTTP transfer", w.Code)
	}
	catalog, e = single.ListTeamTemplates(ctx, source, board.ID, board.Generation, 1)
	if e != nil || len(catalog) != 0 {
		t.Fatal("withdrawn template remained listed", e)
	}
	_, e = app.applyBoardTeamTransfer(reqForTransfer(2, token), source, destination, q)
	if !errors.Is(e, visualboard.ErrForbidden) {
		t.Fatal("actual withdrawn template transfer/replay", e)
	}
	// Membership was restored before the authorized catalog/withdrawal
	// assertions. Revoke the exact cookie in a separate parameterized
	// statement and verify one affected row, not a multi-command Exec.
	tag, e := pool.Exec(ctx, `DELETE FROM phara_web_sessions WHERE token_hash=$1`, hashToken(token))
	if e != nil || tag.RowsAffected() != 1 {
		t.Fatal("expected exactly one fixture session revoked", e)
	}
	_, e = app.applyBoardTeamTransfer(reqForTransfer(2, token), source, destination, q)
	if !errors.Is(e, errBoardSession) {
		t.Fatal("session revoke", e)
	}
	e = pool.QueryRow(ctx, `SELECT (SELECT revision=2 FROM phara_visual_boards WHERE id=$1::uuid) AND (SELECT revision=1 FROM phara_visual_boards WHERE id=$2::uuid) AND (SELECT count(*)=3 FROM phara_board_objects WHERE board_id=$2::uuid AND deleted_at IS NULL) AND (SELECT count(*)=3 FROM phara_board_labels WHERE board_id=$2::uuid) AND (SELECT count(*)=1 FROM phara_board_lines WHERE board_id=$2::uuid AND from_object=$3::uuid AND to_object=$4::uuid) AND (SELECT count(*)=1 FROM phara_board_operations WHERE board_id=$2::uuid)`, string(board.ID), string(db.ID), string(q.FreshIDs[1]), string(q.FreshIDs[2])).Scan(&good)
	if e != nil || !good {
		t.Fatal("actual transfer destination proof", e)
	}
	t.Log("actual workspace cookie / team scope / cross-space atomic transfer and revoke proof PASS")
	// Independent real workspace-manager policy fixture, after existing
	// source transfer checks. Separate runtime gate is still OFF.
	if app.EnableVisualBoardComments(ctx) == nil || app.visualBoardCommentsEnabled {
		t.Fatal("missing comment/policy schema enabled runtime")
	}
	for _, name := range []string{"policy_history_schema_draft.sql", "comment_schema_draft.sql"} {
		raw, e := os.ReadFile(filepath.Join("internal", "visualboard", "sql", name))
		if e != nil {
			t.Fatal(e)
		}
		run(string(raw))
	}
	if e = app.EnableVisualBoardComments(ctx); e != nil {
		t.Fatal(e)
	}
	policyMux := http.NewServeMux()
	app.Register(policyMux)
	run(`INSERT INTO phara_spaces(name,owner_id) VALUES('Policy fixture',1); INSERT INTO phara_space_domains(space_id,domain) VALUES(3,'example.test'); INSERT INTO phara_space_teams(space_id,team_id,role) VALUES(3,1,'editor'),(3,2,'reader')`)
	ownerRaw := make([]byte, 32)
	ownerRaw[0] = 71
	ownerToken := base64.RawURLEncoding.EncodeToString(ownerRaw)
	editorRaw := make([]byte, 32)
	editorRaw[0] = 72
	editorToken := base64.RawURLEncoding.EncodeToString(editorRaw)
	readerRaw := make([]byte, 32)
	readerRaw[0] = 73
	readerToken := base64.RawURLEncoding.EncodeToString(readerRaw)
	run(`INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES($1,1,now()+interval '1 hour',true),($2,2,now()+interval '1 hour',true),($3,3,now()+interval '1 hour',true)`, hashToken(ownerToken), hashToken(editorToken), hashToken(readerToken))
	policyCall := func(method string, actor int, token string, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, server.URL+"/api/spaces/3/board/policy", strings.NewReader(body))
		r.SetPathValue("space", "3")
		r.Header.Set("Origin", server.URL)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Phara-Account", fmt.Sprint(actor))
		r.AddCookie(&http.Cookie{Name: app.cookieName("phara_session"), Value: token})
		w := httptest.NewRecorder()
		policyMux.ServeHTTP(w, r)
		return w
	}
	if w = policyCall("GET", 1, ownerToken, ""); w.Code != 404 {
		t.Fatal("management-only owner bypass", w.Code)
	}
	run(`INSERT INTO phara_team_members(team_id,account_id) VALUES(1,1)`)
	w = policyCall("GET", 1, ownerToken, "")
	var policy visualboard.PolicyState
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &policy) != nil || policy.Revision != 0 || policy.Enabled {
		t.Fatal("default policy", w.Code, w.Body.String())
	}
	if w = policyCall("GET", 2, editorToken, ""); w.Code != 404 {
		t.Fatal("nonmanager policy metadata", w.Code)
	}
	enabledBody := `{"expectedRevision":0,"enabled":true,"allowView":true,"allowComment":true,"allowEdit":false,"confirm":true}`
	if w = policyCall("PUT", 2, editorToken, enabledBody); w.Code != 404 {
		t.Fatal("editor policy change", w.Code)
	}
	w = policyCall("PUT", 1, ownerToken, enabledBody)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &policy) != nil || policy.Revision != 1 || !policy.AllowComment || policy.AllowEdit {
		t.Fatal("owner comment-only policy", w.Code, w.Body.String())
	}
	if w = policyCall("PUT", 1, ownerToken, enabledBody); w.Code != 409 {
		t.Fatal("stale policy CAS", w.Code)
	}
	editorScope := visualboard.Scope{AccountID: 2, SpaceID: 3}
	er, e := app.boardRepository(reqForTransfer(2, editorToken), editorScope)
	if e != nil {
		t.Fatal(e)
	}
	boardPage, e := er.ReadSnapshot(ctx, editorScope, visualboard.SnapshotRequest{Limit: 1})
	if e != nil || !boardPage.Access.CanComment || boardPage.Access.CanEdit {
		t.Fatal("actual editor comment-only permission", e, boardPage)
	}
	bp := boardPage.Board
	actualComment := visualboard.CommentRequest{BoardID: bp.ID, Generation: bp.Generation, OpID: id("b20"), ThreadID: id("b21"), Action: "create", Anchor: &visualboard.CommentAnchor{Point: &visualboard.CommentPoint{X: 1, Y: 1}}, Body: "Synthetic permitted comment"}
	commentCall := func(method, path, body string, actor int) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, server.URL+"/api/spaces/3/board/comments"+path, strings.NewReader(body))
		r.Header.Set("Origin", server.URL)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Phara-Account", fmt.Sprint(actor))
		r.AddCookie(&http.Cookie{Name: app.cookieName("phara_session"), Value: editorToken})
		w := httptest.NewRecorder()
		policyMux.ServeHTTP(w, r)
		return w
	}
	commentBody := bodyFor(map[string]any{"boardId": actualComment.BoardID, "generation": actualComment.Generation, "opId": actualComment.OpID, "threadId": actualComment.ThreadID, "action": actualComment.Action, "expectedRevision": actualComment.ExpectedRevision, "anchor": actualComment.Anchor, "body": actualComment.Body})
	if x := commentCall("POST", "", commentBody, 1); x.Code != 401 {
		t.Fatal("wrong comment actor", x.Code)
	}
	if x := commentCall("POST", "", commentBody, 2); x.Code != 200 {
		t.Fatal("actual registered comment", x.Code, x.Body.String())
	}
	if x := commentCall("POST", "", commentBody, 2); x.Code != 200 {
		t.Fatal("actual registered comment retry", x.Code)
	}
	commentQuery := fmt.Sprintf("?boardId=%s&generation=%d&limit=1", bp.ID, bp.Generation)
	if x := commentCall("GET", commentQuery, "", 2); x.Code != 200 {
		t.Fatal("actual comment page", x.Code)
	}
	workflow := visualboard.WorkflowTemplateRequest{Operation: visualboard.OperationIdentity{Protocol: 1, BoardID: bp.ID, Generation: bp.Generation, BaseSeq: 0, ClientID: id("b22"), OpID: id("b23")}, FrameID: id("b24"), FirstID: id("b25"), SecondID: id("b26"), ArrowID: id("b27")}
	if _, e = er.ApplyWorkflowTemplate(ctx, editorScope, workflow); !errors.Is(e, visualboard.ErrForbidden) {
		t.Fatal("edit policy bypass", e)
	}
	w = policyCall("PUT", 1, ownerToken, `{"expectedRevision":1,"enabled":true,"allowView":true,"allowComment":false,"allowEdit":true,"confirm":true}`)
	if w.Code != 200 {
		t.Fatal("edit-only policy", w.Code)
	}
	if x := commentCall("POST", "", commentBody, 2); x.Code != 404 {
		t.Fatal("registered comment receipt bypass", x.Code)
	}
	if x := commentCall("GET", commentQuery, "", 2); x.Code != 200 || !strings.Contains(x.Body.String(), `"canComment":false`) {
		t.Fatal("registered read-only comments", x.Code)
	}
	if _, e = er.ApplyWorkflowTemplate(ctx, editorScope, workflow); e != nil {
		t.Fatal("authorized workflow", e)
	}
	w = policyCall("PUT", 1, ownerToken, `{"expectedRevision":2,"enabled":false,"allowView":false,"allowComment":false,"allowEdit":false,"confirm":true}`)
	if w.Code != 200 {
		t.Fatal("disable policy", w.Code)
	}
	if _, e = er.ReadSnapshot(ctx, editorScope, visualboard.SnapshotRequest{Limit: 1}); !errors.Is(e, visualboard.ErrForbidden) {
		t.Fatal("disabled policy view", e)
	}
	if _, e = er.ApplyWorkflowTemplate(ctx, editorScope, workflow); !errors.Is(e, visualboard.ErrForbidden) {
		t.Fatal("disabled policy receipt replay", e)
	}
	e = pool.QueryRow(ctx, `SELECT (SELECT count(*)=3 FROM phara_board_policy_history WHERE space_id=3) AND (SELECT count(*)=3 FROM phara_audit_events WHERE space_id=3 AND actor_id=1 AND action='board.policy.set') AND (SELECT count(*)=3 FROM phara_board_objects WHERE board_id=$1::uuid) AND (SELECT revision=1 FROM phara_visual_boards WHERE id=$1::uuid)`, string(bp.ID)).Scan(&good)
	if e != nil || !good {
		t.Fatal("actual policy audit and retained Board history", e)
	}
	if x := commentCall("GET", commentQuery, "", 2); x.Code != 404 {
		t.Fatal("registered revoked comments", x.Code)
	}
	t.Log("actual registered workspace owner MFA/member policy authority, independent comment/edit and immutable policy/audit history PASS")
	mux.Handle("GET /api/spaces/{space}/board/policy", policyMux)
	mux.Handle("PUT /api/spaces/{space}/board/policy", policyMux)
	mux.Handle("GET /api/spaces/{space}/board/comments", policyMux)
	mux.Handle("POST /api/spaces/{space}/board/comments", policyMux)
	policyBrowser := exec.CommandContext(ctx, "node", "deploy/load/visual-board-real-policy.mjs")
	policyBrowser.Env = cmd.Env
	policyBrowser.Stdout = os.Stdout
	policyBrowser.Stderr = os.Stderr
	if e = policyBrowser.Run(); e != nil {
		t.Fatal("actual policy/comments browser", e)
	}
	// Live startup remains OFF/missing-schema here. Enable only this disposable DB.
	if app.EnableVisualBoardLive(ctx) == nil || app.visualBoardLiveHandler != nil {
		t.Fatal("live enabled without epoch draft schema")
	}
	raw, e = os.ReadFile(filepath.Join("internal", "visualboard", "sql", "runtime_authority_schema_draft.sql"))
	if e != nil {
		t.Fatal(e)
	}
	run(string(raw))
	w = policyCall("GET", 1, ownerToken, "")
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &policy) != nil || policy.Enabled {
		t.Fatal("expected browser disabled policy", w.Code)
	}
	w = policyCall("PUT", 1, ownerToken, fmt.Sprintf(`{"expectedRevision":%d,"enabled":true,"allowView":true,"allowComment":false,"allowEdit":true,"confirm":true}`, policy.Revision))
	if w.Code != 200 {
		t.Fatal("runtime fixture edit policy", w.Code)
	}
	if e = app.EnableVisualBoardLive(ctx); e != nil {
		t.Fatal(e)
	}
	liveMux := http.NewServeMux()
	app.Register(liveMux)
	sessionReq := httptest.NewRequest("GET", server.URL+"/api/auth/session", nil)
	sessionReq.AddCookie(&http.Cookie{Name: app.cookieName("phara_session"), Value: editorToken})
	sessionResp := httptest.NewRecorder()
	liveMux.ServeHTTP(sessionResp, sessionReq)
	if sessionResp.Code != 200 || !strings.Contains(sessionResp.Body.String(), `"visualBoardLiveEnabled":true`) || !strings.Contains(sessionResp.Body.String(), `"visualBoardRootCreateEnabled":true`) || !strings.Contains(sessionResp.Body.String(), `"visualBoardRootLabelEnabled":true`) || !strings.Contains(sessionResp.Body.String(), `"visualBoardRootDeleteEnabled":true`) || !strings.Contains(sessionResp.Body.String(), `"visualBoardConnectorCreateEnabled":true`) || !strings.Contains(sessionResp.Body.String(), `"visualBoardConnectorMutationEnabled":true`) || !strings.Contains(sessionResp.Body.String(), `"visualBoardConnectorReanchorEnabled":true`) {
		t.Fatal("live capability missing", sessionResp.Code)
	}
	mux.Handle("POST /api/spaces/{space}/board/live", liveMux)
	generic := httptest.NewRecorder()
	genericReq := httptest.NewRequest("POST", server.URL+"/api/spaces/3/board/ops", nil)
	liveMux.ServeHTTP(generic, genericReq)
	if generic.Code != 404 {
		t.Fatal("generic production mutation registered", generic.Code)
	}
	liveBrowser := exec.CommandContext(ctx, "node", "deploy/load/visual-board-real-live-runtime.mjs")
	liveBrowser.Env = cmd.Env
	liveBrowser.Stdout = os.Stdout
	liveBrowser.Stderr = os.Stderr
	if e = liveBrowser.Run(); e != nil {
		t.Fatal("actual runtime fenced browser", e)
	}
	var x, y, width, height float64
	var rev, receipts int
	e = pool.QueryRow(ctx, `SELECT x,y,width,height,revision,(SELECT count(*) FROM phara_board_operations WHERE board_id=$1::uuid) FROM phara_board_objects WHERE board_id=$1::uuid AND id=$2::uuid`, string(bp.ID), string(workflow.FirstID)).Scan(&x, &y, &width, &height, &rev, &receipts)
	if e != nil || x != 70 || y != 100 || width != 225 || height != 115 || rev != 3 || receipts != 16 {
		t.Fatal("actual runtime geometry/receipt proof", x, y, width, height, rev, receipts, e)
	}
	var roots, kinds, labels, lines int
	e = pool.QueryRow(ctx, `SELECT count(*),count(DISTINCT kind),(SELECT count(*) FROM phara_board_labels WHERE board_id=$1::uuid),(SELECT count(*) FROM phara_board_lines WHERE board_id=$1::uuid) FROM phara_board_objects WHERE board_id=$1::uuid AND parent_id IS NULL AND id<>$2::uuid AND ((kind IN('frame','shape') AND revision=1) OR (kind IN('sticky','text') AND revision=2)) AND deleted_at IS NULL`, string(bp.ID), string(workflow.FrameID)).Scan(&roots, &kinds, &labels, &lines)
	if e != nil || roots != 3 || kinds != 3 || labels != 5 || lines != 3 {
		t.Fatal("actual runtime fresh roots / literal label counts", roots, kinds, labels, lines, e)
	}
	var literalCount int
	e = pool.QueryRow(ctx, `SELECT count(*) FROM phara_board_labels l JOIN phara_board_objects o ON o.board_id=l.board_id AND o.id=l.object_id WHERE l.board_id=$1::uuid AND o.parent_id IS NULL AND o.revision=2 AND ((o.kind='sticky' AND l.label='Literal <img> & CAS' AND l.color='sand') OR (o.kind='text' AND l.label='Root native text CAS' AND l.color='slate'))`, string(bp.ID)).Scan(&literalCount)
	if e != nil || literalCount != 2 {
		t.Fatal("actual runtime literal label CAS proof", literalCount, e)
	}
	var connectorCount int
    e = pool.QueryRow(ctx, `SELECT count(*) FROM phara_board_lines l WHERE l.board_id=$1::uuid AND ((l.revision=3 AND l.deleted_at IS NOT NULL AND l.from_object=$2::uuid AND l.from_side='top' AND l.to_object=$3::uuid AND l.to_side='bottom' AND l.color='mint' AND NOT l.arrow AND (SELECT count(*) FROM phara_board_operation_targets t WHERE t.board_id=l.board_id AND t.object_id=l.id AND ((t.object_revision=1 AND t.action='created') OR (t.object_revision=2 AND t.action='updated') OR (t.object_revision=3 AND t.action='deleted')))=3) OR (l.revision=3 AND l.deleted_at IS NULL AND l.from_object=$2::uuid AND l.from_side='top' AND l.to_side='bottom' AND l.color='rose' AND NOT l.arrow AND EXISTS(SELECT 1 FROM phara_board_objects t WHERE t.board_id=l.board_id AND t.id=l.to_object AND t.kind='text' AND t.parent_id IS NULL) AND (SELECT count(*) FROM phara_board_operation_targets t WHERE t.board_id=l.board_id AND t.object_id=l.id AND ((t.object_revision=1 AND t.action='created') OR (t.object_revision IN (2,3) AND t.action='updated')))=3))`, string(bp.ID), string(workflow.FrameID), string(workflow.FirstID)).Scan(&connectorCount)
	if e != nil || connectorCount != 2 { t.Fatal("actual live connector line/receipt proof", connectorCount, e) }
	var deletedRootCount int
	e = pool.QueryRow(ctx, `SELECT count(*) FROM phara_board_objects WHERE board_id=$1::uuid AND kind='shape' AND parent_id IS NULL AND revision=2 AND deleted_at IS NOT NULL AND width=80 AND height=60`, string(bp.ID)).Scan(&deletedRootCount)
	if e != nil || deletedRootCount != 1 {
		t.Fatal("actual blank root tombstone proof", deletedRootCount, e)
	}

}
