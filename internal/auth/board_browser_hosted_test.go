package auth

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/visualboard"
)

// Real unregistered HTTP + PostgreSQL + hosted browser. Synthetic cookie
// enrollment and membership tables only: not production login/migration.
func TestBoardBrowserHostedDraft(t *testing.T) {
	socket := os.Getenv("PHARA_BOARD_BROWSER_SOCKET")
	database := os.Getenv("PHARA_BOARD_BROWSER_DB")
	if socket == "" && database == "" {
		t.Skip("explicit isolated hosted browser fixture")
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
	cfg.ConnConfig.RuntimeParams["search_path"] = "visualboard_browser_fixture,pg_catalog"
	pool, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer pool.Close()
	var safe bool
	e = pool.QueryRow(ctx, `SELECT current_database()=$1 AND inet_server_addr() IS NULL AND inet_server_port() IS NULL AND current_setting('listen_addresses')='' AND to_regclass('public.phara_spaces') IS NULL AND to_regclass('public.phara_accounts') IS NULL AND NOT EXISTS(SELECT 1 FROM pg_namespace WHERE nspname='visualboard_browser_fixture')`, database).Scan(&safe)
	if e != nil || !safe {
		t.Fatal("fixture identity refused", e)
	}
	run := func(query string, args ...any) {
		t.Helper()
		if _, e := pool.Exec(ctx, query, args...); e != nil {
			t.Fatal(e)
		}
	}
	run(`CREATE SCHEMA visualboard_browser_fixture; CREATE TABLE phara_spaces(id bigint PRIMARY KEY); CREATE TABLE phara_accounts(id bigint PRIMARY KEY,active boolean NOT NULL); CREATE TABLE fixture_members(space_id bigint REFERENCES phara_spaces(id),account_id bigint REFERENCES phara_accounts(id),role text NOT NULL,PRIMARY KEY(space_id,account_id)); CREATE TABLE fixture_sessions(account_id bigint REFERENCES phara_accounts(id),token_hash bytea PRIMARY KEY); INSERT INTO phara_spaces VALUES(1),(2); INSERT INTO phara_accounts VALUES(7,true),(8,true),(9,true); INSERT INTO fixture_members VALUES(1,7,'reader'),(1,8,'editor'),(2,9,'editor')`)
	for _, name := range []string{"schema_draft.sql", "presentation_schema_draft.sql", "comment_schema_draft.sql", "version_schema_draft.sql"} {
		raw, e := os.ReadFile(filepath.Join("internal", "visualboard", "sql", name))
		if e != nil {
			t.Fatal(e)
		}
		run(string(raw))
	}
	run(`INSERT INTO phara_board_policy(space_id,enabled,allow_view,allow_comment,allow_edit) VALUES(1,true,true,true,true),(2,true,true,true,true)`)
	identities := map[string]int64{"synthetic-reader": 7, "synthetic-editor": 8, "synthetic-foreign": 9}
	for token, account := range identities {
		digest := sha256.Sum256([]byte(token))
		run(`INSERT INTO fixture_sessions VALUES($1,$2)`, account, digest[:])
	}
	getViewer := func(ctx context.Context, tx pgx.Tx, scope visualboard.Scope, token string) (visualboard.Viewer, error) {
		digest := sha256.Sum256([]byte(token))
		var account int64
		var role string
		e := tx.QueryRow(ctx, `SELECT a.id FROM phara_accounts a JOIN fixture_sessions s ON s.account_id=a.id WHERE a.active AND a.id=$1 AND s.token_hash=$2 FOR SHARE OF a,s`, scope.AccountID, digest[:]).Scan(&account)
		if errors.Is(e, pgx.ErrNoRows) {
			return visualboard.Viewer{}, errBoardSession
		}
		if e != nil {
			return visualboard.Viewer{}, e
		}
		e = tx.QueryRow(ctx, `SELECT role FROM fixture_members WHERE space_id=$1 AND account_id=$2 FOR SHARE`, scope.SpaceID, scope.AccountID).Scan(&role)
		if errors.Is(e, pgx.ErrNoRows) {
			return visualboard.Viewer{}, visualboard.ErrForbidden
		}
		if e != nil {
			return visualboard.Viewer{}, e
		}
		return visualboard.Viewer{AccountID: account, SpaceID: scope.SpaceID, Role: visualboard.Role(role), Active: true, Human: true}, nil
	}
	seed, e := visualboard.NewRepository(pool, func(ctx context.Context, tx pgx.Tx, scope visualboard.Scope) (visualboard.Viewer, error) {
		return getViewer(ctx, tx, scope, "synthetic-editor")
	})
	if e != nil {
		t.Fatal(e)
	}
	editor := visualboard.Scope{AccountID: 8, SpaceID: 1}
	board, e := seed.Open(ctx, editor)
	if e != nil {
		t.Fatal(e)
	}
	object := visualboard.ID("10000000-0000-4000-8000-000000000701")
	_, e = seed.Apply(ctx, editor, visualboard.StructuralRequest{Operation: visualboard.OperationIdentity{Protocol: 1, BoardID: board.ID, Generation: board.Generation, BaseSeq: board.Revision, ClientID: visualboard.ID(fixtureClientID), OpID: visualboard.ID(fixtureOpID)}, Changes: []visualboard.StructuralChange{{Action: visualboard.Created, ID: object, Kind: visualboard.Sticky, Geometry: visualboard.Geometry{X: -150, Y: -80, Width: 160, Height: 100}}}})
	if e != nil {
		t.Fatal(e)
	}
	versionID := visualboard.ID("10000000-0000-4000-8000-000000000702")
	saved, e := seed.SaveNamedVersion(ctx, editor, visualboard.NamedVersionRequest{BoardID: board.ID, Generation: board.Generation, Revision: 1, VersionID: versionID, Name: "Initial native layout"})
	if e != nil || saved.Revision != 1 {
		t.Fatal("seed immutable version", e)
	}
	cookie := func(r *http.Request) (string, bool) {
		c, e := r.Cookie("fixture-session")
		if e != nil {
			return "", false
		}
		_, ok := identities[c.Value]
		return c.Value, ok
	}
	auth := func(w http.ResponseWriter, r *http.Request) (browserSession, bool) {
		token, ok := cookie(r)
		if !ok {
			invalidCredentials(w)
			return browserSession{}, false
		}
		digest := sha256.Sum256([]byte(token))
		var account int64
		e := pool.QueryRow(r.Context(), `SELECT a.id FROM phara_accounts a JOIN fixture_sessions s ON s.account_id=a.id WHERE a.active AND a.id=$1 AND s.token_hash=$2`, identities[token], digest[:]).Scan(&account)
		if e != nil {
			invalidCredentials(w)
			return browserSession{}, false
		}
		return browserSession{ID: account}, true
	}
	repository := func(r *http.Request, scope visualboard.Scope) (*visualboard.Repository, error) {
		token, ok := cookie(r)
		if !ok || identities[token] != scope.AccountID {
			return nil, errBoardSession
		}
		return visualboard.NewRepository(pool, func(ctx context.Context, tx pgx.Tx, current visualboard.Scope) (visualboard.Viewer, error) {
			if current != scope {
				return visualboard.Viewer{}, visualboard.ErrForbidden
			}
			return getViewer(ctx, tx, current, token)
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
	mux.HandleFunc("GET /api/spaces/{space}/board/presentation", boardPresentationHTTP(true, origin, auth, func(r *http.Request, scope visualboard.Scope, q visualboard.PresentationPageRequest) (visualboard.PresentationPage, error) {
		repo, e := repository(r, scope)
		if e != nil {
			return visualboard.PresentationPage{}, e
		}
		return repo.ReadPresentationPage(r.Context(), scope, q)
	}))
	// Fixed synthetic seed only: no caller template data or production route.
	// Execute only after the existing version sequence, under the editor cookie.
	mux.HandleFunc("POST /fixture/seed-presentation", func(w http.ResponseWriter, r *http.Request) {
		origins := r.Header.Values("Origin")
		if len(origins) != 1 || origins[0] != origin || r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
			http.Error(w, "fixture", 403)
			return
		}
		account, ok := auth(w, r)
		if !ok {
			return
		}
		if account.ID != editor.AccountID {
			http.Error(w, "fixture", 403)
			return
		}
		repo, e := repository(r, editor)
		if e != nil {
			http.Error(w, "fixture", 500)
			return
		}
		id := func(s string) visualboard.ID { return visualboard.ID("10000000-0000-4000-8000-000000000" + s) }
		ack, e := repo.ApplyWorkflowTemplate(r.Context(), editor, visualboard.WorkflowTemplateRequest{Operation: visualboard.OperationIdentity{Protocol: 1, BoardID: board.ID, Generation: 1, BaseSeq: 6, ClientID: id("710"), OpID: id("711")}, X: 300, Y: 300, FrameID: id("712"), FirstID: id("713"), SecondID: id("714"), ArrowID: id("715")})
		if e != nil || ack.Seq != 7 || len(ack.Targets) != 4 {
			http.Error(w, "fixture", 500)
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("GET /api/spaces/{space}/board/versions", boardVersionsHTTP(true, origin, auth, func(r *http.Request, scope visualboard.Scope, q boardVersionQuery) ([]visualboard.NamedVersionMeta, error) {
		repo, e := repository(r, scope)
		if e != nil {
			return nil, e
		}
		return repo.ListNamedVersions(r.Context(), scope, q.board, q.generation)
	}, func(r *http.Request, scope visualboard.Scope, q boardVersionQuery) (visualboard.NamedVersion, error) {
		repo, e := repository(r, scope)
		if e != nil {
			return visualboard.NamedVersion{}, e
		}
		return repo.ReadNamedVersion(r.Context(), scope, q.board, q.generation, q.version)
	}))
	mux.HandleFunc("POST /api/spaces/{space}/board/ops", boardMutationHTTP(true, origin, boardApplyAction, auth, nil, func(r *http.Request, s visualboard.Scope, q visualboard.StructuralRequest) (visualboard.StructuralAck, error) {
		repo, e := repository(r, s)
		if e != nil {
			return visualboard.StructuralAck{}, e
		}
		return repo.Apply(r.Context(), s, q)
	}))
	mux.HandleFunc("/api/spaces/{space}/board/comments", boardCommentsHTTP(true, origin, auth, func(r *http.Request, s visualboard.Scope, q visualboard.CommentReadRequest) (visualboard.CommentPage, error) {
		repo, e := repository(r, s)
		if e != nil {
			return visualboard.CommentPage{}, e
		}
		return repo.ReadComments(r.Context(), s, q.BoardID, q.Generation, q.CommentSeq, q.ThreadID, q.After, q.AfterSeq, q.Limit)
	}, func(r *http.Request, s visualboard.Scope, q visualboard.CommentRequest) (visualboard.CommentReceipt, error) {
		repo, e := repository(r, s)
		if e != nil {
			return visualboard.CommentReceipt{}, e
		}
		return repo.ApplyComment(r.Context(), s, q)
	}))
	hub, e := visualboard.NewCollaboration(board, time.Now)
	if e != nil {
		t.Fatal(e)
	}
	defer hub.Close()
	mux.Handle("POST /api/spaces/{space}/board/live", visualboard.NewDraftLiveHTTP(visualboard.LiveHTTPConfig{Enabled: true, Origin: origin, Board: board, Hub: hub, Now: time.Now,
		Authorize: func(w http.ResponseWriter, r *http.Request) (visualboard.LiveIdentity, bool) {
			account, ok := auth(w, r)
			if !ok {
				return visualboard.LiveIdentity{}, false
			}
			token, _ := cookie(r)
			return visualboard.LiveIdentity{AccountID: account.ID, SessionKey: sha256.Sum256([]byte(token))}, true
		},
		Repository: func(r *http.Request, scope visualboard.Scope) (*visualboard.Repository, error) {
			repo, e := repository(r, scope)
			if e != nil {
				return nil, e
			}
			return repo.WithCollaboration(hub)
		},
		CheckPeer: func(ctx context.Context, tx pgx.Tx, scope visualboard.Scope, id visualboard.LiveIdentity) (visualboard.Viewer, error) {
			if id.AccountID != scope.AccountID {
				return visualboard.Viewer{}, visualboard.ErrForbidden
			}
			var role string
			e := tx.QueryRow(ctx, `SELECT m.role FROM fixture_members m JOIN phara_accounts a ON a.id=m.account_id JOIN fixture_sessions s ON s.account_id=a.id WHERE a.active AND m.space_id=$1 AND a.id=$2 AND s.token_hash=$3`, scope.SpaceID, scope.AccountID, id.SessionKey[:]).Scan(&role)
			if errors.Is(e, pgx.ErrNoRows) {
				return visualboard.Viewer{}, visualboard.ErrForbidden
			}
			if e != nil {
				return visualboard.Viewer{}, e
			}
			return visualboard.Viewer{AccountID: scope.AccountID, SpaceID: scope.SpaceID, Role: visualboard.Role(role), Active: true, Human: true}, nil
		}, SessionExpired: func(e error) bool { return errors.Is(e, errBoardSession) },
	}))
	// The sole control endpoint disables the currently authenticated synthetic
	// reader session. It cannot change another account or any real database.
	mux.HandleFunc("POST /fixture/revoke-self", func(w http.ResponseWriter, r *http.Request) {
		origins := r.Header.Values("Origin")
		if len(origins) != 1 || origins[0] != origin {
			http.Error(w, "origin", 403)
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
		token, _ := cookie(r)
		digest := sha256.Sum256([]byte(token))
		tag, e := pool.Exec(r.Context(), `DELETE FROM fixture_sessions WHERE account_id=$1 AND token_hash=$2`, account.ID, digest[:])
		if e != nil || tag.RowsAffected() != 1 {
			http.Error(w, "fixture", 500)
			return
		}
		w.WriteHeader(204)
	})
	cmd := exec.CommandContext(ctx, "node", "deploy/load/visual-board-real-comments.mjs")
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"), "PHARA_BOARD_BROWSER_ORIGIN=" + origin, "PHARA_BOARD_BROWSER_OBJECT=" + string(object), "PHARA_BOARD_BROWSER_HOSTED=1", "GITHUB_ACTIONS=true", "RUNNER_ENVIRONMENT=github-hosted"}
	for _, key := range []string{"PHARA_LOAD_BROWSER", "PLAYWRIGHT_BROWSERS_PATH"} {
		if value := os.Getenv(key); value != "" {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if e = cmd.Run(); e != nil {
		t.Fatal("browser fixture", e)
	}
	var revision, commands, messages int
	var session bool
	e = pool.QueryRow(ctx, `SELECT revision,(SELECT count(*) FROM phara_board_comment_commands),(SELECT count(*) FROM phara_board_comment_messages),EXISTS(SELECT 1 FROM fixture_sessions WHERE account_id=7) FROM phara_visual_boards WHERE id=$1::uuid`, string(board.ID)).Scan(&revision, &commands, &messages, &session)
	if e != nil || revision != 7 || commands != 4 || messages != 2 || session {
		t.Fatalf("actual DB outcome mismatch rev=%d commands=%d messages=%d session=%v err=%v", revision, commands, messages, session, e)
	}
	var structuralReceipts, objects int
	var fx, fy, cx, cy float64
	var frameRev, childRev int64
	e = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM phara_board_operations WHERE board_id=$1::uuid),(SELECT count(*) FROM phara_board_objects WHERE board_id=$1::uuid AND deleted_at IS NULL),f.x,f.y,c.x,c.y,f.revision,c.revision FROM phara_board_objects f JOIN phara_board_objects c ON c.board_id=f.board_id AND c.parent_id=f.id WHERE f.board_id=$1::uuid AND f.kind='frame' AND c.kind='sticky' AND f.revision=2 AND f.deleted_at IS NULL AND c.deleted_at IS NULL`, string(board.ID)).Scan(&structuralReceipts, &objects, &fx, &fy, &cx, &cy, &frameRev, &childRev)
	if e != nil || structuralReceipts != 7 || objects != 17 || fx != -30 || fy != -45 || cx != 40 || cy != 30 || frameRev != 2 || childRev != 1 {
		t.Fatalf("actual persisted frame/child mismatch receipts=%d objects=%d frame=%v/%v rev=%d child=%v/%v rev=%d err=%v", structuralReceipts, objects, fx, fy, frameRev, cx, cy, childRev, e)
	}
	var templateOK bool
	e = pool.QueryRow(ctx, `SELECT (SELECT count(*)=9 AND bool_and(action='created' AND object_revision=1) FROM phara_board_operation_targets WHERE board_id=$1::uuid AND seq=5) AND (SELECT count(*)=1 FROM phara_board_objects f WHERE f.board_id=$1::uuid AND f.kind='frame' AND f.parent_id IS NULL AND f.width=720 AND f.height=480 AND f.revision=1 AND f.deleted_at IS NULL AND (SELECT count(*) FROM phara_board_objects c WHERE c.board_id=f.board_id AND c.parent_id=f.id AND c.kind='frame' AND c.revision=1 AND c.deleted_at IS NULL)=4 AND (SELECT count(*) FROM phara_board_objects c JOIN phara_board_objects n ON n.board_id=c.board_id AND n.parent_id=c.id WHERE c.board_id=f.board_id AND c.parent_id=f.id AND c.kind='frame' AND n.kind='sticky' AND n.revision=1 AND n.deleted_at IS NULL)=4)`, string(board.ID)).Scan(&templateOK)
	if e != nil || !templateOK {
		t.Fatal("actual template atomic targets/hierarchy mismatch", e)
	}
	var versionOK bool
	e = pool.QueryRow(ctx, `SELECT (SELECT generation=1 AND revision=7 FROM phara_visual_boards WHERE id=$1::uuid) AND (SELECT count(*)=2 AND bool_and(action='created' AND object_revision=1) FROM phara_board_operation_targets WHERE board_id=$1::uuid AND seq=6) AND (SELECT count(*)=1 FROM phara_board_objects f JOIN phara_board_objects c ON c.board_id=f.board_id AND c.parent_id=f.id WHERE f.board_id=$1::uuid AND f.kind='frame' AND f.width=192 AND f.height=132 AND f.revision=1 AND c.kind='sticky' AND c.width=160 AND c.height=100 AND c.x=16 AND c.y=16 AND c.revision=1 AND f.deleted_at IS NULL AND c.deleted_at IS NULL) AND (SELECT count(*)=1 FROM phara_board_named_versions WHERE board_id=$1::uuid AND generation=1 AND revision=1)`, string(board.ID)).Scan(&versionOK)
	if e != nil || !versionOK {
		t.Fatal("non-destructive historical copy DB outcome", e)
	}
	var richOK bool
	e = pool.QueryRow(ctx, `SELECT (SELECT count(*)=4 FROM phara_board_operation_targets WHERE board_id=$1::uuid AND seq=7) AND (SELECT count(*)=3 FROM phara_board_labels WHERE board_id=$1::uuid) AND (SELECT count(*)=1 FROM phara_board_lines WHERE board_id=$1::uuid AND arrow AND deleted_at IS NULL)`, string(board.ID)).Scan(&richOK)
	if e != nil || !richOK {
		t.Fatal("actual rich seed persisted presentation mismatch", e)
	}
	immutable, e := seed.ReadNamedVersion(ctx, editor, board.ID, board.Generation, versionID)
	if e != nil || immutable.Meta.ID != saved.ID || immutable.Meta.BoardID != saved.BoardID || immutable.Meta.Generation != saved.Generation || immutable.Meta.Revision != saved.Revision || immutable.Meta.Name != saved.Name || immutable.Meta.CreatorID != saved.CreatorID || !immutable.Meta.CreatedAt.Equal(saved.CreatedAt) || immutable.Meta.OmittedGeometry != saved.OmittedGeometry || len(immutable.Snapshot.Objects) != 1 || immutable.Snapshot.Objects[0].ID != object {
		t.Fatal("historical snapshot changed", e)
	}
	t.Log("actual browser -> unregistered HTTP -> PostgreSQL comments / structural create-frame/child/move / exact retries / ACL revoke PASS")
}
