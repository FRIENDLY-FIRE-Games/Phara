//go:build phara_voice_signed_media_fixture

package auth

// Tagged disposable review fixture ONLY. The ordinary binary cannot construct
// this helper, endpoints, synthetic signing keys or fixture observations.
import (
 "bytes"
 "context"
 "crypto/ed25519"
 "crypto/tls"
 "crypto/x509"
 "encoding/base64"
 "encoding/json"
 "errors"
 "net/http"
 "net/http/httptest"
 "os"
 "strings"
 "sync/atomic"
 "time"
 "github.com/jackc/pgx/v5"
 "github.com/jackc/pgx/v5/pgxpool"
 "phara/internal/platform"
 "phara/internal/voicepermitreview"
)

var errVoiceSignedMediaFixture=errors.New("isolated signed media owner fixture unavailable")
const VoiceSignedMediaOwnerDSN="postgres://phara_voice_owner_fixture:synthetic-owner-only@127.0.0.1:5432/phara_voice_owner_fixture?sslmode=disable"

type VoiceSignedMediaFixture struct {
 s *Service
 db *pgxpool.Pool
 server *httptest.Server
 extraServers []*httptest.Server
 client *voicepermitreview.LoopbackClient
 clock atomic.Int64
 owner int64
 Scope string
 Accounts [2]int64
 session string
 secret []byte
 runtime,authority,observer ed25519.PrivateKey
 first bool
}

type VoiceSignedMediaGrant struct {
 Claim voicepermitreview.Signed
 Permit voicepermitreview.Claim
 Runtime ed25519.PrivateKey
 Authority,Observer ed25519.PublicKey
 Status voicepermitreview.Exchange
}

func voiceSignedMediaFixtureGuard()bool{
 if os.Getenv("PHARA_VOICE_SIGNED_MEDIA_LOCAL_FIXTURE")!="1"||os.Getenv("GITHUB_ACTIONS")!=""||os.Getenv("RUNNER_ENVIRONMENT")!=""||os.Getuid()!=10001||os.Getgid()!=10001{return false}
 ns,e:=os.Readlink("/proc/self/ns/net");if e!=nil||ns==""||ns!=os.Getenv("PHARA_VOICE_SIGNED_MEDIA_NS"){return false}
 status,e:=os.ReadFile("/proc/self/status");if e!=nil||!strings.Contains(string(status),"NoNewPrivs:\t1"){return false};for _,cap:=range []string{"CapInh","CapPrm","CapEff","CapBnd","CapAmb"}{if !strings.Contains(string(status),cap+":\t0000000000000000"){return false}}
 links,e:=os.ReadDir("/sys/class/net");if e!=nil||len(links)!=1||links[0].Name()!="lo"{return false};routes,e:=os.ReadFile("/proc/net/route");return e==nil&&len(strings.Split(strings.TrimSpace(string(routes)),"\n"))==1
}

