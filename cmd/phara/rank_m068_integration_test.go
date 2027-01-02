package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/auth"
	"phara/internal/schema71"
)

// Real historical schema67 -> exact M068 -> approved M069 -> ordinary run() rank OFF/ON.
// This uses only the explicitly named local synthetic base DB and a fresh public
// database created/removed by newMigrationFixtureDB. No external ports/data.
func TestRankedOrderM068NormalStartup(t *testing.T) {
	dsn := os.Getenv("PHARA_TEST_TASKS_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires exact local PostgreSQL fixture")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	cfg, e := pgxpool.ParseConfig(dsn)
	if e != nil {
		t.Fatal(e)
	}
	if cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.Database != "phara_tasks_fixture" || len(cfg.ConnConfig.Fallbacks) != 0 {
		t.Fatal("wrong migration fixture")
	}
	admin, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer admin.Close()
	db, cleanup := newMigrationFixtureDB(t, ctx, admin, cfg, "rank_m068")
	defer cleanup()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e = db.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	files, e := filepath.Glob("migrations/*.sql")
	if e != nil || len(files) != 72 {
		t.Fatal("numbered migration inventory", len(files), e)
	}
	for _, file := range files[:67] {
		b, e := os.ReadFile(file)
		if e != nil {
			t.Fatal(e)
		}
		exec(string(b))
	}
	exec(`INSERT INTO phara_accounts(email,activated_at) VALUES('editor@example.test',now()),('reader@example.test',now()); INSERT INTO phara_teams(name) VALUES('Editors'),('Readers'); INSERT INTO phara_team_members(team_id,account_id) VALUES(1,1),(2,2);
 INSERT INTO phara_spaces(name,owner_id) VALUES('Main',1); INSERT INTO phara_space_domains VALUES(1,'example.test'); INSERT INTO phara_space_teams VALUES(1,1,'editor'),(1,2,'reader');
 INSERT INTO phara_navigation_preferences(account_id,visible_tabs,recent_spaces) VALUES(1,ARRAY['overview','documents','tasks'],ARRAY[1]::bigint[]);
 INSERT INTO phara_folders(space_id,name) VALUES(1,'A'),(1,'B'); INSERT INTO phara_documents(space_id,folder_id,version) VALUES(1,1,1),(1,1,1),(1,2,1);
 INSERT INTO phara_document_versions(document_id,version,title,body,author_id) VALUES(1,1,'Zeta','{}',1),(2,1,'Alpha','{}',1),(3,1,'Beta','{}',1);
 INSERT INTO phara_task_spaces(space_id,code,last_number,restrict_transitions) VALUES(1,'FIX',3,true);
 INSERT INTO phara_task_statuses(space_id,name,position,is_start,is_completed) VALUES(1,'Todo',1,true,false),(1,'Doing',2,false,false); INSERT INTO phara_task_transitions VALUES(1,1,2),(1,2,1);
 INSERT INTO phara_tasks(space_id,number,status_id,title,version,author_id) VALUES(1,1,1,'One',1,1),(1,2,1,'Two',1,1),(1,3,2,'Three',1,1);
 INSERT INTO phara_task_versions(task_id,version,title,status_id,status,author_id,created_at) SELECT t.id,t.version,t.title,t.status_id,s.name,t.author_id,now() FROM phara_tasks t JOIN phara_task_statuses s ON s.space_id=t.space_id AND s.id=t.status_id;`)
	tokens := make([]string, 3)
	for id := 1; id <= 2; id++ {
		b := make([]byte, 32)
		b[0] = byte(id)
		tokens[id] = base64.RawURLEncoding.EncodeToString(b)
		digest := sha256.Sum256([]byte(tokens[id]))
		exec(`INSERT INTO phara_web_sessions(token_hash,account_id,expires_at) VALUES($1,$2,now()+interval '1 hour')`, digest[:], id)
	}
	if e = auth.CheckRankedSchema(ctx, db); e == nil {
		t.Fatal("schema67 accepted rank admission")
	}
	targetURL, e := url.Parse(dsn)
	if e != nil || (targetURL.Scheme != "postgres" && targetURL.Scheme != "postgresql") || targetURL.Hostname() != "127.0.0.1" || targetURL.Path != "/phara_tasks_fixture" || targetURL.Fragment != "" {
		t.Fatal("expected exact local fixture URL")
	}
	targetURL.Path = "/" + db.Config().ConnConfig.Database
	targetURL.User = url.UserPassword(db.Config().ConnConfig.User, db.Config().ConnConfig.Password)
	targetURL.RawPath = ""
	q := targetURL.Query()
	q.Set("search_path", "public")
	targetURL.RawQuery = q.Encode()
	t.Setenv("DATABASE_URL", targetURL.String())
	t.Setenv("PGDATABASE", db.Config().ConnConfig.Database)
	t.Setenv("PHARA_AUTH_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	t.Setenv("PHARA_TASKS_ENABLED", "1")
	t.Setenv("PHARA_RANKED_ORDER_ENABLED", "")
	t.Setenv("PHARA_PROFILE_DETAILS_ENABLED", "0")
	t.Setenv("PHARA_AGENT_PREVIEW", "0")
	t.Setenv("PHARA_OPENAI_API_KEY", "")
	t.Setenv("PHARA_SMTP_ADDRESS", "")
	t.Setenv("PHARA_DATA_DIR", t.TempDir())
	t.Setenv("PHARA_CLIENT_RELEASE_DIR", t.TempDir())
	web := os.Getenv("PHARA_TEST_RANK_WEB_DIR")
	if web == "" {
		web = t.TempDir()
		for _, name := range []string{"index.html", "messenger/index.html", "messenger/app.js", "messenger/voice-shell.js", "messenger/voice-panel.css", "messenger/voice-social.css", "messenger/messenger.css", "messenger/message-actions.css", "app.css", "app.js", "emoji-catalog.json", "phara-icon.svg", "workspace-shell-worker.js"} {
			p := filepath.Join(web, name)
			if e = os.MkdirAll(filepath.Dir(p), 0700); e != nil {
				t.Fatal(e)
			}
			if e = os.WriteFile(p, []byte("synthetic startup asset"), 0600); e != nil {
				t.Fatal(e)
			}
		}
	}
	t.Setenv("PHARA_WEB_DIR", web)
	// Preserve the genuine historical numbered M068 boundary and prove the
	// ordinary new binary cannot implicitly admit or advance this schema.
	migrationBytes, e := os.ReadFile(files[67])
	if e != nil {
		t.Fatal(e)
	}
	exec(string(migrationBytes))
	var historical int
	if e = db.QueryRow(ctx, `SELECT max(version) FROM phara_schema_migrations`).Scan(&historical); e != nil || historical != 68 {
		t.Fatal("exact historical M068", historical, e)
	}
	if e = auth.CheckRankedSchema(ctx, db); e == nil {
		t.Fatal("ordinary M069 rank admitted old68")
	}
	t.Setenv("PHARA_WORKSPACE_M069_APPROVAL", "")
	if e = run(ctx, []string{"migrate"}); e == nil || !strings.Contains(e.Error(), "separately reviewed maintenance approval") {
		t.Fatal("unapproved M069 admitted", e)
	}
	if e = db.QueryRow(ctx, `SELECT max(version) FROM phara_schema_migrations`).Scan(&historical); e != nil || historical != 68 {
		t.Fatal("unapproved M069 altered ledger", historical, e)
	}
	t.Setenv("PHARA_WORKSPACE_M069_APPROVAL", schema71.VoicePin)
	if schemaVersion >= 71 {
		t.Setenv("PHARA_WORKSPACE_M070_APPROVAL", "86adf2faa62555a77d7671dc7d62b05257359ac11ce77529dd49b7be2ec24675")
		t.Setenv("PHARA_WORKSPACE_M071_APPROVAL", "41b8456c2aae0b83e1e65890efe65ad17fa8ef192039af5d8bb1cafce3621b01")
	}
	if schemaVersion >= 72 {
		t.Setenv("PHARA_WORKSPACE_M072_APPROVAL", "31efc5fc5ad381626918c9e441429f1a5278702a377437ce55f1c92acbe3df02")
	}
	if schemaVersion >= 74 {
		t.Setenv("PHARA_WORKSPACE_M074_APPROVAL", "f99ed3ede4cff15890fb6576f29ca1abd47ea9ffb7f85c2e5620fc01e0fc3149")
	}
	if schemaVersion >= 75 {
		t.Setenv("PHARA_WORKSPACE_M075_APPROVAL", "608fe516facfc63c2099f8f5aea195532e58029a8a4d96f6f6dc7d73cdc138df")
	}
	if schemaVersion >= 73 {
		t.Setenv("PHARA_WORKSPACE_M073_APPROVAL", "be31089e4528cadb32e32f4ade38bbe1215e8b8ad0bd01afa23720c26d36aa78")
	}
	if e = run(ctx, []string{"migrate"}); e != nil {
		t.Fatal("approved ordinary migration from 68", e)
	}
	t.Setenv("PHARA_WORKSPACE_M069_APPROVAL", "")
	t.Setenv("PHARA_WORKSPACE_M072_APPROVAL", "")
	t.Setenv("PHARA_WORKSPACE_M073_APPROVAL", "")
	if e = run(ctx, []string{"migrate"}); e != nil {
		t.Fatal("idempotent exact M069 without approval pin", e)
	}
	if e = checkSchema(ctx, db); e != nil {
		t.Fatal(e)
	}
	if e = auth.CheckRankedSchema(ctx, db); e != nil {
		// Synthetic-only diagnostic of the exact read-only SQL; production HTTP and
		// readiness keep their bounded errors rather than exposing raw catalog details.
		raw, readErr := os.ReadFile("../../internal/auth/rank_schema_guard.sql")
		if readErr != nil {
			t.Fatal(e, readErr)
		}
		diagnostic := pgx.BeginTxFunc(ctx, db, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SET LOCAL search_path=pg_catalog`); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, string(raw))
			return err
		})
		t.Fatal("actual M069 with preserved M068 public ACL/catalog not accepted", e, "synthetic exact guard diagnostic", diagnostic)
	}
	var rankCount, cardCount, version int
	if e = db.QueryRow(ctx, `SELECT (SELECT count(*) FROM phara_tree_rank),(SELECT count(*) FROM phara_kanban_rank),(SELECT count(*) FROM phara_schema_migrations)`).Scan(&rankCount, &cardCount, &version); e != nil || rankCount != 3 || cardCount != 3 || version != schemaVersion {
		t.Fatal("rank backfill or ledger", rankCount, cardCount, version, e)
	}
	listener, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	address := listener.Addr().String()
	listener.Close()
	origin := "http://" + address
	t.Setenv("PHARA_ADDR", address)
	t.Setenv("PHARA_BASE_URL", origin)
	client := &http.Client{Timeout: 4 * time.Second}
	req := func(method, path, body, cookie, bound, from string, want int) []byte {
		t.Helper()
		r, e := http.NewRequestWithContext(ctx, method, origin+path, strings.NewReader(body))
		if e != nil {
			t.Fatal(e)
		}
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: "phara_session", Value: cookie})
		}
		r.Header.Set("Origin", from)
		r.Header.Set("X-Phara-Account", bound)
		r.Header.Set("Content-Type", "application/json")
		res, e := client.Do(r)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		raw, e := io.ReadAll(io.LimitReader(res.Body, 4<<20))
		if e != nil || res.StatusCode != want {
			t.Fatalf("%s %s got %d want %d %s %v", method, path, res.StatusCode, want, raw, e)
		}
		return raw
	}
	get := func(path string) map[string]any {
		t.Helper()
		var o map[string]any
		if e := json.Unmarshal(req("GET", path, "", tokens[1], "1", origin, 200), &o); e != nil {
			t.Fatal(e)
		}
		return o
	}
	put := func(path string, body any, want int) []byte {
		t.Helper()
		raw, e := json.Marshal(body)
		if e != nil {
			t.Fatal(e)
		}
		return req("PUT", path, string(raw), tokens[1], "1", origin, want)
	}
	start := func(flag, tasks string) func() {
		t.Helper()
		t.Setenv("PHARA_RANKED_ORDER_ENABLED", flag)
		t.Setenv("PHARA_TASKS_ENABLED", tasks)
		serverCtx, stop := context.WithCancel(ctx)
		done := make(chan error, 1)
		go func() { done <- run(serverCtx, []string{"serve"}) }()
		for i := 0; i < 80; i++ {
			if e := checkHTTP(ctx, origin+"/readyz"); e == nil {
				return func() {
					stop()
					select {
					case e := <-done:
						if e != nil {
							t.Error(e)
						}
					case <-time.After(5 * time.Second):
						t.Error("normal server did not stop")
					}
				}
			}
			select {
			case e := <-done:
				stop()
				t.Fatalf("normal server failed: %v", e)
			default:
			}
			time.Sleep(50 * time.Millisecond)
		}
		stop()
		t.Fatal("normal server did not become ready")
		return func() {}
	}
	const capPath = "/api/auth/rank-capabilities"
	const rail = "/api/auth/navigation/tabs-order"
	const tree = "/api/spaces/1/library/tree/order"
	const board = "/api/spaces/1/task-board-order"
	stop := start("", "1")
	for _, path := range []string{capPath, rail, tree + "?kind=folder&id=1", board + "?status=1"} {
		req("GET", path, "", tokens[1], "1", origin, 404)
	}
	if nav := get("/api/auth/navigation"); nav["tabsVersion"] != nil {
		t.Fatal("legacy navigation changed")
	}
	stop()
	stop = start("1", "1")
	defer func() {
		if stop != nil {
			stop()
		}
	}()
	req("GET", capPath, "", "", "", origin, 401)
	req("GET", capPath, "", tokens[1], "2", origin, 401)
	cap := get(capPath)
	for _, key := range []string{"personalRail", "treeSibling", "treeCross", "kanbanSibling", "kanbanCross"} {
		if cap[key] != true {
			t.Fatal("capability missing", key)
		}
	}
	p := get(rail)
	put(rail, map[string]any{"expectedVersion": p["tabsVersion"], "source": "tasks", "anchor": map[string]any{"key": "overview", "side": "before"}}, 200)
	if !slices.Equal(get(rail)["tabOrder"].([]any), []any{"tasks", "overview", "documents"}) {
		t.Fatal("ranked rail ACK")
	}
	ref := func(kind string, id int) map[string]any { return map[string]any{"kind": kind, "id": id} }
	source := get(tree + "?kind=folder&id=1")
	target := get(tree + "?kind=folder&id=2")
	treeCmd := map[string]any{"expectedParent": ref("folder", 1), "parent": ref("folder", 2), "node": ref("document", 1), "anchor": ref("document", 3), "sourceOrderToken": source["orderToken"], "targetOrderToken": target["orderToken"], "side": "before"}
	raw, _ := json.Marshal(treeCmd)
	req("PUT", "/api/spaces/1/library/tree/cross-order", string(raw), tokens[1], "1", "https://foreign.invalid", 403)
	req("PUT", "/api/spaces/1/library/tree/cross-order", string(raw), tokens[2], "2", origin, 403)
	put("/api/spaces/1/library/tree/cross-order", treeCmd, 200)
	put("/api/spaces/1/library/tree/cross-order", treeCmd, 409)
	a := get(board + "?status=1")
	b := get(board + "?status=2")
	bucket := func(p map[string]any) map[string]any {
		return map[string]any{"statusId": p["statusId"], "expectedRevision": p["revision"], "expected": p["items"]}
	}
	cmd := map[string]any{"from": bucket(a), "to": bucket(b), "workflowVersion": 1, "source": map[string]int{"id": 1, "version": 1}, "anchor": map[string]int{"id": 3, "version": 1}, "side": "before"}
	raw, _ = json.Marshal(cmd)
	req("PUT", "/api/spaces/1/task-board-cross-order", string(raw), tokens[2], "2", origin, 403)
	put("/api/spaces/1/task-board-cross-order", cmd, 200)
	put("/api/spaces/1/task-board-cross-order", cmd, 409)
	exec(`ALTER TABLE phara_folders DISABLE TRIGGER phara_rank_tree_folder`)
	req("GET", "/readyz", "", "", "", origin, 503)
	req("GET", capPath, "", tokens[1], "1", origin, 503)
	exec(`ALTER TABLE phara_folders ENABLE TRIGGER phara_rank_tree_folder`)
	req("GET", capPath, "", tokens[1], "1", origin, 200)
	stop()
	stop = nil
	stop = start("1", "0")
	cap = get(capPath)
	if cap["kanbanSibling"] != false || cap["kanbanCross"] != false {
		t.Fatal("Tasks-disabled ranked capability")
	}
	req("GET", board+"?status=1", "", tokens[1], "1", origin, 404)
	stop()
	stop = nil
	t.Setenv("PHARA_TASKS_ENABLED", "1")
	t.Setenv("PHARA_RANKED_ORDER_ENABLED", "invalid")
	if e = run(ctx, []string{"serve"}); e == nil || !strings.Contains(e.Error(), "PHARA_RANKED_ORDER_ENABLED") {
		t.Fatal("invalid flag admitted", e)
	}
	exec(`ALTER FUNCTION public.phara_rank_tree_sync() SECURITY DEFINER`)
	t.Setenv("PHARA_RANKED_ORDER_ENABLED", "1")
	// Current registered M074 checks the same immutable historical rank ACL
	// before feature admission (even when rank is OFF). It returns the exact
	// SQL exception directly rather than M073's historical wrapper. Preserve
	// the independent M068 guard, the precise typed registered refusal, and
	// the startup wrapper: an unrelated database or listener error cannot pass.
	if e = auth.CheckRankedSchema(ctx, db); e == nil {
		t.Fatal("malformed catalog admitted by M068 guard")
	}
	assertHistoricalRankRefusal := func(err error) {
		t.Helper()
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "P0001" || pgErr.Message != "rank schema68 function metadata mismatch" {
			t.Fatal("malformed catalog did not fail at exact registered M074 historical guard", err)
		}
	}
	assertHistoricalRankRefusal(checkSchema(ctx, db))
	e = run(ctx, []string{"serve"})
	assertHistoricalRankRefusal(e)
	if !strings.HasPrefix(e.Error(), "start Phara: ") {
		t.Fatal("registered historical guard refusal was not the startup guard", e)
	}
	if c, e := net.DialTimeout("tcp", address, 200*time.Millisecond); e == nil {
		c.Close()
		t.Fatal("malformed catalog opened listener")
	}
	exec(`ALTER FUNCTION public.phara_rank_tree_sync() SECURITY INVOKER`)
	if e = auth.CheckRankedSchema(ctx, db); e != nil {
		t.Fatal("restore exact rank catalog", e)
	}
	if e = checkSchema(ctx, db); e != nil {
		t.Fatal("restore exact registered catalog", e)
	}
	t.Log("PASS actual M068 migrate, ordinary OFF/ON startup, authenticated rail/tree/Kanban cross CAS, role/origin denial, readiness/catalog drift, invalid flag and Tasks-disabled scope")
}
