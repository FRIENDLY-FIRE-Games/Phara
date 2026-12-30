package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestLibrarySiblingRankFixture(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	db, cleanup := newRankDomainFixture(t, ctx, "tree")
	defer cleanup()
	query := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	query(`INSERT INTO phara_accounts(email,activated_at) VALUES('editor@example.test',now()),('other@example.test',now()),('reader@example.test',now()),('outside@example.test',now());
 INSERT INTO phara_teams(name) VALUES('Editors'),('Readers');INSERT INTO phara_team_members(team_id,account_id) VALUES(1,1),(1,2),(2,3);
 INSERT INTO phara_spaces(name,owner_id) VALUES('Main',1),('Foreign',4);INSERT INTO phara_space_domains VALUES(1,'example.test'),(2,'example.test');
 INSERT INTO phara_space_teams VALUES(1,1,'editor'),(1,2,'reader');
 INSERT INTO phara_folders(space_id,parent_id,name) VALUES(1,NULL,'Parent'),(1,1,'Child folder'),(1,NULL,'Other parent'),(2,NULL,'Foreign parent');
 INSERT INTO phara_documents(space_id,folder_id,version) VALUES(1,1,1),(1,1,0),(1,1,1),(1,NULL,0),(1,NULL,1);
 UPDATE phara_documents SET parent_document_id=4 WHERE id=5;
 INSERT INTO phara_folders(space_id,parent_document_id,name) VALUES(1,4,'Projected folder'),(1,1,'Actual subtree');
 INSERT INTO phara_document_versions(document_id,version,title,body,author_id) VALUES(1,1,'Alpha','{}',1),(3,1,'Zulu','{}',1),(5,1,'Projected document','{}',1);
 INSERT INTO phara_document_drafts(document_id,author_id,base_version,revision,title,body) VALUES(2,2,0,1,'PRIVATE hidden title','{}'),(4,2,0,1,'PRIVATE parent title','{}');`)
	applyRankM068Fixture(t, ctx, db)
	tokens := make([]string, 5)
	for id := 1; id <= 4; id++ {
		token, digest := newToken()
		tokens[id] = token
		query(`INSERT INTO phara_web_sessions(token_hash,account_id,expires_at) VALUES($1,$2,now()+interval '1 hour')`, digest, id)
	}
	const origin = "http://127.0.0.1:18096"
	app, err := New(db, origin, base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	app.registerLibraryTree(mux)
	mux.HandleFunc("GET /fixture/spaces/{space}/rank", app.libraryRoute(app.readSiblingRank))
	mux.HandleFunc("PUT /fixture/spaces/{space}/rank", app.sameOrigin(app.libraryRoute(app.moveSiblingRank)))
	mux.HandleFunc("PUT /fixture/spaces/{space}/cross-rank", app.sameOrigin(app.libraryRoute(app.moveCrossSiblingRank)))
	req := func(id int, method, path, body, from, bound string, want int) []byte {
		t.Helper()
		r := httptest.NewRequestWithContext(ctx, method, origin+path, strings.NewReader(body))
		r.Header.Set("Origin", from)
		r.Header.Set("Content-Type", "application/json")
		if id > 0 {
			r.AddCookie(&http.Cookie{Name: "phara_session", Value: tokens[id]})
			if bound == "" {
				bound = strconv.Itoa(id)
			}
		}
		if bound != "missing" && bound != "" {
			r.Header.Set("X-Phara-Account", bound)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s got %d want %d %s", method, path, w.Code, want, w.Body.String())
		}
		return w.Body.Bytes()
	}
	path := "/fixture/spaces/1/rank"
	branch := path + "?kind=folder&id=1"
	read := func(id int, p string) siblingRankPage {
		raw := req(id, "GET", p, "", origin, "", 200)
		if strings.Contains(string(raw), "PRIVATE") || strings.Contains(string(raw), `"rank":`) {
			t.Fatal("rank/privacy leak")
		}
		var page siblingRankPage
		if err := json.Unmarshal(raw, &page); err != nil {
			t.Fatal(err)
		}
		return page
	}
	refs := func(p siblingRankPage) []libraryTreeRef {
		out := []libraryTreeRef{}
		for _, n := range p.Nodes {
			out = append(out, libraryTreeRef{n.Kind, n.ID})
		}
		return out
	}
	f := func(id int64) libraryTreeRef { return libraryTreeRef{"folder", id} }
	d := func(id int64) libraryTreeRef { return libraryTreeRef{"document", id} }
	cmd := func(token string, parent, node, anchor libraryTreeRef, side string) string {
		b, _ := json.Marshal(siblingRankCommand{Parent: parent, Node: node, Anchor: anchor, Side: side, OrderToken: token})
		return string(b)
	}
	initial := read(1, branch)
	if !slices.Equal(refs(initial), []libraryTreeRef{f(2), d(1), d(3)}) {
		t.Fatalf("visible initial %+v", initial.Nodes)
	}
	req(0, "GET", branch, "", origin, "", 401)
	req(1, "GET", branch, "", origin, "missing", 401)
	req(1, "GET", path+"?kind=root", "", origin, "", 404)
	req(1, "GET", path+"?kind=document&id=4", "", origin, "", 404)
	req(4, "GET", branch, "", origin, "", 404)
	req(1, "GET", "/fixture/spaces/2/rank?kind=folder&id=4", "", origin, "", 404)
	req(1, "PUT", path, cmd(initial.OrderToken, f(1), d(3), f(2), "before"), "https://foreign.invalid", "", 403)
	req(3, "PUT", path, cmd(read(3, branch).OrderToken, f(1), d(3), f(2), "before"), origin, "", 403)
	req(2, "PUT", path, cmd(initial.OrderToken, f(1), d(3), f(2), "before"), origin, "", 409)
	req(1, "PUT", path, cmd(initial.OrderToken, f(1), d(2), f(2), "before"), origin, "", 404)
	req(1, "PUT", path, cmd(initial.OrderToken, f(1), d(5), f(2), "before"), origin, "", 404)
	// Hidden-only rank change must not invalidate an editor's visible CAS token.
	query(`UPDATE phara_tree_rank SET rank=2049 WHERE space_id=1 AND node_kind='document' AND node_id=2`)
	req(1, "PUT", path, cmd(initial.OrderToken, f(1), d(3), f(2), "before"), origin, "", 200)
	moved := read(1, branch)
	if !slices.Equal(refs(moved), []libraryTreeRef{d(3), f(2), d(1)}) {
		t.Fatal("wrong visible order")
	}
	req(1, "PUT", path, cmd(initial.OrderToken, f(1), d(3), f(2), "before"), origin, "", 409)
	var hiddenRank, parentID int64
	if err := db.QueryRow(ctx, `SELECT rank,parent_id FROM phara_tree_rank WHERE node_kind='document' AND node_id=2`).Scan(&hiddenRank, &parentID); err != nil || hiddenRank != 2049 || parentID != 1 {
		t.Fatalf("hidden slot changed: %d %d %v", hiddenRank, parentID, err)
	}
	// Independent authenticated HTTP requests with the same visible CAS; one wins.
	codes := make(chan int, 2)
	for _, body := range []string{cmd(moved.OrderToken, f(1), d(1), d(3), "before"), cmd(moved.OrderToken, f(1), f(2), d(3), "before")} {
		go func(body string) {
			r := httptest.NewRequestWithContext(ctx, "PUT", origin+path, strings.NewReader(body))
			r.Header.Set("Origin", origin)
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("X-Phara-Account", "1")
			r.AddCookie(&http.Cookie{Name: "phara_session", Value: tokens[1]})
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			codes <- w.Code
		}(body)
	}
	statuses := []int{<-codes, <-codes}
	slices.Sort(statuses)
	if !slices.Equal(statuses, []int{200, 409}) {
		t.Fatalf("rank CAS race %v", statuses)
	}
	query(`BEGIN; UPDATE phara_tree_rank SET rank=CASE WHEN node_kind='folder' THEN 3072 WHEN node_id=2 THEN 2049 WHEN node_id=1 THEN 4096 ELSE 1024 END WHERE parent_kind='folder' AND parent_id=1; COMMIT;`)
	// Actual legacy move retains hierarchy semantics and rank trigger appends.
	req(1, "PUT", "/api/spaces/1/library/tree/move", `{"node":{"kind":"document","id":1},"parent":{"kind":"folder","id":3},"expectedParent":{"kind":"folder","id":1}}`, origin, "", 200)
	if p := read(1, path+"?kind=folder&id=3"); !slices.Equal(refs(p), []libraryTreeRef{d(1)}) {
		t.Fatal("legacy move rank missing")
	}
	req(1, "PUT", "/api/spaces/1/library/tree/move", `{"node":{"kind":"document","id":1},"parent":{"kind":"folder","id":1},"expectedParent":{"kind":"folder","id":3}}`, origin, "", 200)
	var subtree int64
	if err := db.QueryRow(ctx, `SELECT parent_document_id FROM phara_folders WHERE id=6`).Scan(&subtree); err != nil || subtree != 1 {
		t.Fatal("subtree changed")
	}
	// Direct committed legacy create at exhausted sparse range rehearses compaction.
	query(`UPDATE phara_tree_rank SET rank=8999999999999000 WHERE node_kind='document' AND node_id=1; INSERT INTO phara_folders(space_id,parent_id,name) VALUES(1,1,'Appended')`)
	if p := read(1, branch); !slices.Equal(refs(p), []libraryTreeRef{d(3), f(2), d(1), f(7)}) {
		t.Fatal("legacy append/rebalance lost order")
	}
	// Reset only dedicated fixture order for browser; no live data involved.
	query(`DELETE FROM phara_folders WHERE id=7; BEGIN; UPDATE phara_tree_rank SET rank=CASE WHEN node_kind='folder' THEN 1024 WHEN node_id=2 THEN 2048 WHEN node_id=1 THEN 3072 ELSE 4096 END WHERE parent_kind='folder' AND parent_id=1; COMMIT;`)
	// Cross-parent placement uses the same real hierarchy operation and both
	// visible tokens, with hidden destination slots and a real descendant cycle.
	query(`INSERT INTO phara_documents(space_id,folder_id,version) VALUES(1,3,1),(1,3,1),(1,3,0),(1,6,1);
 INSERT INTO phara_document_versions(document_id,version,title,body,author_id) VALUES(6,1,'Destination A','{}',1),(7,1,'Destination B','{}',1),(9,1,'Descendant anchor','{}',1);
 INSERT INTO phara_document_drafts(document_id,author_id,base_version,revision,title,body) VALUES(8,2,0,1,'PRIVATE destination','{}');`)
	crossPath := "/fixture/spaces/1/cross-rank"
	destPath := path + "?kind=folder&id=3"
	crossCmd := func(a, b siblingRankPage, from, to, node, anchor libraryTreeRef, side string) string {
		raw, _ := json.Marshal(treeCrossRankCommand{Node: node, ExpectedParent: from, Parent: to, Anchor: anchor, SourceOrderToken: a.OrderToken, TargetOrderToken: b.OrderToken, Side: side})
		return string(raw)
	}
	a, b := read(1, branch), read(1, destPath)
	query(`INSERT INTO phara_documents(space_id,folder_id,version) SELECT 1,3,1 FROM generate_series(1,248); INSERT INTO phara_document_versions(document_id,version,title,body,author_id) SELECT id,1,'Extra '||id,'{}',1 FROM phara_documents WHERE id>=10`)
	full := read(1, destPath)
	if len(full.Nodes) != 250 {
		t.Fatal("wrong visible capacity fixture")
	}
	req(1, "PUT", crossPath, crossCmd(a, full, f(1), f(3), d(1), d(6), "before"), origin, "", 409)
	query(`DELETE FROM phara_documents WHERE id>=10`)
	cross := crossCmd(a, b, f(1), f(3), d(1), d(6), "before")
	req(0, "PUT", crossPath, cross, origin, "", 401)
	req(1, "PUT", crossPath, cross, "https://foreign.invalid", "", 403)
	req(3, "PUT", crossPath, cross, origin, "", 403)
	req(2, "PUT", crossPath, cross, origin, "", 409)
	req(1, "PUT", crossPath, crossCmd(a, b, libraryTreeRef{"root", 0}, f(3), d(1), d(6), "before"), origin, "", 400)
	req(1, "PUT", crossPath, crossCmd(a, b, f(1), f(3), d(1), d(8), "before"), origin, "", 404)
	req(1, "PUT", crossPath, crossCmd(a, read(1, path+"?kind=folder&id=6"), f(1), f(6), d(1), d(9), "before"), origin, "", 400)
	query(`UPDATE phara_tree_rank SET rank=3073 WHERE node_kind='document' AND node_id=8`)
	var hiddenDestination int64
	if e := db.QueryRow(ctx, `SELECT rank FROM phara_tree_rank WHERE node_kind='document' AND node_id=8`).Scan(&hiddenDestination); e != nil {
		t.Fatal(e)
	}
	req(1, "PUT", crossPath, cross, origin, "", 200)
	sourceAfter, targetAfter := read(1, branch), read(1, destPath)
	if !slices.Equal(refs(sourceAfter), []libraryTreeRef{f(2), d(3)}) || !slices.Equal(refs(targetAfter), []libraryTreeRef{d(1), d(6), d(7)}) {
		t.Fatal("wrong cross placement")
	}
	req(1, "PUT", crossPath, cross, origin, "", 409)
	req(1, "PUT", crossPath, crossCmd(sourceAfter, b, f(1), f(3), d(3), d(6), "before"), origin, "", 409)
	var hiddenAfter, parentAfter int64
	if e := db.QueryRow(ctx, `SELECT rank,parent_id FROM phara_tree_rank WHERE node_kind='document' AND node_id=8`).Scan(&hiddenAfter, &parentAfter); e != nil || hiddenAfter != hiddenDestination || parentAfter != 3 {
		t.Fatal("hidden destination affected")
	}
	req(1, "PUT", crossPath, crossCmd(targetAfter, sourceAfter, f(3), f(1), d(1), f(2), "after"), origin, "", 200)
	if e := db.QueryRow(ctx, `SELECT parent_document_id FROM phara_folders WHERE id=6`).Scan(&subtree); e != nil || subtree != 1 {
		t.Fatal("cross moved descendant independently")
	}
	a, b = read(1, branch), read(1, destPath)
	// Deliberately missing rehearsal trigger must roll back actual parent+audit,
	// not leave a legacy append or orphan placement behind.
	var auditBefore, auditAfter int64
	if e := db.QueryRow(ctx, `SELECT count(*) FROM phara_audit_events`).Scan(&auditBefore); e != nil {
		t.Fatal(e)
	}
	query(`ALTER TABLE phara_documents DISABLE TRIGGER phara_rank_tree_document`)
	req(1, "PUT", crossPath, crossCmd(a, b, f(1), f(3), d(1), d(6), "before"), origin, "", 409)
	query(`ALTER TABLE phara_documents ENABLE TRIGGER phara_rank_tree_document`)
	if e := db.QueryRow(ctx, `SELECT count(*) FROM phara_audit_events`).Scan(&auditAfter); e != nil || auditAfter != auditBefore {
		t.Fatal("cross rollback leaked audit")
	}
	if !slices.Equal(refs(read(1, branch)), refs(a)) || !slices.Equal(refs(read(1, destPath)), refs(b)) {
		t.Fatal("cross rollback leaked hierarchy or ranks")
	}
	// Two opposite-direction commands from the same expected pair: only one wins.
	codes = make(chan int, 2)
	for _, body := range []string{crossCmd(a, b, f(1), f(3), d(1), d(6), "before"), crossCmd(b, a, f(3), f(1), d(7), f(2), "before")} {
		go func(body string) {
			r := httptest.NewRequestWithContext(ctx, "PUT", origin+crossPath, strings.NewReader(body))
			r.Header.Set("Origin", origin)
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("X-Phara-Account", "1")
			r.AddCookie(&http.Cookie{Name: "phara_session", Value: tokens[1]})
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			codes <- w.Code
		}(body)
	}
	statuses = []int{<-codes, <-codes}
	slices.Sort(statuses)
	if !slices.Equal(statuses, []int{200, 409}) {
		t.Fatalf("cross CAS race %v", statuses)
	}

	t.Log("PASS actual M068 tree domain regression assertions")
}

func TestSiblingRankNotRegistered(t *testing.T) {
	app := &Service{}
	mux := http.NewServeMux()
	app.registerLibraryTree(mux)
	for _, route := range []string{"/api/spaces/1/library/tree/order", "/api/spaces/1/library/tree/cross-order"} {
		for _, method := range []string{"GET", "PUT"} {
			r := httptest.NewRequest(method, "http://localhost"+route, nil)
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, r)
			if w.Code != 404 {
				t.Fatalf("dormant rank registered %s %d", method, w.Code)
			}
		}
	}
}