func NewVoiceSignedMediaFixture(ctx context.Context,db *pgxpool.Pool)(*VoiceSignedMediaFixture,error){
 if !voiceSignedMediaFixtureGuard()||db==nil{return nil,errVoiceSignedMediaFixture}
 cfg:=db.Config().ConnConfig;if cfg.Host!="127.0.0.1"||cfg.Port!=5432||cfg.Database!="phara_voice_owner_fixture"||cfg.User!="phara_voice_owner_fixture"||len(cfg.Fallbacks)!=0{return nil,errVoiceSignedMediaFixture}
 var ready bool
 if e:=db.QueryRow(ctx,`SELECT current_database()='phara_voice_owner_fixture' AND current_user='phara_voice_owner_fixture' AND inet_server_addr()='127.0.0.1'::inet AND inet_client_addr()='127.0.0.1'::inet AND (SELECT max(version)=68 FROM phara_schema_migrations) AND NOT EXISTS(SELECT 1 FROM phara_accounts) AND NOT EXISTS(SELECT 1 FROM phara_platform_config WHERE capture_enabled) AND to_regclass('phara_draft_voice_canary_owner_actions') IS NULL`).Scan(&ready);e!=nil||!ready{return nil,errVoiceSignedMediaFixture}
 ddl,e:=os.ReadFile("/src/docs/draft-voice-canary-owner-actions.sql");if e!=nil{return nil,e};if _,e=db.Exec(ctx,string(ddl));e!=nil{return nil,e}
 const origin="http://127.0.0.1:18080";s,e:=New(db,origin,base64.StdEncoding.EncodeToString(make([]byte,32)));if e!=nil{return nil,e}
 f:=&VoiceSignedMediaFixture{s:s,db:db,secret:bytes.Repeat([]byte{74},20),runtime:ed25519.NewKeyFromSeed(bytes.Repeat([]byte{81},32)),authority:ed25519.NewKeyFromSeed(bytes.Repeat([]byte{82},32)),observer:ed25519.NewKeyFromSeed(bytes.Repeat([]byte{83},32)),first:true}
 f.clock.Store(time.Now().Add(-65*time.Second).UnixNano());s.now=func()time.Time{if v:=f.clock.Load();v!=0{return time.Unix(0,v).UTC()};return time.Now().UTC()}
 const password="signed media synthetic owner password!";const email="signed-media-owner@example.test"
 hash,e:=newPassword(password);if e!=nil{return nil,e};defer clear(hash)
 if e=db.QueryRow(ctx,`INSERT INTO phara_accounts(email,activated_at,totp_secret,password_hash,is_first_admin,last_totp_step) VALUES($1,$2,$3,$4,true,-1) RETURNING id`,email,s.now(),s.secrets.Seal(nil,nil,f.secret,[]byte(email)),hash).Scan(&f.owner);e!=nil{return nil,e}
 for i,email:=range []string{"signed-media-a@example.test","signed-media-b@example.test"}{if e=db.QueryRow(ctx,`INSERT INTO phara_accounts(email,activated_at,totp_secret) VALUES($1,$2,'') RETURNING id`,email,s.now()).Scan(&f.Accounts[i]);e!=nil{return nil,e}}
 if e=db.QueryRow(ctx,`SELECT server_scope::text FROM phara_platform_config WHERE singleton`).Scan(&f.Scope);e!=nil{return nil,e}
 mux:=http.NewServeMux();s.Register(mux)
 call:=func(path string,body any,totpCookie,name string)(string,error){raw,_:=json.Marshal(body);r:=httptest.NewRequest("POST",path,bytes.NewReader(raw));r.Header.Set("Origin",origin);r.Header.Set("Content-Type","application/json");if totpCookie!=""{r.AddCookie(&http.Cookie{Name:"phara_totp",Value:totpCookie})};w:=httptest.NewRecorder();mux.ServeHTTP(w,r);if w.Code!=200{return "",errVoiceSignedMediaFixture};for _,c:=range w.Result().Cookies(){if c.Name==name&&c.Value!=""{return c.Value,nil}};return "",errVoiceSignedMediaFixture}
 challenge,e:=call("/api/auth/login",map[string]string{"email":email,"password":password},"","phara_totp");if e!=nil{return nil,e};f.session,e=call("/api/auth/totp",map[string]string{"code":totpCode(f.secret,s.now().Unix()/30)},challenge,"phara_session");if e!=nil{return nil,e}
 pub:=f.runtime.Public().(ed25519.PublicKey);observer:=f.observer.Public().(ed25519.PublicKey)
 handler:=voicepermitreview.LoopbackHandler(func(ctx context.Context,x voicepermitreview.Signed)(voicepermitreview.Signed,error){return s.voiceCanaryClaimTransportReview(ctx,x,pub,observer,f.authority)},func(ctx context.Context,x voicepermitreview.Signed)(voicepermitreview.Signed,error){return s.voiceCanaryStatusTransportReview(ctx,x,pub,observer,f.authority)})
 f.server=httptest.NewUnstartedServer(handler);f.server.TLS=&tls.Config{MinVersion:tls.VersionTLS13};f.server.StartTLS();roots:=x509.NewCertPool();roots.AddCert(f.server.Certificate());f.client,e=voicepermitreview.NewLoopbackClient(f.server.URL,roots);if e!=nil{f.server.Close();return nil,e};return f,nil
}
func(f *VoiceSignedMediaFixture)Close(){if f.server!=nil{f.server.Close()};for _,server:=range f.extraServers{server.Close()};clear(f.runtime);clear(f.authority);clear(f.observer);clear(f.secret)}

