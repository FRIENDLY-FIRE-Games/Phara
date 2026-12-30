//go:build phara_voice_signed_media_fixture

package messenger

// New actual startup integration gate. The original signed authority/SFU
// fixture remains unchanged. This test exercises the actual Server startup
// composition, ephemeral runtime key, owner claim/status transport, exact
// accepted member scope, optional-social deny and real audio/disconnect.
import (
 "bytes"
 "context"
 "crypto/ed25519"
 "encoding/json"
 "errors"
 "net"
 "net/http"
 "net/http/httptest"
 "os"
 "strings"
 "strconv"
 "sync/atomic"
 "testing"
 "time"
 "github.com/jackc/pgx/v5/pgxpool"
 "phara/internal/auth"
 "phara/internal/platform"
 "phara/internal/voicepermitreview"
)

func TestVoiceCanaryStartupReviewActualMedia(t *testing.T){
 if os.Getenv("PHARA_VOICE_SIGNED_MEDIA_LOCAL_FIXTURE")!="1"{t.Skip("explicit isolated synthetic local fixture required")}
 if os.Getuid()!=10001||os.Getgid()!=10001||os.Getenv("GITHUB_ACTIONS")!=""||os.Getenv("RUNNER_ENVIRONMENT")!=""{t.Fatal("wrong fixture identity")}
 ns,e:=os.Readlink("/proc/self/ns/net");if e!=nil||ns!=os.Getenv("PHARA_VOICE_SIGNED_MEDIA_NS")||ns==""{t.Fatal("namespace mismatch")}
 status,e:=os.ReadFile("/proc/self/status");if e!=nil||!strings.Contains(string(status),"NoNewPrivs:\t1"){t.Fatal("privilege receipt absent")};for _,cap:=range []string{"CapInh","CapPrm","CapEff","CapBnd","CapAmb"}{if !strings.Contains(string(status),cap+":\t0000000000000000"){t.Fatal("nonzero fixture capabilities")}}
 interfaces,e:=net.Interfaces();if e!=nil||len(interfaces)!=1||interfaces[0].Name!="lo"{t.Fatal("not loopback-only")};routes,e:=os.ReadFile("/proc/net/route");if e!=nil||len(strings.Split(strings.TrimSpace(string(routes)),"\n"))!=1{t.Fatal("IPv4 route outside loopback")}
 v6,e:=os.ReadFile("/proc/net/ipv6_route");if e!=nil{t.Fatal("IPv6 route receipt unavailable")};for _,line:=range strings.Split(string(v6),"\n"){f:=strings.Fields(line);if len(f)==0{continue};if len(f)!=10||f[9]!="lo"||f[0]==strings.Repeat("0",32)&&f[1]=="00"&&f[8]!="00200200"&&f[8]!="00200201"{t.Fatal("IPv6 route outside loopback")}}
 ctx,cancel:=context.WithTimeout(t.Context(),110*time.Second);defer cancel()
 ownerDB,e:=pgxpool.New(ctx,auth.VoiceSignedMediaOwnerDSN);if e!=nil{t.Fatal(e)};defer ownerDB.Close()
 fixture,e:=auth.NewVoiceSignedMediaFixture(ctx,ownerDB);if e!=nil{t.Fatal("actual owner fixture",e)};defer fixture.Close()
 db,e:=pgxpool.New(ctx,signedMediaMessengerDSN);if e!=nil{t.Fatal(e)};defer db.Close()
 var ready bool;if e=db.QueryRow(ctx,`SELECT current_database()='phara_voice_messenger_fixture' AND current_user='phara_voice_messenger_fixture' AND inet_server_addr()='127.0.0.1'::inet AND inet_client_addr()='127.0.0.1'::inet AND to_regclass('messenger_schema_migrations') IS NULL`).Scan(&ready);e!=nil||!ready{t.Fatal("separate fresh Messenger DB receipt",e)}
 // Actual owner/messenger role boundary: neither role can connect to the
 // other's disposable DB. The real member ACL still uses Messenger DB only.
 if _,e=ownerDB.Exec(ctx,`SELECT 1 FROM messenger_schema_migrations`);e==nil{t.Fatal("owner DB unexpectedly contains Messenger tables")}
 store:=Store{DB:db,Scope:fixture.Scope};if e=store.Migrate(ctx);e!=nil{t.Fatal("actual Messenger migration",e)}
 var version int;if e=db.QueryRow(ctx,`SELECT max(version) FROM messenger_schema_migrations`).Scan(&version);e!=nil||version!=9{t.Fatal("Messenger schema9 receipt",e)}
 if _,e=db.Exec(ctx,`SELECT 1 FROM phara_accounts`);e==nil{t.Fatal("Messenger DB unexpectedly contains auth rows")}
 room,e:=store.CreateChannel(ctx,fixture.Accounts[0],channelInput{Kind:"voice",Visibility:"private",Name:"Synthetic signed canary"});if e!=nil{t.Fatal(e)}
 pub,priv,e:=ed25519.GenerateKey(nil);if e!=nil{t.Fatal(e)};signer:=platform.Signer{KeyID:"signed-canary-fixture",Key:priv};verifier:=platform.Verifier{Scope:store.Scope,Audience:"messenger",Keys:map[string]ed25519.PublicKey{"signed-canary-fixture":pub}}
 identity:=&socialFixtureIdentity{tickets:map[string]bool{}};server:=Server{Store:store,Identity:identity,Tickets:verifier,PublicOrigin:"http://127.0.0.1:19081"}
 key,secret:=os.Getenv("PHARA_VOICE_SIGNED_MEDIA_KEY"),[]byte(os.Getenv("PHARA_VOICE_SIGNED_MEDIA_SECRET"));if !strings.HasPrefix(key,"canary-fixture-")||len(secret)!=64{t.Fatal("synthetic SFU key receipt")}
 live,e:=NewLiveKitVoice("http://127.0.0.1:7880",key,secret);if e!=nil{t.Fatal(e)}
 bridge:=&signedMediaBridge{secret:os.Getenv("PHARA_VOICE_SIGNED_MEDIA_HANDOFF"),ready:[2]chan struct{}{make(chan struct{}),make(chan struct{})}};if !voicepermitreview.ReviewHash(bridge.secret){t.Fatal("fixture handoff receipt missing")}
 listener,e:=net.Listen("tcp","127.0.0.1:19082");if e!=nil{t.Fatal(e)};control:=&http.Server{Handler:bridge,ReadHeaderTimeout:2*time.Second};go control.Serve(listener);defer control.Close()
 actor:=func(account int64)(platform.Capability,string){t.Helper();cap:=platform.Capability{Subject:account,SessionID:platform.RandomID(),SessionEpoch:1,Permissions:[]string{"messenger:access"}};ticket,e:=signer.Issue(cap,time.Now(),store.Scope,time.Now().Add(time.Hour));if e!=nil{t.Fatal(e)};cap,e=verifier.Verify(ticket,time.Now());if e!=nil{t.Fatal(e)};identity.add(ticket);return cap,ticket}
 a,at:=actor(fixture.Accounts[0]);b,bt:=actor(fixture.Accounts[1]);outsider,ot:=actor(fixture.Accounts[1]+1)
 if e=store.ChangeMember(ctx,fixture.Accounts[0],room.ID,fixture.Accounts[1],true);e!=nil{t.Fatal(e)}
 for i:=0;i<2;i++{
  select{case <-bridge.ready[i]:case <-ctx.Done():t.Fatal("browser readiness timeout")}
  runtimeServer:=server;runCtx,runCancel:=context.WithCancel(ctx);defer runCancel()
  var stale atomic.Bool;var startup auth.VoiceSignedMediaStartupFixture;var process VoiceCanaryStartupRequest;var bound VoiceCanaryStartupInputs
  provider:=func(ctx context.Context,r VoiceCanaryStartupRequest)(VoiceCanaryStartupInputs,error){
   if r.Scope!=store.Scope{return VoiceCanaryStartupInputs{},errVoiceDenied};process=r
   var e error;startup,e=fixture.PrepareStartup(ctx,room.ID,r.InstanceNonceSHA256,r.RuntimePublicKey);if e!=nil{return VoiceCanaryStartupInputs{},e}
   current:=voicepermitreview.Claim{Permit:startup.PermitID,Intent:startup.Intent,InstanceNonceSHA256:r.InstanceNonceSHA256}
   bound=VoiceCanaryStartupInputs{ManifestSHA256:startup.Intent.ManifestSHA256,PermitID:startup.PermitID,Intent:startup.Intent,Claim:startup.Claim,Status:startup.Status,Collect:func(context.Context)(voicepermitreview.Signed,error){return fixture.Observation(current,stale.Load()),nil},Authority:startup.Authority,Observer:startup.Observer,SFUOrigin:"http://127.0.0.1:7880",SFUKey:key,SFUSecret:secret};return bound,nil
  }
  if e=runtimeServer.StartVoiceCanary(runCtx,provider);e!=nil{t.Fatal("actual trusted startup composition",e)}
  v:=runtimeServer.Voice;if v==nil||runtimeServer.VoiceMedia==nil||!v.canary.requireStatus||v.maxRooms!=1||v.maxParticipants!=2{t.Fatal("startup did not install exact narrow canary")}
  current:=voicepermitreview.Claim{Permit:startup.PermitID,Intent:startup.Intent,InstanceNonceSHA256:process.InstanceNonceSHA256}
  handler:=runtimeServer.Handler()
  callBound:=func(method,path,ticket,bound string,body any,upgrade bool)*httptest.ResponseRecorder{t.Helper();raw,_:=json.Marshal(body);r:=httptest.NewRequest(method,path,bytes.NewReader(raw));r.Header.Set("Origin",runtimeServer.PublicOrigin);r.Header.Set("X-Phara-Capability",ticket);if bound!=""{r.Header.Set("X-Phara-Account",bound)};r.Header.Set("Content-Type","application/json");if upgrade{r.Header.Set("Upgrade","websocket")};w:=httptest.NewRecorder();handler.ServeHTTP(w,r);return w}
  call:=func(method,path,ticket string,body any,upgrade bool)*httptest.ResponseRecorder{t.Helper();cap,e:=verifier.Verify(ticket,time.Now());if e!=nil{t.Fatal("fixture current signed subject invalid")};return callBound(method,path,ticket,strconv.FormatInt(cap.Subject,10),body,upgrade)}
  if missing:=callBound("GET",voiceBase+"/voice/status",at,"",nil,false);missing.Code!=401{t.Fatal("missing current account binding accepted",missing.Code)}
  if foreign:=callBound("GET",voiceBase+"/voice/status",at,strconv.FormatInt(b.Subject,10),nil,false);foreign.Code!=401{t.Fatal("foreign current account binding accepted",foreign.Code)}
  capabilities:=func(ticket string)(bool,bool){t.Helper();w:=call("GET",voiceBase+"/session",ticket,nil,false);var out struct{Capabilities []string `json:"capabilities"`};if w.Code!=200||json.Unmarshal(w.Body.Bytes(),&out)!=nil{t.Fatal("session capability unavailable",w.Code)};voice,social:=false,false;for _,c:=range out.Capabilities{if c=="voice-v1"{voice=true};if c=="voice-social-v1"{social=true}};return voice,social}
  status:=func(ticket string)bool{t.Helper();w:=call("GET",voiceBase+"/voice/status",ticket,nil,false);var out map[string]bool;if w.Code!=200||json.Unmarshal(w.Body.Bytes(),&out)!=nil{t.Fatal("voice status endpoint failed",w.Code)};return out["enabled"]}
  if !status(at)||!status(bt)||status(ot){t.Fatal("status exposed outside exact current approved member scope")}
  for _,ticket:=range []string{at,bt}{voice,social:=capabilities(ticket);if !voice||social{t.Fatal("exact accepted canary capability projection mismatch")}};if voice,social:=capabilities(ot);voice||social{t.Fatal("outsider session voice capability leaked")}
  if _,e=v.Join(ctx,outsider,ot,room.ID,voiceTabC);!errors.Is(e,errVoiceDenied){t.Fatal("outsider gained grant")}
  ja,e:=v.Join(ctx,a,at,room.ID,voiceTabA);if e!=nil{t.Fatal(e)};jb,e:=v.Join(ctx,b,bt,room.ID,voiceTabB);if e!=nil{t.Fatal(e)}
  ring:=call("POST",voiceBase+"/voice/"+ja.Session.ID+"/ring/"+strconv.FormatInt(fixture.Accounts[1],10),at,map[string]any{"clientId":voiceTabA,"requestId":platform.RandomID(),"participantId":jb.Session.ParticipantID},false);if ring.Code!=http.StatusServiceUnavailable{t.Fatal("canary optional ring not denied",ring.Code)}
  reaction:=call("POST",voiceBase+"/voice/"+ja.Session.ID+"/reaction",at,map[string]any{"clientId":voiceTabA,"requestId":platform.RandomID(),"emoji":"👍","clientSequence":1},false);if reaction.Code!=http.StatusServiceUnavailable{t.Fatal("canary optional reaction not denied",reaction.Code)}
  socket:=call("GET",voiceBase+"/voice/events",at,nil,true);if socket.Code!=http.StatusServiceUnavailable{t.Fatal("canary optional socket not denied",socket.Code)}
  if prefs:=call("GET",voiceBase+"/voice/preferences",at,nil,false);prefs.Code!=200{t.Fatal("own DND prefs unexpectedly changed",prefs.Code)}
  sa,ra,e:=v.AuthorizeSignal(ctx,a,at,ja.Token,voiceTabA,true);if e!=nil{t.Fatal(e)};sb,rb,e:=v.AuthorizeSignal(ctx,b,bt,jb.Token,voiceTabB,true);if e!=nil{t.Fatal(e)};defer ra();defer rb()
  round:=&signedMediaRound{tokens:[]string{ja.Token,jb.Token},media:make(chan signedMediaEvidence,1),done:make(chan struct{})};bridge.mu.Lock();bridge.rounds[i]=round;bridge.mu.Unlock()
  var media signedMediaEvidence;select{case <-ctx.Done():t.Fatal("media fixture timeout");case <-sa.Done():t.Fatal("startup signal closed before media");case media=<-round.media:}
  if media.Packets[0]<50||media.Packets[1]<50||media.Samples[0]<10000||media.Samples[1]<10000||media.Selected[0]<1||media.Selected[1]<1||!media.CameraDenied||!media.ScreenDenied||!media.ZeroCapture{t.Fatal("actual startup bidirectional audio receipt incomplete")}
  active,e:=live.ActiveParticipants(ctx,v.room(room.ID));if e!=nil||len(active)!=2||!active[ja.Session.ParticipantID]||!active[jb.Session.ParticipantID]{t.Fatal("actual SFU active set mismatch")}
  var list struct{Participants []struct{Identity string `json:"identity"`;Permission json.RawMessage `json:"permission"`} `json:"participants"`};if e=live.call(ctx,"ListParticipants",v.room(room.ID),false,map[string]string{"room":v.room(room.ID)},&list);e!=nil||len(list.Participants)!=2{t.Fatal("actual permission receipt absent")};seen:=map[string]bool{};for _,p:=range list.Participants{g,e:=normalizeCanaryPermissionReceipt(p.Permission);if e!=nil||!g.audioOnly()||!active[p.Identity]||seen[p.Identity]{t.Fatal("actual audio-only receipt mismatch")};seen[p.Identity]=true}
  if i==0{if e=fixture.Revoke(ctx,current);e!=nil{t.Fatal(e)}}else{stale.Store(true)}
  closeDeadline:=time.NewTimer(10*time.Second);for _,signal:=range []context.Context{sa,sb}{select{case <-signal.Done():case <-closeDeadline.C:t.Fatal("actual startup watchdog did not cancel both signals")}};closeDeadline.Stop()
  if i==1{if e=fixture.Revoke(ctx,current);e!=nil{t.Fatal(e)}}
  deadline:=time.Now().Add(5*time.Second);for {active,e=live.ActiveParticipants(ctx,v.room(room.ID));v.mu.Lock();empty:=len(v.sessions)==0&&len(v.blocked)==0;v.mu.Unlock();if e==nil&&len(active)==0&&empty{break};if time.Now().After(deadline){t.Fatal("actual startup watchdog SFU participants remain")};time.Sleep(100*time.Millisecond)}
  bridge.mu.Lock();round.revoked=true;bridge.mu.Unlock();select{case <-round.done:case <-time.After(10*time.Second):t.Fatal("both actual SDK clients did not disconnect")}
  if status(at)||status(bt){t.Fatal("terminal canary status still enabled")};if voice,social:=capabilities(at);voice||social{t.Fatal("terminal session capability still enabled")};if _,e=v.Join(ctx,a,at,room.ID,voiceTabA);!errors.Is(e,errVoiceDenied){t.Fatal("terminal controller reopened")}
  // New process generates its own nonce/key. A provider returning cached
  // prior isolated inputs cannot reopen through the old claim or observer.
  stale.Store(false);restarted:=server;oldProvider:=func(context.Context,VoiceCanaryStartupRequest)(VoiceCanaryStartupInputs,error){return bound,nil};if e=restarted.StartVoiceCanary(ctx,oldProvider);e==nil||restarted.Voice!=nil||restarted.VoiceMedia!=nil{t.Fatal("new startup accepted cached old instance")}
  runCancel()
  t.Logf("PASS startup round=%d two actual audio clients packets=%v decoded=%v selected loopback=%v; exact scoped status, optional ring/reaction/socket denied, actual owner revoke/stale watchdog canceled both and emptied participants",i+1,media.Packets,media.Samples,media.Selected)
 }
}
