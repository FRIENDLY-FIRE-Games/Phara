//go:build phara_quiet_pair_fixture

package messenger

import (
 "bytes"
 "context"
 "encoding/json"
 "fmt"
 "net"
 "net/http"
 "os"
 "sync/atomic"
 "testing"
 "time"

 "github.com/jackc/pgx/v5/pgxpool"
 "phara/internal/auth"
 "phara/internal/platform"
 "phara/internal/quietdelivery"
)
func runActualMentionBrowserPairReview(t *testing.T,ctx context.Context,store Store,od,md *pgxpool.Pool,f auth.QuietMentionPairFixture,seed quietdelivery.ProspectiveFenceSeed,input OrdinaryMentionRuntimeConfig,tickets platform.Verifier,senderTicket,recipientTicket string){
 t.Helper();if os.Getenv("PHARA_QUIET_MENTION_BROWSER_FIXTURE")!="1"{t.Fatal("explicit browser fixture only")}
 const origin="http://127.0.0.1:19092"
 owner,cookie,e:=f.BrowserAuthFixture();if e!=nil{t.Fatal(e)}
 identity:=&socialFixtureIdentity{tickets:map[string]bool{}};identity.add(senderTicket);identity.add(recipientTicket)
 app:=Server{Store:store,Identity:identity,Tickets:tickets,PublicOrigin:origin,Hub:NewMessageHub()}
 stop,e:=app.PrepareOrdinaryMentionRuntime(ctx,"1",input);if e!=nil{t.Fatal(e)};defer stop()
 normal:=app.Handler()
 room,e:=store.CreateChannel(ctx,f.Epoch.Actor,channelInput{Kind:"text",Visibility:"private",Name:"Actual mention browser fixture"});if e!=nil{t.Fatal(e)}
 if e=store.ChangeMember(ctx,f.Epoch.Actor,room.ID,f.Recipient,true);e!=nil{t.Fatal(e)}
 var boot,verified atomic.Bool;var dispatch atomic.Value;finished:=make(chan struct{},1)
 mux:=http.NewServeMux();mux.HandleFunc("GET /fixture/ready",func(w http.ResponseWriter,r *http.Request){w.WriteHeader(204)})
 current:=func(r *http.Request)bool{c,e:=r.Cookie("phara_session");return e==nil&&c.Value==cookie}
 mux.HandleFunc("POST /fixture/bootstrap",func(w http.ResponseWriter,r *http.Request){if r.Header.Get("Origin")!=origin||!boot.CompareAndSwap(false,true){http.Error(w,"unavailable",403);return};http.SetCookie(w,&http.Cookie{Name:"phara_session",Value:cookie,HttpOnly:true,Path:"/",SameSite:http.SameSiteLaxMode});response(w,200,map[string]any{"accountId":f.Recipient,"scope":seed.Binding.Scope})})
 mux.HandleFunc("GET /fixture/state",func(w http.ResponseWriter,r *http.Request){if !current(r){http.Error(w,"unavailable",403);return};value,_:=dispatch.Load().(string);response(w,200,map[string]any{"verified":verified.Load(),"dispatch":value})})
 mux.HandleFunc("POST /fixture/finished",func(w http.ResponseWriter,r *http.Request){if r.Header.Get("Origin")!=origin||!current(r)||!verified.Load(){http.Error(w,"unavailable",403);return};w.WriteHeader(204);if e:=http.NewResponseController(w).Flush();e==nil{select{case finished<-struct{}{}:default:}}})
 for _,path:=range []string{"/api/auth/personal/presence-review/connect","/api/auth/personal/presence-review/heartbeat","/api/auth/personal/presence-review/close"}{mux.Handle(path,owner)}
 mux.HandleFunc("GET /api/messenger/v1/session",func(w http.ResponseWriter,r *http.Request){if !current(r)||len(r.Header.Values("X-Phara-Capability"))!=0{http.Error(w,"unavailable",403);return};r.Header.Set("X-Phara-Capability",recipientTicket);normal.ServeHTTP(w,r)})
 mux.HandleFunc("GET "+ordinaryMentionReceiverPath,func(w http.ResponseWriter,r *http.Request){
  // Exact fixture recipient gateway injection only after actual owner session
  // cookie. Normal Messenger route then independently verifies capability and
  // actual owner lease by private mTLS on this exact connection.
  if !current(r)||len(r.Header.Values("X-Phara-Capability"))!=0{http.Error(w,"unavailable",403);return};r.Header.Set("X-Phara-Capability",recipientTicket);normal.ServeHTTP(w,r)
 })
 path:="/api/messenger/v1/channels/"+room.ID+"/messages"
 mux.HandleFunc("POST "+path,func(w http.ResponseWriter,r *http.Request){if r.Header.Get("X-Phara-Capability")!=senderTicket{http.Error(w,"unavailable",403);return};normal.ServeHTTP(w,r)})
 listener,e:=net.Listen("tcp4","0.0.0.0:19092");if e!=nil{t.Fatal(e)}
 srv:=&http.Server{Handler:mux,ReadHeaderTimeout:2*time.Second};done:=make(chan error,1);go func(){done<-srv.Serve(listener)}();defer func(){srv.Close();<-done}()
 tick:=time.NewTicker(10*time.Millisecond);defer tick.Stop()
 for {b:=app.mentionRuntime.broker;b.mu.Lock();slot:=b.slots[f.Recipient];armed:=slot!=nil&&slot.armed;b.mu.Unlock();if armed{break};select{case <-ctx.Done():t.Fatal(ctx.Err());case <-tick.C:}}
 // Actual normal registered message HTTP path, source is captured strictly
 // from its own committed message, not seeded by test or enumerated history.
 inputBody:=MessageInput{ClientMessageID:platform.RandomID(),SchemaVersion:MessageSchemaVersion,Body:json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"channelMention","attrs":{"kind":"here","serverScope":"`+seed.Binding.Scope+`"}}]}]}`)}
 raw,e:=json.Marshal(inputBody);if e!=nil{t.Fatal(e)}
 send:=func()(int,MessageResult){t.Helper();req,e:=http.NewRequestWithContext(ctx,"POST",origin+path,bytes.NewReader(raw));if e!=nil{t.Fatal(e)};req.Header.Set("Origin",origin);req.Header.Set("Content-Type","application/json");req.Header.Set("X-Phara-Capability",senderTicket);req.Header.Set("X-Phara-Account",fmt.Sprint(f.Epoch.Actor));client:=&http.Client{Timeout:3*time.Second,Transport:&http.Transport{Proxy:nil}};res,e:=client.Do(req);if e!=nil{t.Fatal(e)};defer res.Body.Close();var v MessageResult;if e=json.NewDecoder(res.Body).Decode(&v);e!=nil{t.Fatal(e)};return res.StatusCode,v}
 code,result:=send();if code!=201||result.Duplicate||!platform.ValidID(result.Message.ID)||bytes.Contains(result.Message.Body,[]byte("\"channelMention\""))||result.Message.PlainText!="@here"{t.Fatal("actual normal send",code)}
 var id string
 if e=md.QueryRow(ctx,`SELECT dispatch_id::text FROM messenger_channel_mention_review_intent WHERE message_id=$1::uuid AND recipient_id=$2`,result.Message.ID,f.Recipient).Scan(&id);e!=nil{t.Fatal(e)}
 for{var state string;var ack bool;e=md.QueryRow(ctx,`SELECT d.state,a.acknowledged_at IS NOT NULL AND a.unconfirmed_at IS NULL FROM messenger_channel_mention_review_dispatch d JOIN messenger_quiet_prospective_attempts a USING(dispatch_id) WHERE d.dispatch_id=$1::uuid`,id).Scan(&state,&ack);if e==nil&&state=="app-accepted"&&ack{break};select{case <-ctx.Done():t.Fatal("actual DOM socket ACK absent",ctx.Err());case <-tick.C:}}
 var odigest,wdigest,cdigest []byte
 if e=od.QueryRow(ctx,`SELECT permit_binding_sha256 FROM phara_quiet_prospective_permit_epochs WHERE dispatch_id=$1::uuid`,id).Scan(&odigest);e!=nil{t.Fatal(e)}
 if e=md.QueryRow(ctx,`SELECT permit_binding_sha256 FROM messenger_quiet_prospective_attempts WHERE dispatch_id=$1::uuid`,id).Scan(&wdigest);e!=nil{t.Fatal(e)}
 if e=md.QueryRow(ctx,`SELECT permit_digest FROM messenger_channel_mention_review_dispatch WHERE dispatch_id=$1::uuid`,id).Scan(&cdigest);e!=nil||len(odigest)!=32||!bytes.Equal(odigest,wdigest)||!bytes.Equal(odigest,cdigest){t.Fatal("actual ACK binding",e)}
 code,retry:=send();if code!=200||!retry.Duplicate||retry.Message.ID!=result.Message.ID{t.Fatal("exact retry",code)}
 var count int;if e=md.QueryRow(ctx,`SELECT count(*) FROM messenger_quiet_prospective_attempts`).Scan(&count);e!=nil||count!=1{t.Fatal("duplicate attempt",count,e)}
 unread,e:=store.UnreadCounts(ctx,f.Recipient);if e!=nil||unread.Unread!=1{t.Fatal("actual unread preserved",e)}
 dispatch.Store(id);verified.Store(true)
 select{case <-finished:case <-ctx.Done():t.Fatal(ctx.Err())}
 t.Log("PASS actual normal committed @here HTTP source, current browser owner lease, bounded postcommit broker, real same-socket DOM ACK and exact paired digest, duplicate send no repeat, unread unchanged")
}
