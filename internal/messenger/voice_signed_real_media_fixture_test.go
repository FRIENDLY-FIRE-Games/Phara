//go:build phara_voice_signed_media_fixture

package messenger

// Explicit synthetic local Desktop fixture only: actual auth DB signed owner
// claim/status -> actual Messenger ACL -> actual pinned SFU generated audio.
// Browser process joins same verified private loopback namespace via fixture
// runner. No production route, actual WAN provider, keys or host ports.
import (
 "context"
 "crypto/ed25519"
 "encoding/json"
 "errors"
 "net"
 "net/http"
 "os"
 "strings"
 "sync"
 "testing"
 "time"
 "github.com/jackc/pgx/v5/pgxpool"
 "phara/internal/auth"
 "phara/internal/platform"
 "phara/internal/voicepermitreview"
)

const signedMediaMessengerDSN="postgres://phara_voice_messenger_fixture:synthetic-messenger-only@127.0.0.1:5432/phara_voice_messenger_fixture?sslmode=disable"
type signedMediaEvidence struct{Packets,Samples,Selected [2]int;CameraDenied,ScreenDenied,ZeroCapture bool}
type signedMediaRound struct{tokens []string; delivered,revoked,reported,disconnected bool;media chan signedMediaEvidence;done chan struct{}}
type signedMediaBridge struct{mu sync.Mutex;secret string;rounds [2]*signedMediaRound;ready [2]chan struct{};readySeen [2]bool}
func(b *signedMediaBridge)ServeHTTP(w http.ResponseWriter,r *http.Request){
 w.Header().Set("Cache-Control","no-store")
 host,_,e:=net.SplitHostPort(r.RemoteAddr);if e!=nil||host!="127.0.0.1"||r.Header.Get("X-Phara-Fixture")!=b.secret||r.URL.RawQuery!=""||r.URL.ForceQuery{http.Error(w,"fixture denied",403);return}
 paths:=strings.Split(r.URL.Path,"/");if len(paths)!=3||(paths[1]!="1"&&paths[1]!="2"){http.NotFound(w,r);return};i:=0;if paths[1]=="2"{i=1}
 b.mu.Lock();defer b.mu.Unlock();if paths[2]=="ready"{if r.Method!="POST"||b.readySeen[i]{http.Error(w,"fixture denied",409);return};b.readySeen[i]=true;close(b.ready[i]);w.WriteHeader(204);return};round:=b.rounds[i];if round==nil{w.WriteHeader(204);return}
 switch paths[2]{
 case "tokens":if r.Method!="GET"||round.delivered{http.Error(w,"fixture denied",409);return};round.delivered=true;w.Header().Set("Content-Type","application/json");_ = json.NewEncoder(w).Encode(round.tokens);round.tokens=nil
 case "media":if r.Method!="POST"||!round.delivered||round.reported{http.Error(w,"fixture denied",409);return};var data signedMediaEvidence;d:=json.NewDecoder(http.MaxBytesReader(w,r.Body,2048));d.DisallowUnknownFields();if d.Decode(&data)!=nil{http.Error(w,"fixture denied",400);return};round.reported=true;round.media<-data;w.WriteHeader(204)
 case "command":if r.Method!="GET"||!round.reported{http.Error(w,"fixture denied",409);return};if !round.revoked{w.WriteHeader(204);return};_,_=w.Write([]byte("REVOKED"))
 case "disconnected":if r.Method!="POST"||!round.revoked||round.disconnected{http.Error(w,"fixture denied",409);return};round.disconnected=true;close(round.done);w.WriteHeader(204)
 default:http.NotFound(w,r)
 }
}
type signedMediaRemoval struct{*LiveKitVoice;failOnce bool}
func(r *signedMediaRemoval)RemoveParticipant(ctx context.Context,room,participant string)error{if r.failOnce{r.failOnce=false;return errVoiceUnavailable};return r.LiveKitVoice.RemoveParticipant(ctx,room,participant)}