// Synthetic independent signed receipt: public-shaped inert literal only;
// no real router, provider or outbound DNS/WAN lookup. Fresh fixture sample
// is regenerated for each status poll; stale sample is explicitly test-only.
func(f *VoiceSignedMediaFixture)Observation(p voicepermitreview.Claim,stale bool)voicepermitreview.Signed{
 now:=f.s.now();if stale{now=now.Add(-time.Minute)};wan:="8.8.8.8"
 receipt:=voicepermitreview.Observation{Permit:p.Permit,Scope:p.Intent.Scope,Manifest:p.Intent.ManifestSHA256,InstanceNonceSHA256:p.InstanceNonceSHA256,WAN:wan,External:wan,Node:wan,Site:[2]string{wan,wan},TURN:[2]string{wan,wan},SiteNoAAAA:[2]bool{true,true},TURNNoAAAA:[2]bool{true,true},CertificateHealthy:true,RuntimeIdentityVerified:true,RevocationHealthy:true,ObservedUnix:now.Unix(),SiteUnix:now.Unix(),TURNUnix:now.Unix()};out,_:=voicepermitreview.Sign(voicepermitreview.ObserverDomain,f.observer,receipt);return out
}
func(f *VoiceSignedMediaFixture)ApproveClaim(ctx context.Context,channel string)(VoiceSignedMediaGrant,error){
 if !voiceSignedMediaFixtureGuard()||!platform.ValidID(channel){return VoiceSignedMediaGrant{},errVoiceSignedMediaFixture}
 if f.first{f.clock.Store(time.Now().Add(-31*time.Second).UnixNano());f.first=false}
 now:=f.s.now();start:=time.Now().UTC().Truncate(time.Second).Add(2*time.Second);intent:=voiceCanaryOwnerIntent{Scope:f.Scope,Channel:channel,Accounts:f.Accounts,ManifestSHA256:strings.Repeat("a",64),MembershipSHA256:strings.Repeat("b",64),MaintenanceSHA256:strings.Repeat("c",64),StartUnix:start.Unix(),EndUnix:start.Add(5*time.Minute).Unix()};d,ok:=voiceCanaryOwnerDigest(intent);if !ok{return VoiceSignedMediaGrant{},errVoiceSignedMediaFixture}
 id:=platform.RandomID();handle,challenge:=newToken()
 e:=pgx.BeginFunc(ctx,f.db,func(tx pgx.Tx)error{a,e:=f.s.lockFreshOwnerIdentity(ctx,tx,f.owner,hashToken(f.session),false);if e!=nil{return e};_,e=tx.Exec(ctx,`INSERT INTO phara_draft_voice_canary_owner_actions(permit_id,challenge_hash,server_scope,actor_id,session_hash,session_epoch,authority_revision,purpose,intent_hash,channel_id,account_a,account_b,manifest_sha256,membership_sha256,maintenance_sha256,start_unix,end_unix,issued_at,expires_at,state) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,'prepared')`,id,challenge,f.Scope,f.owner,a.authority.sessionDigest[:],a.authority.epoch,a.authority.revision,voiceCanaryOwnerPurpose,d[:],channel,f.Accounts[0],f.Accounts[1],intent.ManifestSHA256,intent.MembershipSHA256,intent.MaintenanceSHA256,intent.StartUnix,intent.EndUnix,now,now.Add(freshOwnerActionTTL));return e});if e!=nil{return VoiceSignedMediaGrant{},e}
 result,e:=f.s.approveVoiceCanaryReview(ctx,f.owner,hashToken(f.session),handle,"signed media synthetic owner password!",totpCode(f.secret,now.Unix()/30));if e!=nil||result!=freshOwnerCommitted{return VoiceSignedMediaGrant{},errVoiceSignedMediaFixture}
 f.clock.Store(0);timer:=time.NewTimer(time.Until(start));defer timer.Stop();select{case <-ctx.Done():return VoiceSignedMediaGrant{},ctx.Err();case <-timer.C:}
 nonce,e:=voicepermitreview.NewPollNonce();if e!=nil{return VoiceSignedMediaGrant{},e};poll,e:=voicepermitreview.NewPollNonce();if e!=nil{return VoiceSignedMediaGrant{},e};observation:=f.Observation(voicepermitreview.Claim{Permit:id,Intent:intent,InstanceNonceSHA256:nonce},false)
 r:=voicepermitreview.ClaimRequest{Permit:id,InstanceNonceSHA256:nonce,PollNonce:poll,IssuedUnix:f.s.now().Unix(),Observation:observation};signed,ok:=voicepermitreview.Sign(voicepermitreview.ClaimRequestDomain,f.runtime,r);if !ok{return VoiceSignedMediaGrant{},errVoiceSignedMediaFixture};response,e:=f.client.Claim(ctx,signed);if e!=nil{return VoiceSignedMediaGrant{},e};pub:=f.authority.Public().(ed25519.PublicKey);claim,p,ok:=voicepermitreview.VerifyClaimResponse(response,signed,r,pub,f.s.now());if !ok{return VoiceSignedMediaGrant{},errVoiceSignedMediaFixture}
 return VoiceSignedMediaGrant{claim,p,f.runtime,pub,f.observer.Public().(ed25519.PublicKey),f.client.Status},nil
}
func(f *VoiceSignedMediaFixture)Revoke(ctx context.Context,p voicepermitreview.Claim)error{changed,e:=f.s.terminateVoiceCanaryReview(ctx,p.Permit,p.InstanceNonceSHA256,false);if e!=nil{return e};if !changed{return errVoiceSignedMediaFixture};return nil}

