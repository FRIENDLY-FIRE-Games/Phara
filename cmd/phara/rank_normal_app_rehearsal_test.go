//go:build phara_rank_rehearsal

package main

import (
 "bytes"
 "context"
 "encoding/json"
 "io"
 "net/http"
 "net/http/httptest"
 "os"
 "slices"
 "strings"
 "testing"
 "time"

 "github.com/jackc/pgx/v5/pgxpool"
 "phara/internal/auth"
)

// Real normal app asset mux/legacy routes/HTTP serve loop, with *only* the
// tagged test registration on a synthetic sentinel DB. It does NOT call or
// bypass production run/checkSchema, which must continue refusing the sentinel.
func TestRankedNormalAppRehearsal(t *testing.T){
 if os.Getenv("PHARA_RANK_NORMAL_APP_REHEARSAL")!="1"||os.Getenv("PGDATABASE")!="phara_rank_startup_additive_fixture"{t.Skip("dedicated normal-app rehearsal only")}
 ctx,cancel:=context.WithTimeout(t.Context(),2*time.Minute);defer cancel();db,err:=pgxpool.New(ctx,"");if err!=nil{t.Fatal(err)};defer db.Close()
 if err=checkSchema(ctx,db);err==nil||!strings.Contains(err.Error(),"schema version is 900067, expected 67"){t.Fatalf("normal schema guard unexpectedly accepted sentinel: %v",err)}
 if err=auth.CheckRankedNormalRehearsalSchema(ctx,db);err!=nil{t.Fatal(err)}
 const origin="http://127.0.0.1:18100";key:=os.Getenv("PHARA_AUTH_KEY");token:=os.Getenv("PHARA_RANK_FIXTURE_TOKEN");readerToken:=os.Getenv("PHARA_RANK_FIXTURE_READER_TOKEN");if key==""||token==""||readerToken==""{t.Fatal("synthetic fixture credentials absent")}
 app,err:=auth.New(db,origin,key);if err!=nil{t.Fatal(err)};readiness:=func(ctx context.Context)error{return auth.CheckRankedNormalRehearsalSchema(ctx,db)};app.SetDiagnosticsReadiness(readiness)
 handler,err:=newHandler(os.DirFS(os.Getenv("PHARA_RANK_FIXTURE_WEB")),readiness);if err!=nil{t.Fatal(err)};app.Register(handler)
 // The ordinary normal mux still exposes no rank paths before tagged mount.
 for _,path:=range []string{"/api/auth/rank-capabilities","/api/auth/navigation/tabs-order","/api/spaces/1/library/tree/order","/api/spaces/1/task-board-order"}{w:=httptest.NewRecorder();handler.ServeHTTP(w,httptest.NewRequest("GET",origin+path,nil));if w.Code!=404{t.Fatalf("normal production registration gained rank route %s %d",path,w.Code)}}
 app.RegisterClientReleases(handler,os.DirFS(t.TempDir()));images:=t.TempDir();app.RegisterDocumentImages(handler,images);app.RegisterTaskAttachments(handler,images,26214400);app.RegisterAccountMail(ctx,handler,auth.SMTP{});if err=app.RegisterAgent(ctx,handler,"127.0.0.1:18100",false,"",images);err!=nil{t.Fatal(err)}
 // Tasks-disabled semantics: capability and ordinary mux cannot advertise or
 // serve task rank when the underlying normal Tasks feature is disabled.
 disabled,e:=auth.New(db,origin,key);if e!=nil{t.Fatal(e)};disabled.DisableTasks();disabledMux:=http.NewServeMux();disabled.Register(disabledMux);if e=disabled.RegisterRankedNormalRehearsal(ctx,disabledMux);e!=nil{t.Fatal(e)}
 disabledReq:=httptest.NewRequest("GET",origin+"/api/auth/rank-capabilities",nil);disabledReq.Header.Set("X-Phara-Account","1");disabledReq.AddCookie(&http.Cookie{Name:"phara_session",Value:token});disabledResponse:=httptest.NewRecorder();disabledMux.ServeHTTP(disabledResponse,disabledReq);var disabledCap map[string]any;if e=json.Unmarshal(disabledResponse.Body.Bytes(),&disabledCap);e!=nil||disabledResponse.Code!=200||disabledCap["kanbanSibling"]!=false||disabledCap["kanbanCross"]!=false{t.Fatalf("disabled task capability %+v %v",disabledCap,e)};w:=httptest.NewRecorder();disabledMux.ServeHTTP(w,httptest.NewRequest("GET",origin+"/api/spaces/1/task-board-order?status=1",nil));if w.Code!=404{t.Fatal("disabled task rank route mounted")}
 if err=app.RegisterRankedNormalRehearsal(ctx,handler);err!=nil{t.Fatal(err)}
 stopped:=make(chan error,1);go func(){stopped<-serve(ctx,"127.0.0.1:18100",handler)}();defer func(){cancel();select{case e:=<-stopped:if e!=nil{t.Error(e)};case <-time.After(5*time.Second):t.Error("fixture server did not stop")}}()
 client:=&http.Client{Timeout:5*time.Second};for i:=0;i<50;i++{if e:=checkHTTP(ctx,origin+"/readyz");e==nil{break};select{case e:=<-stopped:t.Fatalf("normal fixture server failed: %v",e);default:};time.Sleep(100*time.Millisecond)};if err=checkHTTP(ctx,origin+"/readyz");err!=nil{t.Fatal(err)}
 req:=func(method,path,body,cookie,bound,from string,want int)[]byte{t.Helper();r,e:=http.NewRequestWithContext(ctx,method,origin+path,strings.NewReader(body));if e!=nil{t.Fatal(e)};r.Header.Set("Origin",from);r.Header.Set("Content-Type","application/json");if bound!=""{r.Header.Set("X-Phara-Account",bound)};if cookie!=""{r.AddCookie(&http.Cookie{Name:"phara_session",Value:cookie})};res,e:=client.Do(r);if e!=nil{t.Fatal(e)};defer res.Body.Close();data,e:=io.ReadAll(io.LimitReader(res.Body,4<<20));if e!=nil||res.StatusCode!=want{t.Fatalf("%s %s got %d want %d %s %v",method,path,res.StatusCode,want,data,e)};return data}
 object:=func(raw []byte)map[string]any{t.Helper();var out map[string]any;if e:=json.Unmarshal(raw,&out);e!=nil{t.Fatal(e)};return out}
 mustReq:=func(method,path,body string,want int)[]byte{return req(method,path,body,token,"1",origin,want)}
 getu:=func(path string)map[string]any{return object(mustReq("GET",path,"",200))};put:=func(path string,body any,want int)[]byte{raw,e:=json.Marshal(body);if e!=nil{t.Fatal(e)};return mustReq("PUT",path,string(raw),want)}
 if raw:=mustReq("GET","/","",200);!bytes.Contains(raw,[]byte("Phara")){t.Fatal("actual app assets not served")};mustReq("GET","/app.js","",200)
 const capPath="/api/auth/rank-capabilities";req("GET",capPath,"","","",origin,401);req("GET",capPath,"",token,"2",origin,401)
 cap:=getu(capPath);for _,name:=range []string{"personalRail","treeSibling","treeCross","kanbanSibling","kanbanCross"}{if cap[name]!=true{t.Fatalf("missing normal fixture capability %s",name)}}
 // Readiness and every tagged rank handler fail closed if the exact rehearsal
 // ledger sentinel disappears. Restore only this synthetic row before writes.
 if _,err=db.Exec(ctx,`DELETE FROM phara_schema_migrations WHERE version=900067`);err!=nil{t.Fatal(err)};mustReq("GET","/readyz","",503);mustReq("GET",capPath,"",503);mustReq("GET","/api/auth/navigation/tabs-order","",503);if _,err=db.Exec(ctx,`INSERT INTO phara_schema_migrations(version) VALUES(900067)`);err!=nil{t.Fatal(err)};mustReq("GET","/readyz","",200)
 const rail="/api/auth/navigation/tabs-order";p:=getu(rail);put(rail,map[string]any{"expectedVersion":p["tabsVersion"],"source":"tasks","anchor":map[string]any{"key":"overview","side":"before"}},200);afterRail:=getu(rail);if !slices.Equal(afterRail["tabOrder"].([]any),[]any{"tasks","documents","overview"}){t.Fatalf("rail rank %+v",afterRail)}
 legacyNav:=getu("/api/auth/navigation");if legacyNav["tabOrder"]!=nil||legacyNav["tabsVersion"]!=nil{t.Fatal("legacy nav changed")}
 ref:=func(kind string,id int)map[string]any{return map[string]any{"kind":kind,"id":id}}
 ids:=func(p map[string]any,field string)[]int{t.Helper();out:=[]int{};for _,it:=range p[field].([]any){out=append(out,int(it.(map[string]any)["id"].(float64)))};return out}
 const tree="/api/spaces/1/library/tree/order";const crossTree="/api/spaces/1/library/tree/cross-order";source:=getu(tree+"?kind=folder&id=1");target:=getu(tree+"?kind=folder&id=2")
 treeCmd:=map[string]any{"expectedParent":ref("folder",1),"parent":ref("folder",2),"node":ref("document",1),"anchor":ref("document",3),"sourceOrderToken":source["orderToken"],"targetOrderToken":target["orderToken"],"side":"before"};raw,_:=json.Marshal(treeCmd);req("PUT",crossTree,string(raw),token,"1","https://foreign.invalid",403);req("PUT",crossTree,string(raw),readerToken,"2",origin,403)
 treeAck:=object(put(crossTree,treeCmd,200));if !slices.Equal(ids(treeAck["source"].(map[string]any),"nodes"),[]int{2})||!slices.Equal(ids(treeAck["target"].(map[string]any),"nodes"),[]int{1,3}){t.Fatalf("cross tree rank %+v",treeAck)};put(crossTree,treeCmd,409)
 oldTree:=getu("/api/spaces/1/library/tree?kind=folder&id=2");if !slices.Equal(ids(oldTree,"nodes"),[]int{3,1})||oldTree["orderToken"]!=nil{t.Fatalf("legacy tree contract %+v",oldTree)}
 const board="/api/spaces/1/task-board-order";const crossBoard="/api/spaces/1/task-board-cross-order";a:=getu(board+"?status=1");b:=getu(board+"?status=2");bucket:=func(p map[string]any)map[string]any{return map[string]any{"statusId":p["statusId"],"expectedRevision":p["revision"],"expected":p["items"]}}
 cmd:=map[string]any{"from":bucket(a),"to":bucket(b),"workflowVersion":1,"source":map[string]int{"id":1,"version":1},"anchor":map[string]int{"id":3,"version":1},"side":"before"};raw,_=json.Marshal(cmd);req("PUT",crossBoard,string(raw),readerToken,"2",origin,403);ack:=object(put(crossBoard,cmd,200));if !slices.Equal(ids(ack["source"].(map[string]any),"items"),[]int{2})||!slices.Equal(ids(ack["target"].(map[string]any),"items"),[]int{1,3})||ack["card"].(map[string]any)["version"]!=float64(2){t.Fatalf("cross Kanban rank %+v",ack)};put(crossBoard,cmd,409)
 legacyTasks:=getu("/api/spaces/1/tasks?board=1");if !slices.Equal(ids(legacyTasks,"tasks"),[]int{3,2,1}){t.Fatalf("legacy task order %+v",legacyTasks)}
 t.Log("PASS actual normal asset mux, existing auth/legacy routes, test-only ranked capability and all three ranked HTTP reads/writes; exact sentinel readiness fail-closed, no production registration")
}