func TestVoiceSignedAuthorityRealMediaReview(t *testing.T){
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
 for i:=0;i<2;i++{
		select{case <-bridge.ready[i]:case <-ctx.Done():t.Fatal("browser readiness timeout")}
  grant,e:=fixture.ApproveClaim(ctx,room.ID);if e!=nil{t.Fatal("actual owner claim",e)}
  transport:=&signedMediaRemoval{LiveKitVoice:live}
  constructor:=func(nonce string,now func()time.Time)(*VoiceController,*voiceCanaryWatchdogReview,error){return newVoiceCanaryWatchdogReview(store.Scope,grant.Permit.Intent.ManifestSHA256,grant.Permit.Permit,nonce,grant.Claim,grant.Runtime,grant.Authority,grant.Observer,grant.Status,now,key,secret,server.AuthorizeVoice,transport)}
  v,w,e:=constructor(grant.Permit.InstanceNonceSHA256,time.Now);if e!=nil{t.Fatal(e)};v.SetModerationStore(store)
  if _,e=v.Join(ctx,a,at,room.ID,voiceTabA);!errors.Is(e,errVoiceDenied){t.Fatal("claim without current status joined",e)}
  if !w.step(ctx,fixture.Observation(grant.Permit,false)){t.Fatal("actual signed PG owner status denied")}
  if i==0{if _,e=v.Join(ctx,b,bt,room.ID,voiceTabB);!errors.Is(e,errVoiceDenied){t.Fatal("allowlisted nonmember bypassed ACL")};if e=store.ChangeMember(ctx,fixture.Accounts[0],room.ID,fixture.Accounts[1],true);e!=nil{t.Fatal(e)}}
  if _,e=v.Join(ctx,outsider,ot,room.ID,voiceTabC);!errors.Is(e,errVoiceDenied){t.Fatal("outsider gained grant")}
  ja,e:=v.Join(ctx,a,at,room.ID,voiceTabA);if e!=nil{t.Fatal(e)};jb,e:=v.Join(ctx,b,bt,room.ID,voiceTabB);if e!=nil{t.Fatal(e)}
  sa,ra,e:=v.AuthorizeSignal(ctx,a,at,ja.Token,voiceTabA,true);if e!=nil{t.Fatal(e)};sb,rb,e:=v.AuthorizeSignal(ctx,b,bt,jb.Token,voiceTabB,true);if e!=nil{t.Fatal(e)};defer ra();defer rb()
  round:=&signedMediaRound{tokens:[]string{ja.Token,jb.Token},media:make(chan signedMediaEvidence,1),done:make(chan struct{})};bridge.mu.Lock();bridge.rounds[i]=round;bridge.mu.Unlock()
  ticker:=time.NewTicker(2*time.Second);var media signedMediaEvidence;got:=false
  for !got{select{case <-ctx.Done():ticker.Stop();t.Fatal("media fixture timeout");case media=<-round.media:got=true;case <-ticker.C:if !w.step(ctx,fixture.Observation(grant.Permit,false)){ticker.Stop();t.Fatal("actual status refresh failed during audio")}}};ticker.Stop()
  if media.Packets[0]<50||media.Packets[1]<50||media.Samples[0]<10000||media.Samples[1]<10000||media.Selected[0]<1||media.Selected[1]<1||!media.CameraDenied||!media.ScreenDenied||!media.ZeroCapture{t.Fatal("actual bidirectional audio receipt incomplete")}
  active,e:=live.ActiveParticipants(ctx,v.room(room.ID));if e!=nil||len(active)!=2||!active[ja.Session.ParticipantID]||!active[jb.Session.ParticipantID]{t.Fatal("actual SFU active set mismatch")}
  var list struct{Participants []struct{Identity string `json:"identity"`;Permission json.RawMessage `json:"permission"`} `json:"participants"`};if e=live.call(ctx,"ListParticipants",v.room(room.ID),false,map[string]string{"room":v.room(room.ID)},&list);e!=nil||len(list.Participants)!=2{t.Fatal("actual permission receipt absent")};seen:=map[string]bool{};for _,p:=range list.Participants{g,e:=normalizeCanaryPermissionReceipt(p.Permission);if e!=nil||!g.audioOnly()||!active[p.Identity]||seen[p.Identity]{t.Fatal("actual audio-only receipt mismatch")};seen[p.Identity]=true}
  transport.failOnce=true
  if i==0{if e=fixture.Revoke(ctx,grant.Permit);e!=nil{t.Fatal(e)};if w.step(ctx,fixture.Observation(grant.Permit,false)){t.Fatal("revoked durable status kept audio")}}else{if w.step(ctx,fixture.Observation(grant.Permit,true)){t.Fatal("stale signed observer kept audio")};if e=fixture.Revoke(ctx,grant.Permit);e!=nil{t.Fatal(e)}}
  for _,signal:=range []context.Context{sa,sb}{select{case <-signal.Done():default:t.Fatal("both signaling contexts not canceled")}}
  v.Reconcile(ctx);if len(v.sessions)!=0||len(v.blocked)!=1{t.Fatal("controlled failed actual removal not retained")};v.Reconcile(ctx);if len(v.blocked)!=0{t.Fatal("actual private removal retry failed")}
  deadline:=time.Now().Add(5*time.Second);for {active,e=live.ActiveParticipants(ctx,v.room(room.ID));if e==nil&&len(active)==0{break};if time.Now().After(deadline){t.Fatal("actual SFU room participants remain")};time.Sleep(100*time.Millisecond)}
  bridge.mu.Lock();round.revoked=true;bridge.mu.Unlock();select{case <-round.done:case <-time.After(10*time.Second):t.Fatal("both actual SDK clients did not disconnect")}
  if w.step(ctx,fixture.Observation(grant.Permit,false)){t.Fatal("fresh status reopened old controller")}
  newNonce,e:=voicepermitreview.NewPollNonce();if e!=nil{t.Fatal(e)};if _,_,e=constructor(newNonce,time.Now);e==nil{t.Fatal("new controller instance accepted old claim")}
  restarted,restartWatch,e:=constructor(grant.Permit.InstanceNonceSHA256,time.Now);if e!=nil{t.Fatal("unexpected early cryptographic expiry",e)};if _,e=restarted.Join(ctx,a,at,room.ID,voiceTabA);!errors.Is(e,errVoiceDenied){t.Fatal("restarted controller admitted without status")};if restartWatch.step(ctx,fixture.Observation(grant.Permit,false)){t.Fatal("restarted controller reopened revoked DB claim")}
  if _,_,e=constructor(grant.Permit.InstanceNonceSHA256,func()time.Time{return time.Unix(grant.Permit.LeaseUntilUnix,0)});e==nil{t.Fatal("expired signed claim accepted on restart")}
  t.Logf("PASS round=%d two actual audio clients packets=%v decoded=%v selected loopback=%v; exact signed status/stale revoke canceled both signals and removed room participants",i+1,media.Packets,media.Samples,media.Selected)
 }
}