// Separate actual startup fixture: Messenger generates its own ephemeral
// runtime public key and process nonce, this tagged owner fixture creates a
// fresh actual approved intent and private TLS transport pinned to that key.
// It never signs the runtime claim request for Messenger.
type VoiceSignedMediaStartupFixture struct {
 PermitID string
 Intent voicepermitreview.Intent
 Authority,Observer ed25519.PublicKey
 Claim,Status voicepermitreview.Exchange
}
func(f *VoiceSignedMediaFixture)PrepareStartup(ctx context.Context,channel,instance string,runtime ed25519.PublicKey)(VoiceSignedMediaStartupFixture,error){
 if !voiceSignedMediaFixtureGuard()||!platform.ValidID(channel)||!voicepermitreview.ReviewHash(instance)||!voicepermitreview.DistinctKeys(runtime,f.authority.Public().(ed25519.PublicKey),f.observer.Public().(ed25519.PublicKey)){return VoiceSignedMediaStartupFixture{},errVoiceSignedMediaFixture}
 if f.first{f.clock.Store(time.Now().Add(-31*time.Second).UnixNano());f.first=false}
 now:=f.s.now();start:=time.Now().UTC().Truncate(time.Second).Add(2*time.Second);intent:=voiceCanaryOwnerIntent{Scope:f.Scope,Channel:channel,Accounts:f.Accounts,ManifestSHA256:strings.Repeat("a",64),MembershipSHA256:strings.Repeat("b",64),MaintenanceSHA256:strings.Repeat("c",64),StartUnix:start.Unix(),EndUnix:start.Add(5*time.Minute).Unix()};_,ok:=voiceCanaryOwnerDigest(intent);if !ok{return VoiceSignedMediaStartupFixture{},errVoiceSignedMediaFixture}
 prepared,e:=f.s.prepareVoiceCanaryOwnerReview(ctx,f.owner,hashToken(f.session),intent);if e!=nil{return VoiceSignedMediaStartupFixture{},e};id,handle:=prepared.PermitID,prepared.Handle
 result,e:=f.s.approveVoiceCanaryReview(ctx,f.owner,hashToken(f.session),handle,"signed media synthetic owner password!",totpCode(f.secret,now.Unix()/30));if e!=nil||result!=freshOwnerCommitted{return VoiceSignedMediaStartupFixture{},errVoiceSignedMediaFixture}
 f.clock.Store(0);timer:=time.NewTimer(time.Until(start));defer timer.Stop();select{case <-ctx.Done():return VoiceSignedMediaStartupFixture{},ctx.Err();case <-timer.C:}
 pub:=append(ed25519.PublicKey(nil),runtime...);authorityPub:=f.authority.Public().(ed25519.PublicKey);observerPub:=f.observer.Public().(ed25519.PublicKey)
 handler:=voicepermitreview.LoopbackHandler(func(ctx context.Context,x voicepermitreview.Signed)(voicepermitreview.Signed,error){return f.s.voiceCanaryClaimTransportReview(ctx,x,pub,observerPub,f.authority)},func(ctx context.Context,x voicepermitreview.Signed)(voicepermitreview.Signed,error){return f.s.voiceCanaryStatusTransportReview(ctx,x,pub,observerPub,f.authority)})
 server:=httptest.NewUnstartedServer(handler);server.TLS=&tls.Config{MinVersion:tls.VersionTLS13};server.StartTLS();roots:=x509.NewCertPool();roots.AddCert(server.Certificate());client,e:=voicepermitreview.NewLoopbackClient(server.URL,roots);if e!=nil{server.Close();return VoiceSignedMediaStartupFixture{},e};f.extraServers=append(f.extraServers,server)
 return VoiceSignedMediaStartupFixture{PermitID:id,Intent:intent,Authority:authorityPub,Observer:observerPub,Claim:client.Claim,Status:client.Status},nil
}
