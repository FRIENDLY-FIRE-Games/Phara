package auth

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/visualboard"
)

// Same owned hosted Unix socket fixture, independent synthetic schema and real
// narrow source adapter SQL. No production migration or API registration.
func TestBoardReferenceHostedDraft(t *testing.T) {
	socket, database := os.Getenv("PHARA_BOARD_BROWSER_SOCKET"), os.Getenv("PHARA_BOARD_BROWSER_DB")
	if socket == "" && database == "" {
		t.Skip("explicit isolated hosted reference fixture")
	}
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || !regexp.MustCompile(`^/tmp/phara-board-browser\.[A-Za-z0-9]{8}/socket$`).MatchString(socket) || !regexp.MustCompile(`^phara_visual_board_browser_[0-9a-f]{12}$`).MatchString(database) {
		t.Fatal("refuse non-fixture database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cfg, e := pgxpool.ParseConfig("host=" + socket + " port=55689 user=phara password=fixture dbname=" + database + " sslmode=disable")
	if e != nil {
		t.Fatal(e)
	}
	cfg.MaxConns = 4
	cfg.ConnConfig.RuntimeParams["search_path"] = "visualboard_reference_fixture,pg_catalog"
	pool, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer pool.Close()
	var safe bool
	e = pool.QueryRow(ctx, `SELECT current_database()=$1 AND inet_server_addr() IS NULL AND inet_server_port() IS NULL AND current_setting('listen_addresses')='' AND to_regclass('public.phara_spaces') IS NULL AND to_regclass('public.phara_accounts') IS NULL AND NOT EXISTS(SELECT 1 FROM pg_namespace WHERE nspname='visualboard_reference_fixture')`, database).Scan(&safe)
	if e != nil || !safe {
		t.Fatal("fixture identity refused", e)
	}
	run := func(query string, args ...any) {
		t.Helper()
		if _, e := pool.Exec(ctx, query, args...); e != nil {
			t.Fatal(e)
		}
	}
	run(`CREATE SCHEMA visualboard_reference_fixture; CREATE TABLE phara_spaces(id bigint PRIMARY KEY); CREATE TABLE phara_accounts(id bigint PRIMARY KEY,active boolean NOT NULL,human boolean NOT NULL); CREATE TABLE fixture_board_members(space_id bigint,account_id bigint,role text,PRIMARY KEY(space_id,account_id)); CREATE TABLE fixture_source_members(space_id bigint,account_id bigint,role text,PRIMARY KEY(space_id,account_id)); CREATE VIEW phara_space_member_access AS SELECT * FROM fixture_source_members; INSERT INTO phara_spaces VALUES(1),(2); INSERT INTO phara_accounts VALUES(7,true,true),(8,true,true),(9,true,true),(10,true,false); INSERT INTO fixture_board_members VALUES(1,7,'reader'),(1,8,'editor'),(2,9,'editor'),(1,10,'editor'); INSERT INTO fixture_source_members SELECT * FROM fixture_board_members;
 CREATE TABLE phara_task_spaces(space_id bigint PRIMARY KEY,code text); CREATE TABLE phara_task_statuses(space_id bigint,id bigint,name text,is_completed boolean,PRIMARY KEY(space_id,id)); CREATE TABLE phara_tasks(id bigint PRIMARY KEY,space_id bigint,title text,version bigint,number bigint,status_id bigint,archived boolean,description text); INSERT INTO phara_task_spaces VALUES(1,'BOARD'),(2,'SECRET'); INSERT INTO phara_task_statuses VALUES(1,1,'Todo',false),(1,2,'Done',true),(2,1,'Private status',false); INSERT INTO phara_tasks VALUES(101,1,'Visible task',1,27,1,false,'PRIVATE BODY'),(102,2,'FOREIGN TASK TITLE',1,13,1,false,'FOREIGN BODY');
 CREATE TABLE phara_documents(id bigint PRIMARY KEY,space_id bigint,version bigint); CREATE TABLE phara_document_versions(document_id bigint,version bigint,title text,body jsonb,PRIMARY KEY(document_id,version)); CREATE TABLE phara_document_drafts(document_id bigint,author_id bigint,title text); INSERT INTO phara_documents VALUES(201,1,1),(202,1,0),(203,2,1); INSERT INTO phara_document_versions VALUES(201,1,'Published title','{}'),(203,1,'FOREIGN DOC TITLE','{}'); INSERT INTO phara_document_drafts VALUES(201,8,'PRIVATE OWN DRAFT'),(202,8,'UNPUBLISHED TITLE')`)
	raw, e := os.ReadFile(filepath.Join("internal", "visualboard", "sql", "schema_draft.sql"))
	if e != nil {
		t.Fatal(e)
	}
	run(string(raw))
	run(`INSERT INTO phara_board_policy(space_id,enabled,allow_view,allow_edit,allow_cross_space_references) VALUES(1,true,true,true,true),(2,true,true,true,true)`)
	authorize := func(ctx context.Context, tx pgx.Tx, s visualboard.Scope) (visualboard.Viewer, error) {
		v := visualboard.Viewer{AccountID: s.AccountID, SpaceID: s.SpaceID}
		e := tx.QueryRow(ctx, `SELECT active,human FROM phara_accounts WHERE id=$1 FOR SHARE`, s.AccountID).Scan(&v.Active, &v.Human)
		if e != nil {
			return v, e
		}
		e = tx.QueryRow(ctx, `SELECT role FROM fixture_board_members WHERE space_id=$1 AND account_id=$2 FOR SHARE`, s.SpaceID, s.AccountID).Scan(&v.Role)
		if errors.Is(e, pgx.ErrNoRows) {
			e = visualboard.ErrForbidden
		}
		return v, e
	}
	repo, e := visualboard.NewRepository(pool, authorize)
	if e != nil {
		t.Fatal(e)
	}
	editor := visualboard.Scope{AccountID: 8, SpaceID: 1}
	reader := visualboard.Scope{AccountID: 7, SpaceID: 1}
	board, e := repo.Open(ctx, editor)
	if e != nil {
		t.Fatal(e)
	}
	// Test-only fixture seeds binding rows. There is intentionally no create API.
	run(`UPDATE phara_visual_boards SET revision=1 WHERE id=$1::uuid`, string(board.ID))
	board.Revision = 1
	type fixture struct {
		object, slot  visualboard.ID
		kind          string
		space, target int64
	}
	rows := []fixture{{"10000000-0000-4000-8000-000000000801", "10000000-0000-4000-8000-000000000901", "task", 1, 101}, {"10000000-0000-4000-8000-000000000802", "10000000-0000-4000-8000-000000000902", "document", 1, 201}, {"10000000-0000-4000-8000-000000000803", "10000000-0000-4000-8000-000000000903", "document", 1, 202}, {"10000000-0000-4000-8000-000000000804", "10000000-0000-4000-8000-000000000904", "task", 2, 102}, {"10000000-0000-4000-8000-000000000805", "10000000-0000-4000-8000-000000000905", "document", 1, 203}, {"10000000-0000-4000-8000-000000000806", "10000000-0000-4000-8000-000000000906", "task", 1, 999}}
	for i, f := range rows {
		run(`INSERT INTO phara_board_objects(board_id,id,kind,revision,x,y,width,height,rotation,reference_slot) VALUES($1::uuid,$2::uuid,'reference',1,$4,$5,150,90,0,$3::uuid);`, string(board.ID), string(f.object), string(f.slot), float64(-350+(i%3)*230), float64(-110+(i/3)*180))
		if f.target != 999 {
			run(`INSERT INTO phara_board_references(board_id,object_id,slot,source_kind,source_space_id,target_id) VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5,$6)`, string(board.ID), string(f.object), string(f.slot), f.kind, f.space, f.target)
		}
	}
	calls := 0
	lookup := func(ctx context.Context, tx pgx.Tx, v visualboard.Viewer, s visualboard.SourceBinding) (visualboard.LinkedSource, error) {
		calls++
		return boardReferenceSource(ctx, tx, v, s)
	}
	request := func(i int) visualboard.ReferenceReadRequest {
		return visualboard.ReferenceReadRequest{BoardID: board.ID, Generation: board.Generation, BoardRevision: board.Revision, ObjectID: rows[i].object, ObjectRevision: 1}
	}
	read := func(s visualboard.Scope, i int) visualboard.LinkedReferenceView {
		t.Helper()
		v, e := repo.ReadLinkedReference(ctx, s, request(i), lookup)
		if e != nil {
			t.Fatal(e)
		}
		raw, _ := json.Marshal(v)
		for _, secret := range []string{string(rows[i].slot), "PRIVATE BODY", "PRIVATE OWN DRAFT", "FOREIGN TASK TITLE", "FOREIGN DOC TITLE", "UNPUBLISHED TITLE"} {
			if strings.Contains(string(raw), secret) {
				t.Fatal("private reference projection leak")
			}
		}
		return v
	}
	hidden := func(s visualboard.Scope, i int) {
		t.Helper()
		v := read(s, i)
		if v.Available || v.Target != nil {
			t.Fatal("hidden reference resolved")
		}
	}
	a := read(reader, 0)
	if !a.Available || a.Target.Title != "Visible task" || a.Target.Task.Number != "BOARD-27" || a.Target.Task.Status != "Todo" || a.Target.CanEditSource || a.Target.TargetID != 101 {
		t.Fatal("reader task projection", a)
	}
	a = read(editor, 0)
	if !a.Target.CanEditSource {
		t.Fatal("editor source edit capability absent")
	}
	d := read(editor, 1)
	if !d.Available || d.Target.Title != "Published title" || d.Target.CanEditSource || d.Target.Task != nil {
		t.Fatal("published document projection", d)
	}
	hidden(editor, 2)
	before := calls
	hidden(editor, 3)
	if calls != before {
		t.Fatal("cross-space binding consulted target lookup")
	}
	hidden(editor, 4)
	before = calls
	hidden(editor, 5)
	if calls != before {
		t.Fatal("missing binding consulted target")
	}
	testLinkedCanvasBrowser(t, ctx, pool, authorize)
	// The browser fixture changes only these exact synthetic source rows. Restore
	// its baseline for the independent repository assertions below, not user data.
	run(`UPDATE phara_tasks SET title='Visible task',version=1,status_id=1 WHERE id=101; INSERT INTO fixture_source_members VALUES(1,7,'reader')`)
	run(`UPDATE phara_tasks SET title='Renamed task',version=2,status_id=2 WHERE id=101`)
	a = read(reader, 0)
	if a.Target.Title != "Renamed task" || a.Target.Version != 2 || a.Target.Task.Status != "Done" || !a.Target.Task.Completed || a.BoardRevision != 1 {
		t.Fatal("live source refresh", a)
	}
	run(`INSERT INTO phara_document_versions VALUES(201,2,'Updated publication','{}'); UPDATE phara_documents SET version=2 WHERE id=201`)
	d = read(reader, 1)
	if d.Target.Title != "Updated publication" || d.Target.Version != 2 || d.BoardRevision != 1 {
		t.Fatal("live publication refresh", d)
	}
	run(`UPDATE phara_tasks SET archived=true WHERE id=101`)
	a = read(editor, 0)
	if !a.Target.Task.Archived || a.Target.CanEditSource {
		t.Fatal("archived edit capability")
	}
	run(`DELETE FROM fixture_source_members WHERE account_id=7 AND space_id=1`)
	hidden(reader, 0)
	hidden(reader, 1)
	run(`INSERT INTO fixture_source_members VALUES(1,7,'reader')`)
	before = calls
	for _, s := range []visualboard.Scope{{AccountID: 9, SpaceID: 2}, {AccountID: 10, SpaceID: 1}} {
		_, e = repo.ReadLinkedReference(ctx, s, request(0), lookup)
		if !errors.Is(e, visualboard.ErrForbidden) {
			t.Fatal("foreign board scope admitted", e)
		}
	}
	if calls != before {
		t.Fatal("board-denied caller touched source")
	}
	q := request(0)
	q.Generation++
	_, e = repo.ReadLinkedReference(ctx, reader, q, lookup)
	if !errors.Is(e, visualboard.ErrConflict) {
		t.Fatal("stale generation", e)
	}
	q = request(0)
	q.BoardRevision++
	_, e = repo.ReadLinkedReference(ctx, reader, q, lookup)
	if !errors.Is(e, visualboard.ErrConflict) {
		t.Fatal("stale board", e)
	}
	run(`DELETE FROM phara_tasks WHERE id=101; DELETE FROM phara_document_versions WHERE document_id=201; UPDATE phara_documents SET version=0 WHERE id=201`)
	hidden(editor, 0)
	hidden(editor, 1)
	run(`UPDATE phara_board_objects SET deleted_at=now() WHERE board_id=$1::uuid AND id=$2::uuid`, string(board.ID), string(rows[0].object))
	_, e = repo.ReadLinkedReference(ctx, editor, request(0), lookup)
	if !errors.Is(e, visualboard.ErrForbidden) {
		t.Fatal("deleted reference admitted", e)
	}
	run(`UPDATE phara_accounts SET active=false WHERE id=7`)
	_, e = repo.ReadLinkedReference(ctx, reader, request(1), lookup)
	if !errors.Is(e, visualboard.ErrForbidden) {
		t.Fatal("deactivated reader", e)
	}
	t.Log("actual Board source ACL, task status/title refresh and published-only document projection PASS")
}

func testLinkedCanvasBrowser(t *testing.T, ctx context.Context, pool *pgxpool.Pool, authorize visualboard.WorkspaceAuthorizer) {
	t.Helper()
	const token = "synthetic-linked-reader"
	digest := sha256.Sum256([]byte(token))
	if _, e := pool.Exec(ctx, `CREATE TABLE fixture_reference_sessions(account_id bigint PRIMARY KEY,token_hash bytea NOT NULL)`); e != nil {
		t.Fatal(e)
	}
	if _, e := pool.Exec(ctx, `INSERT INTO fixture_reference_sessions VALUES(7,$1)`, digest[:]); e != nil {
		t.Fatal(e)
	}
	session := func(r *http.Request) bool { c, e := r.Cookie("fixture-session"); return e == nil && c.Value == token }
	auth := func(w http.ResponseWriter, r *http.Request) (browserSession, bool) {
		if !session(r) {
			invalidCredentials(w)
			return browserSession{}, false
		}
		var account int64
		e := pool.QueryRow(r.Context(), `SELECT a.id FROM phara_accounts a JOIN fixture_reference_sessions s ON s.account_id=a.id WHERE a.id=7 AND a.active AND a.human AND s.token_hash=$1`, digest[:]).Scan(&account)
		if e != nil {
			invalidCredentials(w)
			return browserSession{}, false
		}
		return browserSession{ID: account}, true
	}
	repository := func(r *http.Request, scope visualboard.Scope) (*visualboard.Repository, error) {
		if !session(r) || scope.AccountID != 7 {
			return nil, errBoardSession
		}
		return visualboard.NewRepository(pool, func(ctx context.Context, tx pgx.Tx, s visualboard.Scope) (visualboard.Viewer, error) {
			if s != scope {
				return visualboard.Viewer{}, visualboard.ErrForbidden
			}
			v, e := authorize(ctx, tx, s)
			if e != nil {
				return v, e
			}
			var id int64
			e = tx.QueryRow(ctx, `SELECT account_id FROM fixture_reference_sessions WHERE account_id=$1 AND token_hash=$2 FOR SHARE`, s.AccountID, digest[:]).Scan(&id)
			if errors.Is(e, pgx.ErrNoRows) {
				e = errBoardSession
			}
			return v, e
		})
	}
	mux := http.NewServeMux()
	server := httptest.NewUnstartedServer(mux)
	server.StartTLS()
	defer server.Close()
	origin := server.URL
	mux.HandleFunc("GET /api/spaces/{space}/board/snapshot", boardSnapshotHTTP(true, origin, auth, func(r *http.Request, s visualboard.Scope, q visualboard.SnapshotRequest) (visualboard.SnapshotPage, error) {
		repo, e := repository(r, s)
		if e != nil {
			return visualboard.SnapshotPage{}, e
		}
		return repo.ReadSnapshot(r.Context(), s, q)
	}))
	mux.HandleFunc("GET /api/spaces/{space}/board/reference", boardReferenceHTTP(true, origin, auth, func(r *http.Request, s visualboard.Scope, q visualboard.ReferenceReadRequest) (visualboard.LinkedReferenceView, error) {
		repo, e := repository(r, s)
		if e != nil {
			return visualboard.LinkedReferenceView{}, e
		}
		return repo.ReadLinkedReference(r.Context(), s, q, boardReferenceSource)
	}))
	control := func(query string, args ...any) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			origins := r.Header.Values("Origin")
			if len(origins) != 1 || origins[0] != origin {
				http.Error(w, "fixture", 403)
				return
			}
			account, ok := auth(w, r)
			if !ok {
				return
			}
			if account.ID != 7 {
				http.Error(w, "fixture", 403)
				return
			}
			tag, e := pool.Exec(r.Context(), query, args...)
			if e != nil || tag.RowsAffected() != 1 {
				http.Error(w, "fixture", 500)
				return
			}
			w.WriteHeader(204)
		}
	}
	mux.HandleFunc("POST /fixture/rename-task", control(`UPDATE phara_tasks SET title='Browser refreshed task',version=2,status_id=2 WHERE id=101 AND space_id=1`))
	mux.HandleFunc("POST /fixture/revoke-source", control(`DELETE FROM fixture_source_members WHERE account_id=7 AND space_id=1`))
	mux.HandleFunc("POST /fixture/revoke-session", control(`DELETE FROM fixture_reference_sessions WHERE account_id=7 AND token_hash=$1`, digest[:]))
	cmd := exec.CommandContext(ctx, "node", "deploy/load/visual-board-real-references.mjs")
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"), "PHARA_BOARD_REFERENCE_ORIGIN=" + origin, "PHARA_BOARD_REFERENCE_HOSTED=1", "GITHUB_ACTIONS=true", "RUNNER_ENVIRONMENT=github-hosted"}
	for _, k := range []string{"PHARA_LOAD_BROWSER", "PLAYWRIGHT_BROWSERS_PATH"} {
		if value := os.Getenv(k); value != "" {
			cmd.Env = append(cmd.Env, k+"="+value)
		}
	}
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if e := cmd.Run(); e != nil {
		t.Fatal("linked Canvas fixture", e)
	}
	var sourceAccess, sessionActive bool
	var version int64
	e := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM fixture_source_members WHERE space_id=1 AND account_id=7),EXISTS(SELECT 1 FROM fixture_reference_sessions WHERE account_id=7),(SELECT version FROM phara_tasks WHERE id=101)`).Scan(&sourceAccess, &sessionActive, &version)
	if e != nil || sourceAccess || sessionActive || version != 2 {
		t.Fatal("linked Canvas fixture final source/session state")
	}
	t.Log("actual linked Canvas HTTPS/PG task and published document projection + refresh/revoke PASS")
}
