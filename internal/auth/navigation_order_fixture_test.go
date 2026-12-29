package auth

import (
 "context"
 "encoding/base64"
 "encoding/json"
 "net"
 "net/http"
 "net/http/httptest"
 "os"
 "slices"
 "strconv"
 "strings"
 "testing"
 "time"

 "github.com/jackc/pgx/v5/pgxpool"
)

// Only this test mounts the candidate handlers; production registration is
// deliberately unchanged. Dedicated database and loopback listener only.
func TestWorkspaceRailOrderFixture(t *testing.T){
 if os.Getenv("PHARA_RAIL_HTTP_FIXTURE")!="1"||os.Getenv("PGDATABASE")!="phara_rail_http_fixture"{t.Skip("requires dedicated CI database")}
 ctx,cancel:=context.WithTimeout(t.Context(),3*time.Minute);defer cancel()
 db,err:=pgxpool.New(ctx,"");if err!=nil{t.Fatal(err)};defer db.Close()
 query:=func(sql string,args ...any){t.Helper();if _,err:=db.Exec(ctx,sql,args...);err!=nil{t.Fatal(err)}}
 file:=func(path string){t.Helper();b,err:=os.ReadFile(path);if err!=nil{t.Fatal(err)};query(string(b))}
 query(`CREATE TABLE phara_schema_migrations(version integer PRIMARY KEY)`)
 file("../../cmd/phara/migrations/002_accounts.sql")
 // Exact authentication columns from migration 006/013; unrelated space tables
 // are intentionally not needed for this personal preference test.
 query(`ALTER TABLE phara_web_sessions ADD COLUMN mfa_verified boolean NOT NULL DEFAULT false;
 CREATE TABLE phara_service_accounts(account_id bigint PRIMARY KEY REFERENCES phara_accounts(id) ON DELETE CASCADE,name text NOT NULL UNIQUE);
 INSERT INTO phara_accounts(email,activated_at,totp_secret) VALUES('a@example.test',now(),''),('b@example.test',now(),''),('service@example.test',now(),'');
 INSERT INTO phara_service_accounts VALUES(3,'service')`)
 file("../../cmd/phara/migrations/054_navigation_preferences.sql")
 query(`INSERT INTO phara_navigation_preferences(account_id,visible_tabs,recent_spaces) VALUES(1,ARRAY['tasks','overview','search'],ARRAY[7]::bigint[])`)
 file("../../deploy/load/workspace-rail-order-fixture.sql")
 tokens:=make([]string,4);for id:=1;id<=3;id++{token,digest:=newToken();tokens[id]=token;query(`INSERT INTO phara_web_sessions(token_hash,account_id,expires_at) VALUES($1,$2,now()+interval '1 hour')`,digest,id)}
 const origin="http://127.0.0.1:18095"
 app,err:=New(db,origin,base64.StdEncoding.EncodeToString(make([]byte,32)));if err!=nil{t.Fatal(err)}
 mux:=http.NewServeMux();app.registerNavigation(mux);mux.HandleFunc("GET /fixture/rail",app.readRailOrder);mux.HandleFunc("PUT /fixture/rail",app.sameOrigin(app.setRailOrder))
 req:=func(id int,method,route,body,from,bound string,want int)railOrderState{
  t.Helper();r:=httptest.NewRequestWithContext(ctx,method,origin+route,strings.NewReader(body));r.Header.Set("Origin",from);r.Header.Set("Content-Type","application/json");if id>0{r.AddCookie(&http.Cookie{Name:"phara_session",Value:tokens[id]})};if bound==""&&id>0{bound=strconv.Itoa(id)};if bound!="missing"&&bound!=""{r.Header.Set("X-Phara-Account",bound)};w:=httptest.NewRecorder();mux.ServeHTTP(w,r);if w.Code!=want{t.Fatalf("%s %s got %d want %d %s",method,route,w.Code,want,w.Body.String())};var p railOrderState;_ = json.Unmarshal(w.Body.Bytes(),&p);return p
 }
 route:="/fixture/rail";cmd:=`{"expectedVersion":1,"source":"tasks","anchor":{"key":"overview","side":"before"}}`
 req(0,"GET",route,"",origin,"",401);req(1,"GET",route,"",origin,"missing",401);req(3,"GET",route,"",origin,"",401);req(1,"PUT",route,cmd,"https://foreign.invalid","",403);req(2,"PUT",route,cmd,origin,"1",401)
 req(1,"PUT",route,`{"expectedVersion":1,"source":"tasks","anchor":{"key":"overview","side":"before"},"accountId":2}`,origin,"",400)
 app.DisableTasks();req(1,"PUT",route,cmd,origin,"",400);app.tasksDisabled=false
 if p:=req(1,"PUT",route,cmd,origin,"",200);p.TabsVersion!=2||!slices.Equal(p.TabOrder,[]string{"tasks","documents","overview"}){t.Fatalf("wrong ACK %+v",p)}
 req(1,"PUT",route,cmd,origin,"",409)
 if p:=req(2,"GET",route,"",origin,"",200);p.TabsVersion!=1||!slices.Equal(p.TabOrder,defaultSidebarTabs){t.Fatalf("cross-account state %+v",p)}
 req(1,"PUT","/api/auth/navigation/tabs",`{"visibleTabs":["overview","documents","tasks"]}`,origin,"",200)
 if p:=req(1,"GET",route,"",origin,"",200);p.TabsVersion!=3||!slices.Equal(p.TabOrder,[]string{"tasks","documents","overview"}){t.Fatalf("legacy overwrite %+v",p)}
 // Reset dedicated fixture only. Browser starts with hidden documents slot.
 query(`DELETE FROM phara_navigation_preferences; INSERT INTO phara_navigation_preferences(account_id,visible_tabs) VALUES(1,ARRAY['overview','tasks'])`)
 done:=make(chan struct{},1)
 mux.HandleFunc("POST /fixture/login/{id}",func(w http.ResponseWriter,r *http.Request){if r.Header.Get("Origin")!=origin{http.Error(w,"origin",403);return};id:=r.PathValue("id");if id!="1"&&id!="2"{http.Error(w,"invalid",400);return};token:=tokens[1];if id=="2"{token=tokens[2]};http.SetCookie(w,&http.Cookie{Name:"phara_session",Value:token,Path:"/",HttpOnly:true,SameSite:http.SameSiteStrictMode});w.WriteHeader(204)})
 mux.HandleFunc("POST /fixture/done",func(w http.ResponseWriter,r *http.Request){if r.Header.Get("Origin")!=origin{http.Error(w,"origin",403);return};w.WriteHeader(204);select{case done<-struct{}{}:default:}})
 mux.HandleFunc("GET /fixture/ready",func(w http.ResponseWriter,r *http.Request){w.WriteHeader(204)})
 listener,err:=net.Listen("tcp4","127.0.0.1:18095");if err!=nil{t.Fatal(err)}
 server:=&http.Server{Handler:mux,ReadHeaderTimeout:5*time.Second};defer server.Close();go server.Serve(listener)
 select{case <-done:case <-ctx.Done():t.Fatal("browser fixture timeout")}
}

// The current schema and production route table must remain OFF by default.
func TestWorkspaceRailOrderNotRegistered(t *testing.T){
 app:=&Service{};mux:=http.NewServeMux();app.registerNavigation(mux)
 for _,method:=range []string{"GET","PUT"}{r:=httptest.NewRequest(method,"http://localhost/api/auth/navigation/tabs-order",nil);w:=httptest.NewRecorder();mux.ServeHTTP(w,r);if w.Code!=404{t.Fatalf("dormant route mounted: %s %d",method,w.Code)}}
}
