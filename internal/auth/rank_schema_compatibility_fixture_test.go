package auth

import (
 "context"
 "encoding/base64"
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "os"
 "path/filepath"
 "slices"
 "strings"
 "testing"
 "time"

 "github.com/jackc/pgx/v5/pgxpool"
)

// A fresh isolated schema-67 database, actual legacy session/handlers, then
// all three additive rehearsals together. No production migration is registered.
func TestRankedSchemaCompatibilityFixture(t *testing.T){
 if os.Getenv("PHARA_RANK_SCHEMA_COMPATIBILITY_FIXTURE")!="1"||os.Getenv("PGDATABASE")!="phara_rank_compatibility_fixture"{t.Skip("dedicated compatibility fixture only")}
 ctx,cancel:=context.WithTimeout(t.Context(),2*time.Minute);defer cancel();db,err:=pgxpool.New(ctx,"");if err!=nil{t.Fatal(err)};defer db.Close()
 query:=func(sql string,args ...any){t.Helper();if _,err:=db.Exec(ctx,sql,args...);err!=nil{t.Fatal(err)}}
 file:=func(path string){t.Helper();b,err:=os.ReadFile(path);if err!=nil{t.Fatal(err)};query(string(b))}
 files,err:=filepath.Glob("../../cmd/phara/migrations/*.sql");if err!=nil||len(files)!=67{t.Fatalf("expected exact current 67 SQL migrations, got %d: %v",len(files),err)};for _,p:=range files{file(p)}
 query(`INSERT INTO phara_accounts(email,activated_at) VALUES('editor@example.test',now()); INSERT INTO phara_teams(name) VALUES('Editors'); INSERT INTO phara_team_members(team_id,account_id) VALUES(1,1);
 INSERT INTO phara_spaces(name,owner_id) VALUES('Main',1); INSERT INTO phara_space_domains VALUES(1,'example.test'); INSERT INTO phara_space_teams VALUES(1,1,'editor');
 INSERT INTO phara_navigation_preferences(account_id,visible_tabs,recent_spaces) VALUES(1,ARRAY['tasks','overview','search'],ARRAY[1]::bigint[]);
 INSERT INTO phara_folders(space_id,name) VALUES(1,'A'),(1,'B'); INSERT INTO phara_documents(space_id,folder_id,version) VALUES(1,1,1),(1,1,1);
 INSERT INTO phara_document_versions(document_id,version,title,body,author_id) VALUES(1,1,'Zeta','{}',1),(2,1,'Alpha','{}',1);
 INSERT INTO phara_task_spaces(space_id,code,last_number,restrict_transitions) VALUES(1,'FIX',2,true); INSERT INTO phara_task_statuses(space_id,name,position,is_start,is_completed) VALUES(1,'Todo',1,true,false),(1,'Doing',2,false,false); INSERT INTO phara_task_transitions VALUES(1,1,2),(1,2,1);
 INSERT INTO phara_tasks(space_id,number,status_id,title,version,author_id) VALUES(1,1,1,'One',1,1),(1,2,2,'Two',1,1); INSERT INTO phara_task_versions(task_id,version,title,status_id,status,author_id,created_at) SELECT t.id,t.version,t.title,t.status_id,s.name,t.author_id,now() FROM phara_tasks t JOIN phara_task_statuses s ON s.space_id=t.space_id AND s.id=t.status_id;`)
 token,digest:=newToken();query(`INSERT INTO phara_web_sessions(token_hash,account_id,expires_at) VALUES($1,1,now()+interval '1 hour')`,digest)
 const origin="http://127.0.0.1:18098";key:=base64.StdEncoding.EncodeToString(make([]byte,32))
 // Reinstantiate the legacy-only route table at each schema stage. Never call
 // dormant rank handlers by its production endpoint, which must be absent.
 legacy:=func()*http.ServeMux{app,e:=New(db,origin,key);if e!=nil{t.Fatal(e)};mux:=http.NewServeMux();app.registerNavigation(mux);app.registerLibraryTree(mux);mux.HandleFunc("GET /api/spaces/{space}/tasks",app.listTasks);mux.HandleFunc("PUT /api/spaces/{space}/tasks/{task}",app.sameOrigin(app.libraryRoute(app.editTask)));return mux}
 req:=func(mux *http.ServeMux,method,path,body string,want int)[]byte{t.Helper();r:=httptest.NewRequestWithContext(ctx,method,origin+path,strings.NewReader(body));r.Header.Set("Origin",origin);r.Header.Set("Content-Type","application/json");r.AddCookie(&http.Cookie{Name:"phara_session",Value:token});w:=httptest.NewRecorder();mux.ServeHTTP(w,r);if w.Code!=want{t.Fatalf("%s %s got %d want %d %s",method,path,w.Code,want,w.Body.String())};return w.Body.Bytes()}
 schema:=func(){t.Helper();var n,max int;if e:=db.QueryRow(ctx,`SELECT count(*),max(version) FROM phara_schema_migrations`).Scan(&n,&max);e!=nil||n!=67||max!=67{t.Fatalf("rehearsal consumed schema version %d/%d %v",n,max,e)}}
 nav:=func(mux *http.ServeMux,expected []string){t.Helper();raw:=req(mux,"GET","/api/auth/navigation","",200);var p struct{VisibleTabs []string;RecentSpaces []int64};if e:=json.Unmarshal(raw,&p);e!=nil||!slices.Equal(p.VisibleTabs,expected)||!slices.Equal(p.RecentSpaces,[]int64{1})||strings.Contains(string(raw),"tabOrder")||strings.Contains(string(raw),"tabsVersion"){t.Fatalf("legacy navigation contract: %s %v",raw,e)}}
 tree:=func(mux *http.ServeMux,parent string,expected []int64){t.Helper();raw:=req(mux,"GET","/api/spaces/1/library/tree?kind=folder&id="+parent,"",200);var p struct{Nodes []libraryTreeNode};if e:=json.Unmarshal(raw,&p);e!=nil{t.Fatal(e)};ids:=[]int64{};for _,n:=range p.Nodes{ids=append(ids,n.ID)};if !slices.Equal(ids,expected)||strings.Contains(string(raw),"orderToken"){t.Fatalf("legacy tree contract %s",raw)}}
 tasks:=func(mux *http.ServeMux,expectedStatus,version int64){t.Helper();raw:=req(mux,"GET","/api/spaces/1/tasks?board=1","",200);var p struct{Tasks []taskCard};if e:=json.Unmarshal(raw,&p);e!=nil||len(p.Tasks)!=2||p.Tasks[0].ID!=2||p.Tasks[1].ID!=1||p.Tasks[1].StatusID!=expectedStatus||p.Tasks[1].Version!=version{t.Fatalf("legacy task order/card contract %s %v",raw,e)}}
 schema();old:=legacy();nav(old,[]string{"tasks","overview"});tree(old,"1",[]int64{2,1});tasks(old,1,1)
 req(old,"PUT","/api/auth/navigation/tabs",`{"visibleTabs":["overview","tasks"]}`,200)
 req(old,"PUT","/api/spaces/1/library/tree/move",`{"node":{"kind":"document","id":1},"expectedParent":{"kind":"folder","id":1},"parent":{"kind":"folder","id":2}}`,200)
 req(old,"PUT","/api/spaces/1/tasks/1",`{"version":1,"statusId":2}`,200)
 tree(old,"2",[]int64{1});tasks(old,2,2)
 // All additive schemas coexist. Legacy readers/writers stay usable against
 // them, without any feature flag or consuming a migration version.
 file("../../deploy/load/workspace-rail-order-fixture.sql");file("../../deploy/load/library-sibling-rank-fixture.sql");file("../../deploy/load/kanban-column-rank-fixture.sql");schema()
 newer:=legacy();nav(newer,[]string{"overview","tasks"});tree(newer,"2",[]int64{1});tasks(newer,2,2)
 req(newer,"GET","/api/auth/navigation/tabs-order","",404);req(newer,"GET","/api/spaces/1/library/tree/order","",404);req(newer,"PUT","/api/spaces/1/library/tree/cross-order","{}",404);req(newer,"PUT","/api/spaces/1/task-board-cross-order","{}",404)
 // Commit actual rehearsal order via test-only SQL, then legacy writes must
 // retain independent rank/order, increment visibility and status revisions.
 query(`SELECT rail_fixture_move(1,1,'tasks','overview','before',true)`)
 req(newer,"PUT","/api/auth/navigation/tabs",`{"visibleTabs":["overview","documents","tasks"]}`,200)
 req(newer,"PUT","/api/spaces/1/library/tree/move",`{"node":{"kind":"document","id":1},"expectedParent":{"kind":"folder","id":2},"parent":{"kind":"folder","id":1}}`,200)
 req(newer,"PUT","/api/spaces/1/tasks/1",`{"version":2,"statusId":1}`,200)
 var tabOrder []string;var tabsVersion int64;if e:=db.QueryRow(ctx,`SELECT tab_order,tabs_version FROM phara_navigation_preferences WHERE account_id=1`).Scan(&tabOrder,&tabsVersion);e!=nil||!slices.Equal(tabOrder,[]string{"tasks","documents","overview"})||tabsVersion!=3{t.Fatalf("legacy writer lost rail order %v %d %v",tabOrder,tabsVersion,e)}
 var docParent,taskStatus int64;if e:=db.QueryRow(ctx,`SELECT parent_id FROM phara_tree_rank_fixture WHERE node_kind='document' AND node_id=1`).Scan(&docParent);e!=nil||docParent!=1{t.Fatal("legacy document move lost placement")};if e:=db.QueryRow(ctx,`SELECT status_id FROM phara_kanban_rank_fixture WHERE task_id=1`).Scan(&taskStatus);e!=nil||taskStatus!=1{t.Fatal("legacy status move lost placement")}
 // App rollback retains additive data. A fresh legacy route table still reads
 // and writes against newer schema, with original title/number presentation.
 rolled:=legacy();nav(rolled,[]string{"overview","documents","tasks"});tree(rolled,"1",[]int64{2,1});tasks(rolled,1,3)
 req(rolled,"PUT","/api/auth/navigation/tabs",`{"visibleTabs":["documents"]}`,200);req(rolled,"PUT","/api/spaces/1/tasks/1",`{"version":3,"statusId":2}`,200);tasks(rolled,2,4)
 // Destructive DDL down-rehearsal exclusively on this named, fresh disposable
 // database: do NOT perform production down migration or discard rank data.
 query(`DROP TRIGGER rail_fixture_revision ON phara_navigation_preferences; DROP FUNCTION rail_fixture_move(bigint,bigint,text,text,text,boolean); DROP FUNCTION rail_fixture_revision(); DROP FUNCTION rail_fixture_visible(text[]); ALTER TABLE phara_navigation_preferences DROP COLUMN tab_order,DROP COLUMN tabs_version;
 DROP TRIGGER tree_rank_fixture_folder ON phara_folders; DROP TRIGGER tree_rank_fixture_document ON phara_documents; DROP FUNCTION tree_rank_fixture_sync(); DROP TABLE phara_tree_rank_fixture;
 DROP TRIGGER kanban_rank_fixture_task ON phara_tasks; DROP TRIGGER kanban_rank_fixture_status ON phara_task_statuses; DROP FUNCTION kanban_rank_fixture_sync(); DROP FUNCTION kanban_rank_fixture_status(); DROP TABLE phara_kanban_rank_fixture; DROP TABLE phara_kanban_rank_bucket_fixture;`)
 schema();downgraded:=legacy();nav(downgraded,[]string{"documents"});tree(downgraded,"1",[]int64{2,1});tasks(downgraded,2,4)
 req(downgraded,"PUT","/api/spaces/1/tasks/1",`{"version":4,"statusId":1}`,200);tasks(downgraded,1,5)
 t.Log("PASS actual legacy route-table recreation on schema 67, additive coexistence, rollback retaining data and disposable DDL down rehearsal; no migration version consumed")
}
