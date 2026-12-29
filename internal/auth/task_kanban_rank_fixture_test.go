package auth

import (
 "context"
 "encoding/base64"
 "encoding/json"
 "net"
 "net/http"
 "net/http/httptest"
 "os"
 "path/filepath"
 "slices"
 "strconv"
 "strings"
 "testing"
 "time"

 "github.com/jackc/pgx/v5/pgxpool"
)

func TestKanbanColumnRankFixture(t *testing.T){
 if os.Getenv("PHARA_KANBAN_RANK_FIXTURE")!="1"||os.Getenv("PGDATABASE")!="phara_kanban_rank_fixture"{t.Skip("dedicated fixture only")}
 ctx,cancel:=context.WithTimeout(t.Context(),4*time.Minute);defer cancel();db,err:=pgxpool.New(ctx,"");if err!=nil{t.Fatal(err)};defer db.Close()
 query:=func(sql string,args ...any){t.Helper();if _,err:=db.Exec(ctx,sql,args...);err!=nil{t.Fatal(err)}}
 file:=func(path string){t.Helper();b,err:=os.ReadFile(path);if err!=nil{t.Fatal(err)};query(string(b))}
 files,err:=filepath.Glob("../../cmd/phara/migrations/*.sql");if err!=nil||len(files)!=67{t.Fatalf("expected exact current 67 SQL migrations, got %d: %v",len(files),err)};for _,p:=range files{file(p)}
 query(`INSERT INTO phara_accounts(email,activated_at) VALUES('editor@example.test',now()),('other@example.test',now()),('reader@example.test',now()),('outside@example.test',now());
 INSERT INTO phara_teams(name) VALUES('Editors'),('Readers');INSERT INTO phara_team_members(team_id,account_id) VALUES(1,1),(1,2),(2,3);
 INSERT INTO phara_spaces(name,owner_id) VALUES('Main',1),('Foreign',4);INSERT INTO phara_space_domains VALUES(1,'example.test'),(2,'example.test');INSERT INTO phara_space_teams VALUES(1,1,'editor'),(1,2,'reader');
 INSERT INTO phara_task_spaces(space_id,code,last_number,restrict_transitions) VALUES(1,'FIX',5,true),(2,'OTHER',1,false);
 INSERT INTO phara_task_statuses(space_id,name,position,is_start,is_completed) VALUES(1,'Todo',1,true,false),(1,'Doing',2,false,false),(1,'Done',3,false,true),(2,'Foreign',1,true,false);
 INSERT INTO phara_task_transitions VALUES(1,1,2),(1,2,1);
 INSERT INTO phara_tasks(space_id,number,status_id,title,version,author_id,archived) VALUES(1,1,1,'Card one',1,1,false),(1,2,1,'Card two',1,2,false),(1,3,1,'Card three',1,1,false),(1,4,2,'Card four',1,1,false),(1,5,1,'Archived card',1,1,true),(2,1,4,'Foreign card',1,4,false);
 INSERT INTO phara_task_versions(task_id,version,title,status_id,status,author_id,created_at) SELECT t.id,t.version,t.title,t.status_id,s.name,t.author_id,now() FROM phara_tasks t JOIN phara_task_statuses s ON s.space_id=t.space_id AND s.id=t.status_id;`)
 file("../../deploy/load/kanban-column-rank-fixture.sql")
 tokens:=make([]string,5);for id:=1;id<=4;id++{token,digest:=newToken();tokens[id]=token;query(`INSERT INTO phara_web_sessions(token_hash,account_id,expires_at) VALUES($1,$2,now()+interval '1 hour')`,digest,id)}
 const origin="http://127.0.0.1:18097";app,err:=New(db,origin,base64.StdEncoding.EncodeToString(make([]byte,32)));if err!=nil{t.Fatal(err)}
 mux:=http.NewServeMux();mux.HandleFunc("GET /api/spaces/{space}/tasks",app.listTasks);mux.HandleFunc("PUT /api/spaces/{space}/tasks/{task}",app.sameOrigin(app.libraryRoute(app.editTask)));mux.HandleFunc("GET /fixture/spaces/{space}/rank",app.libraryRoute(app.readKanbanRank));mux.HandleFunc("PUT /fixture/spaces/{space}/rank",app.sameOrigin(app.libraryRoute(app.moveKanbanRank)));mux.HandleFunc("PUT /fixture/spaces/{space}/cross-rank",app.sameOrigin(app.libraryRoute(app.moveCrossKanbanRank)))
 req:=func(id int,method,path,body,from,bound string,want int)[]byte{t.Helper();r:=httptest.NewRequestWithContext(ctx,method,origin+path,strings.NewReader(body));r.Header.Set("Origin",from);r.Header.Set("Content-Type","application/json");if id>0{r.AddCookie(&http.Cookie{Name:"phara_session",Value:tokens[id]});if bound==""{bound=strconv.Itoa(id)}};if bound!="missing"&&bound!=""{r.Header.Set("X-Phara-Account",bound)};w:=httptest.NewRecorder();mux.ServeHTTP(w,r);if w.Code!=want{t.Fatalf("%s %s got %d want %d %s",method,path,w.Code,want,w.Body.String())};return w.Body.Bytes()}
 path:="/fixture/spaces/1/rank";branch:=path+"?status=1";read:=func(id int,status int64)kanbanRankPage{raw:=req(id,"GET",path+"?status="+strconv.FormatInt(status,10),"",origin,"",200);var p kanbanRankPage;if err:=json.Unmarshal(raw,&p);err!=nil{t.Fatal(err)};return p}
 ids:=func(p kanbanRankPage)[]int64{out:=[]int64{};for _,i:=range p.Items{out=append(out,i.ID)};return out};item:=func(id,version int64)kanbanRankItem{return kanbanRankItem{id,version}};cmd:=func(p kanbanRankPage,source,anchor kanbanRankItem,side string)string{b,_:=json.Marshal(kanbanRankCommand{StatusID:p.StatusID,ExpectedRevision:p.Revision,Expected:p.Items,Source:source,Anchor:anchor,Side:side});return string(b)}
 initial:=read(1,1);if !slices.Equal(ids(initial),[]int64{3,2,1})||initial.Revision!=1{t.Fatalf("bad migration order %+v",initial)}
 req(0,"GET",branch,"",origin,"",401);req(1,"GET",branch,"",origin,"missing",401);req(4,"GET",branch,"",origin,"",404);req(1,"GET",branch+"&q=Card","",origin,"",400);req(1,"GET","/fixture/spaces/2/rank?status=4","",origin,"",404)
 req(1,"PUT",path,cmd(initial,item(1,1),item(3,1),"before"),"https://foreign.invalid","",403);req(3,"PUT",path,cmd(initial,item(1,1),item(3,1),"before"),origin,"",403);req(2,"PUT",path,cmd(initial,item(1,1),item(3,1),"before"),origin,"1",401)
 app.DisableTasks();req(1,"GET",branch,"",origin,"",404);app.tasksDisabled=false
 partial:=initial;partial.Items=partial.Items[:2];req(1,"PUT",path,cmd(partial,item(2,1),item(3,1),"before"),origin,"",409)
 req(1,"PUT",path,cmd(initial,item(5,1),item(3,1),"before"),origin,"",409);req(1,"PUT",path,cmd(initial,item(4,1),item(3,1),"before"),origin,"",409)
 req(1,"PUT",path,cmd(initial,item(1,1),item(3,1),"before"),origin,"",200);moved:=read(1,1);if !slices.Equal(ids(moved),[]int64{1,3,2})||moved.Revision!=2{t.Fatalf("bad rank ACK %+v",moved)};req(1,"PUT",path,cmd(initial,item(1,1),item(3,1),"before"),origin,"",409)
 // Same status rank changes do not create or alter task content versions.
 var version int64;if err:=db.QueryRow(ctx,`SELECT version FROM phara_tasks WHERE id=1`).Scan(&version);err!=nil||version!=1{t.Fatal("rank changed task content version")}
 // Concurrent complete CAS commands: only one wins.
 codes:=make(chan int,2);for _,body:=range []string{cmd(moved,item(2,1),item(1,1),"before"),cmd(moved,item(3,1),item(1,1),"before")}{go func(body string){r:=httptest.NewRequestWithContext(ctx,"PUT",origin+path,strings.NewReader(body));r.Header.Set("Origin",origin);r.Header.Set("Content-Type","application/json");r.Header.Set("X-Phara-Account","1");r.AddCookie(&http.Cookie{Name:"phara_session",Value:tokens[1]});w:=httptest.NewRecorder();mux.ServeHTTP(w,r);codes<-w.Code}(body)};statuses:=[]int{<-codes,<-codes};slices.Sort(statuses);if !slices.Equal(statuses,[]int{200,409}){t.Fatalf("rank CAS race %v",statuses)}
 // Actual ordinary edit and status transition API continues to own versions,
 // workflow restrictions and destination membership. Sidecar trigger appends.
 old:=read(1,1);req(1,"PUT","/api/spaces/1/tasks/1",`{"version":1,"title":"Updated card one"}`,origin,"",200);req(1,"PUT",path,cmd(old,item(1,1),item(3,1),"after"),origin,"",409)
 req(1,"PUT","/api/spaces/1/tasks/1",`{"version":2,"statusId":3}`,origin,"",409);req(1,"PUT","/api/spaces/1/tasks/1",`{"version":2,"statusId":2}`,origin,"",200);if p:=read(1,2);!slices.Equal(ids(p),[]int64{4,1}){t.Fatal("legacy destination append lost")}
 req(1,"PUT","/api/spaces/1/tasks/1",`{"version":3,"statusId":1}`,origin,"",200);req(1,"PUT","/api/spaces/1/tasks/1",`{"version":4,"archived":true}`,origin,"",200);if p:=read(1,1);slices.Contains(ids(p),int64(1)){t.Fatal("archived rank retained")};req(1,"PUT","/api/spaces/1/tasks/1",`{"version":5,"archived":false}`,origin,"",200)
 // Rebalance on legacy append, then demonstrate whole-board >50 gate.
 query(`UPDATE phara_kanban_rank_fixture SET rank=8999999999999000 WHERE task_id=1; INSERT INTO phara_tasks(space_id,number,status_id,title,author_id) VALUES(1,99,1,'Append',1)`);p:=read(1,1);if p.Items[len(p.Items)-1].ID!=7{t.Fatalf("append/compaction %+v",p)}
 query(`INSERT INTO phara_tasks(space_id,number,status_id,title,author_id) SELECT 1,n,2,'Extra '||n,1 FROM generate_series(100,150) n`);req(1,"GET",branch,"",origin,"",409);req(1,"PUT",path,cmd(p,p.Items[0],p.Items[1],"after"),origin,"",409)
 query(`DELETE FROM phara_tasks WHERE space_id=1 AND number>=99; BEGIN; UPDATE phara_kanban_rank_fixture SET rank=(4-task_id)*1024 WHERE status_id=1; COMMIT;`)
 // Exact cross-status placement uses actual updateTaskRecord, both complete
 // bucket CAS snapshots, workflow version and the existing history/notifications.
 crossPath:="/fixture/spaces/1/cross-rank";bucket:=func(p kanbanRankPage)kanbanCrossRankBucket{return kanbanCrossRankBucket{StatusID:p.StatusID,ExpectedRevision:p.Revision,Expected:p.Items}};crossCmd:=func(a,b kanbanRankPage,source,anchor kanbanRankItem,wf int64,side string)string{raw,_:=json.Marshal(kanbanCrossRankCommand{From:bucket(a),To:bucket(b),Source:source,Anchor:anchor,WorkflowVersion:wf,Side:side});return string(raw)}
 a,b:=read(1,1),read(1,2);source:=a.Items[2];anchor:=b.Items[0];
 query(`INSERT INTO phara_tasks(space_id,number,status_id,title,author_id) SELECT 1,n,2,'Cross extra '||n,1 FROM generate_series(200,250) n`);req(1,"PUT",crossPath,crossCmd(a,b,source,anchor,1,"before"),origin,"",409);query(`DELETE FROM phara_tasks WHERE space_id=1 AND number>=200`);a,b=read(1,1),read(1,2);
 cross:=crossCmd(a,b,source,anchor,1,"before")
 req(0,"PUT",crossPath,cross,origin,"",401);req(1,"PUT",crossPath,cross,"https://foreign.invalid","",403);req(3,"PUT",crossPath,cross,origin,"",403);req(2,"PUT",crossPath,cross,origin,"1",401);req(1,"PUT",crossPath,crossCmd(a,b,source,anchor,2,"before"),origin,"",409)
 incomplete:=a;incomplete.Items=incomplete.Items[:2];req(1,"PUT",crossPath,crossCmd(incomplete,b,source,anchor,1,"before"),origin,"",409)
 query(`DELETE FROM phara_task_transitions WHERE space_id=1 AND from_status_id=1 AND to_status_id=2; UPDATE phara_task_spaces SET transitions_version=2 WHERE space_id=1; INSERT INTO phara_task_watchers(task_id,account_id) VALUES(1,2)`)
 req(1,"PUT",crossPath,crossCmd(a,b,source,anchor,2,"before"),origin,"",409)
 query(`INSERT INTO phara_task_transitions VALUES(1,1,2); UPDATE phara_task_spaces SET transitions_version=3 WHERE space_id=1`)
 counts:=func()(int64,int64){var h,n int64;if e:=db.QueryRow(ctx,`SELECT (SELECT count(*) FROM phara_task_versions WHERE task_id=1),(SELECT count(*) FROM phara_task_notifications WHERE task_id=1 AND account_id=2 AND kind='status')`).Scan(&h,&n);e!=nil{t.Fatal(e)};return h,n};historyBefore,notificationsBefore:=counts()
 cross=crossCmd(a,b,source,anchor,3,"before");raw:=req(1,"PUT",crossPath,cross,origin,"",200);var crossACK kanbanCrossRankResult;if e:=json.Unmarshal(raw,&crossACK);e!=nil{t.Fatal(e)}
 if crossACK.Card.StatusID!=2||crossACK.Card.Version!=source.Version+1||!slices.Equal(ids(crossACK.Source),[]int64{3,2})||!slices.Equal(ids(crossACK.Target),[]int64{1,4})||crossACK.Source.Revision!=a.Revision+1||crossACK.Target.Revision!=b.Revision+1{t.Fatalf("cross ACK %+v",crossACK)}
 historyAfter,notificationsAfter:=counts();if historyAfter!=historyBefore+1||notificationsAfter!=notificationsBefore+1{t.Fatalf("history/notification not exactly once %d/%d -> %d/%d",historyBefore,notificationsBefore,historyAfter,notificationsAfter)}
 req(1,"PUT",crossPath,cross,origin,"",409);req(1,"PUT",crossPath,crossCmd(crossACK.Source,b,crossACK.Source.Items[0],anchor,3,"before"),origin,"",409)
 req(1,"PUT",crossPath,crossCmd(crossACK.Target,crossACK.Source,crossACK.Target.Items[0],crossACK.Source.Items[1],3,"after"),origin,"",200)
 a,b=read(1,1),read(1,2);source=a.Items[2];anchor=b.Items[0]
 // If the rehearsal trigger is absent, status/history/notification and rank
 // must all roll back, rather than silently fall back to a legacy status move.
 historyBefore,notificationsBefore=counts();query(`ALTER TABLE phara_tasks DISABLE TRIGGER kanban_rank_fixture_task`)
 req(1,"PUT",crossPath,crossCmd(a,b,source,anchor,3,"before"),origin,"",409);query(`ALTER TABLE phara_tasks ENABLE TRIGGER kanban_rank_fixture_task`)
 historyAfter,notificationsAfter=counts();if historyAfter!=historyBefore||notificationsAfter!=notificationsBefore||!slices.Equal(read(1,1).Items,a.Items)||!slices.Equal(read(1,2).Items,b.Items){t.Fatal("cross status rollback leaked side effects")}
 // Opposite-direction concurrent commands share a complete expected pair.
 codes=make(chan int,2);for _,body:=range []string{crossCmd(a,b,source,anchor,3,"before"),crossCmd(b,a,anchor,a.Items[0],3,"before")}{go func(body string){r:=httptest.NewRequestWithContext(ctx,"PUT",origin+crossPath,strings.NewReader(body));r.Header.Set("Origin",origin);r.Header.Set("Content-Type","application/json");r.Header.Set("X-Phara-Account","1");r.AddCookie(&http.Cookie{Name:"phara_session",Value:tokens[1]});w:=httptest.NewRecorder();mux.ServeHTTP(w,r);codes<-w.Code}(body)};statuses=[]int{<-codes,<-codes};slices.Sort(statuses);if !slices.Equal(statuses,[]int{200,409}){t.Fatalf("cross CAS race %v",statuses)}
 // Restore deterministic fixture with real legacy edit for changed task, then
 // reset only synthetic rank order. Browser reads actual current versions.
 for id,status:=range map[int64]int64{1:1,4:2}{var now,ver int64;if e:=db.QueryRow(ctx,`SELECT status_id,version FROM phara_tasks WHERE id=$1`,id).Scan(&now,&ver);e!=nil{t.Fatal(e)};if now!=status{body,_:=json.Marshal(struct{Version,StatusID int64}{ver,status});req(1,"PUT","/api/spaces/1/tasks/"+strconv.FormatInt(id,10),string(body),origin,"",200)}}
 query(`BEGIN; UPDATE phara_kanban_rank_fixture SET rank=(4-task_id)*1024 WHERE status_id=1; UPDATE phara_kanban_rank_fixture SET rank=1024 WHERE status_id=2; COMMIT;`)
 req(1,"GET","/api/spaces/1/tasks?board=1","",origin,"",200)
 done:=make(chan struct{},1);mux.HandleFunc("POST /fixture/login/{id}",func(w http.ResponseWriter,r *http.Request){if r.Header.Get("Origin")!=origin{http.Error(w,"origin",403);return};id,e:=strconv.Atoi(r.PathValue("id"));if e!=nil||id<1||id>4{http.Error(w,"invalid",400);return};http.SetCookie(w,&http.Cookie{Name:"phara_session",Value:tokens[id],Path:"/",HttpOnly:true,SameSite:http.SameSiteStrictMode});w.WriteHeader(204)})
 mux.HandleFunc("POST /fixture/done",func(w http.ResponseWriter,r *http.Request){if r.Header.Get("Origin")!=origin{http.Error(w,"origin",403);return};w.WriteHeader(204);select{case done<-struct{}{}:default:}});mux.HandleFunc("GET /fixture/ready",func(w http.ResponseWriter,r *http.Request){w.WriteHeader(204)})
 listener,err:=net.Listen("tcp4","127.0.0.1:18097");if err!=nil{t.Fatal(err)};server:=&http.Server{Handler:mux,ReadHeaderTimeout:5*time.Second};defer server.Close();go server.Serve(listener);select{case <-done:case <-ctx.Done():t.Fatal("browser fixture timeout")}
}

func TestKanbanRankNotRegistered(t *testing.T){app:=&Service{};mux:=http.NewServeMux();app.registerTasks(mux);for _,route:=range []string{"/api/spaces/1/task-board-order","/api/spaces/1/task-board-cross-order"}{for _,method:=range []string{"GET","PUT"}{r:=httptest.NewRequest(method,"http://localhost"+route,nil);w:=httptest.NewRecorder();mux.ServeHTTP(w,r);if w.Code!=404{t.Fatalf("dormant rank registered %s %d",method,w.Code)}}}}
