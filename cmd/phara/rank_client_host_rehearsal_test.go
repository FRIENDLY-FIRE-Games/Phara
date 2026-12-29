//go:build phara_rank_rehearsal

package main

import (
 "context"
 "net/http"
 "os"
 "path/filepath"
 "testing"
 "time"
 "github.com/jackc/pgx/v5/pgxpool"
 "phara/internal/auth"
)

// Dedicated actual normal asset mux and auth routes for a browser running on
// the same disposable hosted runner. Mode switch is a test-only server file,
// never a client flag, a production mount, or an exposed HTTP operation.
func TestRankedClientHostRehearsal(t *testing.T){
 if os.Getenv("PHARA_RANK_CLIENT_HOST")!="1"||os.Getenv("PGDATABASE")!="phara_rank_startup_additive_fixture"{t.Skip("dedicated client host rehearsal")}
 ctx,cancel:=context.WithTimeout(t.Context(),3*time.Minute);defer cancel()
 db,e:=pgxpool.New(ctx,"");if e!=nil{t.Fatal(e)};defer db.Close()
 if e=auth.CheckRankedNormalRehearsalSchema(ctx,db);e!=nil{t.Fatal(e)}
 const origin="http://127.0.0.1:18100"
 key:=os.Getenv("PHARA_AUTH_KEY");if key==""{t.Fatal("synthetic key absent")}
 modeDir:=os.Getenv("PHARA_RANK_CLIENT_MODE_DIR");if modeDir!="/control"{t.Fatal("unexpected synthetic control path")}
 readiness:=func(ctx context.Context)error{return auth.CheckRankedNormalRehearsalSchema(ctx,db)}
 makeMux:=func(on bool)*http.ServeMux{t.Helper();app,e:=auth.New(db,origin,key);if e!=nil{t.Fatal(e)};app.SetDiagnosticsReadiness(readiness);h,e:=newHandler(os.DirFS(os.Getenv("PHARA_RANK_FIXTURE_WEB")),readiness);if e!=nil{t.Fatal(e)};app.Register(h);images:=t.TempDir();app.RegisterClientReleases(h,os.DirFS(t.TempDir()));app.RegisterDocumentImages(h,images);app.RegisterTaskAttachments(h,images,26214400);app.RegisterAccountMail(ctx,h,auth.SMTP{});if e=app.RegisterAgent(ctx,h,"127.0.0.1:18100",false,"",images);e!=nil{t.Fatal(e)};if on{if e=app.RegisterRankedNormalRehearsal(ctx,h);e!=nil{t.Fatal(e)}};return h}
 off,on:=makeMux(false),makeMux(true)
 handler:=http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){if _,e:=os.Stat(filepath.Join(modeDir,"on"));e==nil{on.ServeHTTP(w,r)}else{off.ServeHTTP(w,r)}})
 stopped:=make(chan error,1);go func(){stopped<-serve(ctx,"127.0.0.1:18100",handler)}()
 defer func(){cancel();select{case e:=<-stopped:if e!=nil{t.Error(e)};case <-time.After(5*time.Second):t.Error("fixture server did not stop")}}()
 ticker:=time.NewTicker(100*time.Millisecond);defer ticker.Stop()
 for{select{case <-ctx.Done():t.Fatal("browser fixture timed out");case <-ticker.C:if _,e:=os.Stat(filepath.Join(modeDir,"done"));e==nil{return}}}
}
