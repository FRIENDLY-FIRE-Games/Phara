package auth

// TEST ONLY: actual owner credentials and migrated PostgreSQL transaction. No
// route, migration registration, actual consent, member grant, signed permit,
// provider or WAN claim. The only preparation is a disposable test fixture.
import (
	"bytes"
	"context"
	"crypto/ed25519"
 "crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
 "net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/platform"
	"phara/internal/voicepermitreview"
)

const voiceOwnerFixtureDSN = "postgres://phara_voice_owner_fixture:synthetic-fixture-only@127.0.0.1:5432/phara_voice_owner_fixture?sslmode=disable"

func voiceOwnerFixtureLoopbackOnly(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "linux" { t.Fatal("requires isolated Linux fixture") }
	links,e:=os.ReadDir("/sys/class/net")
	if e!=nil || len(links)!=1 || links[0].Name()!="lo" { t.Fatal("fixture namespace is not loopback-only") }
	v4,e:=os.ReadFile("/proc/net/route")
	if e!=nil { t.Fatal("IPv4 route receipt unavailable") }
	for _,line:=range strings.Split(strings.TrimSpace(string(v4)),"\n")[1:] { if strings.TrimSpace(line)!="" { t.Fatal("unexpected IPv4 route") } }
	v6,e:=os.ReadFile("/proc/net/ipv6_route")
	if e!=nil { t.Fatal("IPv6 route receipt unavailable") }
	for _,line:=range strings.Split(string(v6),"\n") { f:=strings.Fields(line); if len(f)==0 {continue}; if len(f)!=10 || f[9]!="lo" || f[0]==strings.Repeat("0",32)&&f[1]=="00"&&f[8]!="00200200"&&f[8]!="00200201" { t.Fatal("unexpected usable IPv6 route") } }
}

func TestVoiceCanaryOwnerReviewPostgres(t *testing.T) {
	if os.Getenv("PHARA_VOICE_OWNER_LOCAL_FIXTURE")!="1" { t.Skip("requires explicit disposable local owner fixture") }
	if os.Getenv("PHARA_TEST_VOICE_OWNER_URL")!=voiceOwnerFixtureDSN { t.Fatal("not exact review-only fixture URL") }
	voiceOwnerFixtureLoopbackOnly(t)
	cfg,e:=pgxpool.ParseConfig(voiceOwnerFixtureDSN)
	if e!=nil || cfg.ConnConfig.Host!="127.0.0.1" || cfg.ConnConfig.Port!=5432 || cfg.ConnConfig.Database!="phara_voice_owner_fixture" || cfg.ConnConfig.User!="phara_voice_owner_fixture" || len(cfg.ConnConfig.Fallbacks)!=0 { t.Fatal("unexpected fixture connection configuration") }
	ctx,cancel:=context.WithTimeout(t.Context(),75*time.Second); defer cancel()
	db,e:=pgxpool.NewWithConfig(ctx,cfg); if e!=nil { t.Fatal("fixture connection unavailable") }; defer db.Close()
	var ready bool
	e=db.QueryRow(ctx,`SELECT current_database()='phara_voice_owner_fixture' AND current_user='phara_voice_owner_fixture' AND inet_server_addr()='127.0.0.1'::inet AND inet_client_addr()='127.0.0.1'::inet AND (SELECT max(version)=68 FROM phara_schema_migrations) AND NOT EXISTS(SELECT 1 FROM phara_accounts) AND NOT EXISTS(SELECT 1 FROM phara_platform_config WHERE capture_enabled) AND to_regclass('phara_draft_voice_canary_owner_actions') IS NULL`).Scan(&ready)
	if e!=nil || !ready { t.Fatal("requires fresh exact migrated disposable owner DB",e) }
	schema,e:=os.ReadFile("../../docs/draft-voice-canary-owner-actions.sql"); if e!=nil {t.Fatal(e)}
	if _,e=db.Exec(ctx,string(schema));e!=nil{t.Fatal("draft DDL",e)}
	var clock atomic.Int64
	clock.Store(time.Unix(time.Now().Unix()/30*30+5,0).UTC().UnixNano())
	now:=func() time.Time{return time.Unix(0,clock.Load()).UTC()}
	advance:=func(d time.Duration){clock.Store(now().Add(d).UnixNano())}
	const origin="http://127.0.0.1:18080"
	s,e:=New(db,origin,base64.StdEncoding.EncodeToString(make([]byte,32)));if e!=nil{t.Fatal(e)};s.now=now
	mux:=http.NewServeMux();s.Register(mux)
	for _,route:=range []string{"/api/auth/admin/voice-canary/prepare","/api/auth/admin/voice-canary/apply","/api/auth/admin/voice-canary/claim","/internal/platform/voice-canary/claim"}{
		if _,pattern:=mux.Handler(httptest.NewRequest("POST",route,nil));pattern!="" {t.Fatal("unexpected normal voice owner route")}
	}
	const password="synthetic voice owner fixture long password!"
	const email="voice-owner-fixture@example.test"
	hash,e:=newPassword(password);if e!=nil{t.Fatal(e)};defer clear(hash)
	secret:=bytes.Repeat([]byte{79},20);defer clear(secret)
	sealed:=s.secrets.Seal(nil,nil,secret,[]byte(email));defer clear(sealed)
	var owner,memberA,memberB int64
	if e=db.QueryRow(ctx,`INSERT INTO phara_accounts(email,activated_at,totp_secret,password_hash,is_first_admin,last_totp_step) VALUES($1,$2,$3,$4,true,-1) RETURNING id`,email,now(),sealed,hash).Scan(&owner);e!=nil{t.Fatal(e)}
	for _,item:=range []struct{email string;id *int64}{{"voice-member-a@example.test",&memberA},{"voice-member-b@example.test",&memberB}}{
		if e=db.QueryRow(ctx,`INSERT INTO phara_accounts(email,activated_at,totp_secret) VALUES($1,$2,'') RETURNING id`,item.email,now()).Scan(item.id);e!=nil{t.Fatal(e)}
	}
	call:=func(path string,body any,totpCookie string,want int)*httptest.ResponseRecorder{
		t.Helper();raw,_:=json.Marshal(body);r:=httptest.NewRequest("POST",path,bytes.NewReader(raw));r.Header.Set("Origin",origin);r.Header.Set("Content-Type","application/json")
		if totpCookie!=""{r.AddCookie(&http.Cookie{Name:"phara_totp",Value:totpCookie})};w:=httptest.NewRecorder();mux.ServeHTTP(w,r)
		if w.Code!=want || w.Header().Get("Cache-Control")!="no-store"{t.Fatalf("normal auth %s status=%d want=%d",path,w.Code,want)};return w
	}
	cookie:=func(w *httptest.ResponseRecorder,name string)string{t.Helper();for _,c:=range w.Result().Cookies(){if c.Name==name && c.Value!=""{return c.Value}};t.Fatal("actual auth cookie missing");return ""}
	login:=func()string{challenge:=cookie(call("/api/auth/login",map[string]string{"email":email,"password":password},"",200),"phara_totp");return cookie(call("/api/auth/totp",map[string]string{"code":totpCode(secret,now().Unix()/30)},challenge,200),"phara_session")}
	a:=login();advance(30*time.Second);b:=login()
	var sessionsBefore int
	if e=db.QueryRow(ctx,`SELECT count(*) FROM phara_web_sessions WHERE account_id=$1`,owner).Scan(&sessionsBefore);e!=nil||sessionsBefore!=2{t.Fatal("expected actual two MFA sessions",e)}
	var scope string;if e=db.QueryRow(ctx,`SELECT server_scope::text FROM phara_platform_config WHERE singleton`).Scan(&scope);e!=nil{t.Fatal(e)}
	channel:="22222222-2222-4222-8222-222222222222"
	prepare:=func(session string)string{
		t.Helper();handle,digest:=newToken()
		e:=pgx.BeginFunc(ctx,db,func(tx pgx.Tx)error{
			identity,e:=s.lockFreshOwnerIdentity(ctx,tx,owner,hashToken(session),false);if e!=nil{return e};auth:=identity.authority
			intent:=voiceCanaryOwnerIntent{Scope:scope,Channel:channel,Accounts:[2]int64{memberA,memberB},ManifestSHA256:strings.Repeat("a",64),MembershipSHA256:strings.Repeat("b",64),MaintenanceSHA256:strings.Repeat("c",64),StartUnix:now().Add(5*time.Minute).Unix(),EndUnix:now().Add(30*time.Minute).Unix()}
			intentDigest,ok:=voiceCanaryOwnerDigest(intent);if !ok{return errors.New("synthetic intent invalid")}
			_,e=tx.Exec(ctx,`INSERT INTO phara_draft_voice_canary_owner_actions(permit_id,challenge_hash,server_scope,actor_id,session_hash,session_epoch,authority_revision,purpose,intent_hash,channel_id,account_a,account_b,manifest_sha256,membership_sha256,maintenance_sha256,start_unix,end_unix,issued_at,expires_at,state) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,'prepared')`,platform.RandomID(),digest,scope,owner,auth.sessionDigest[:],auth.epoch,auth.revision,voiceCanaryOwnerPurpose,intentDigest[:],channel,memberA,memberB,intent.ManifestSHA256,intent.MembershipSHA256,intent.MaintenanceSHA256,intent.StartUnix,intent.EndUnix,now(),now().Add(freshOwnerActionTTL));return e
		});if e!=nil{t.Fatal("synthetic prepared row",e)};return handle
	}
	exec:=func(q string,args ...any){t.Helper();if _,e:=db.Exec(ctx,q,args...);e!=nil{t.Fatal("fixture mutation",e)}}
	state:=func(handle string)string{t.Helper();var x string;if e:=db.QueryRow(ctx,`SELECT state FROM phara_draft_voice_canary_owner_actions WHERE challenge_hash=$1`,hashToken(handle)).Scan(&x);e!=nil{t.Fatal(e)};return x}
	retire:=func(handle string){exec(`UPDATE phara_draft_voice_canary_owner_actions SET state='revoked' WHERE challenge_hash=$1`,hashToken(handle))}
	step:=func()int64{t.Helper();var x int64;if e:=db.QueryRow(ctx,`SELECT last_totp_step FROM phara_accounts WHERE id=$1`,owner).Scan(&x);e!=nil{t.Fatal(e)};return x}
	audit:=func()int{t.Helper();var x int;if e:=db.QueryRow(ctx,`SELECT count(*) FROM phara_audit_events WHERE action='messenger.voice-canary-approve' AND outcome='success'`).Scan(&x);e!=nil{t.Fatal(e)};return x}
	apply:=func(session,handle,pw,otp string)(freshOwnerResult,error){return s.approveVoiceCanaryReview(ctx,owner,hashToken(session),handle,pw,otp)}
	want:=func(session,handle,pw,otp string,result freshOwnerResult,expectedErr error){t.Helper();got,e:=apply(session,handle,pw,otp);if got!=result || !errors.Is(e,expectedErr){t.Fatalf("approval result=%d expected=%d error type=%T",got,result,e)}}
	pending:=prepare(a);before:=step();oldCode:=totpCode(secret,now().Unix()/30)
	want(b,pending,password,oldCode,freshOwnerObsolete,nil)
	want(a,pending,password,oldCode,freshOwnerDenied,nil) // real login TOTP already consumed
	if state(pending)!="prepared" || step()!=before || audit()!=0{t.Fatal("login MFA/replay authorized voice action")}
	advance(30*time.Second);code:=totpCode(secret,now().Unix()/30)
	want(a,pending,"wrong password",code,freshOwnerDenied,nil)
	if state(pending)!="prepared" || step()!=before || audit()!=0{t.Fatal("wrong password authorized action")}
	for _,tc:=range []struct{name,change,restore string;changed,original any}{
		{"scope",`UPDATE phara_draft_voice_canary_owner_actions SET server_scope=$2 WHERE challenge_hash=$1`,`UPDATE phara_draft_voice_canary_owner_actions SET server_scope=$2 WHERE challenge_hash=$1`,"44444444-4444-4444-8444-444444444444",scope},
		{"channel",`UPDATE phara_draft_voice_canary_owner_actions SET channel_id=$2 WHERE challenge_hash=$1`,`UPDATE phara_draft_voice_canary_owner_actions SET channel_id=$2 WHERE challenge_hash=$1`,scope,channel},
		{"member",`UPDATE phara_draft_voice_canary_owner_actions SET account_b=$2 WHERE challenge_hash=$1`,`UPDATE phara_draft_voice_canary_owner_actions SET account_b=$2 WHERE challenge_hash=$1`,memberB+1,memberB},
		{"manifest",`UPDATE phara_draft_voice_canary_owner_actions SET manifest_sha256=$2 WHERE challenge_hash=$1`,`UPDATE phara_draft_voice_canary_owner_actions SET manifest_sha256=$2 WHERE challenge_hash=$1`,strings.Repeat("d",64),strings.Repeat("a",64)},
		{"membership",`UPDATE phara_draft_voice_canary_owner_actions SET membership_sha256=$2 WHERE challenge_hash=$1`,`UPDATE phara_draft_voice_canary_owner_actions SET membership_sha256=$2 WHERE challenge_hash=$1`,strings.Repeat("e",64),strings.Repeat("b",64)},
		{"maintenance",`UPDATE phara_draft_voice_canary_owner_actions SET maintenance_sha256=$2 WHERE challenge_hash=$1`,`UPDATE phara_draft_voice_canary_owner_actions SET maintenance_sha256=$2 WHERE challenge_hash=$1`,strings.Repeat("f",64),strings.Repeat("c",64)},
	}{t.Run(tc.name,func(t *testing.T){exec(tc.change,hashToken(pending),tc.changed);want(a,pending,password,code,freshOwnerObsolete,nil);if step()!=before || state(pending)!="prepared" || audit()!=0{t.Fatal("mutated digest authorized")};exec(tc.restore,hashToken(pending),tc.original)})}
	advance(121*time.Second);want(a,pending,password,totpCode(secret,now().Unix()/30),freshOwnerObsolete,nil);retire(pending)
	pending=prepare(a);exec(`UPDATE phara_web_sessions SET expires_at=expires_at+interval '1 minute' WHERE token_hash=$1`,hashToken(a));want(a,pending,password,totpCode(secret,now().Unix()/30),freshOwnerObsolete,nil);retire(pending)
	pending=prepare(a);exec(`UPDATE phara_accounts SET is_first_admin=false WHERE id=$1`,owner);want(a,pending,password,totpCode(secret,now().Unix()/30),freshOwnerObsolete,errFreshOwnerAdmin);exec(`UPDATE phara_accounts SET is_first_admin=true WHERE id=$1`,owner);want(a,pending,password,totpCode(secret,now().Unix()/30),freshOwnerObsolete,nil);retire(pending)
	if step()!=before||audit()!=0{t.Fatal("expired or ABA action consumed proof")}
	pending=prepare(a);code=totpCode(secret,now().Unix()/30)
	for _,failure:=range []struct{create,drop string}{
		{`CREATE FUNCTION phara_draft_voice_fail_mutation() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.state='approved' THEN RAISE EXCEPTION 'synthetic mutation failure'; END IF; RETURN NEW; END $$; CREATE TRIGGER phara_draft_voice_fail_mutation BEFORE UPDATE ON phara_draft_voice_canary_owner_actions FOR EACH ROW EXECUTE FUNCTION phara_draft_voice_fail_mutation()`,`DROP TRIGGER phara_draft_voice_fail_mutation ON phara_draft_voice_canary_owner_actions; DROP FUNCTION phara_draft_voice_fail_mutation()`},
		{`CREATE FUNCTION phara_draft_voice_fail_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.action='messenger.voice-canary-approve' AND NEW.outcome='success' THEN RAISE EXCEPTION 'synthetic audit failure'; END IF; RETURN NEW; END $$; CREATE TRIGGER phara_draft_voice_fail_audit BEFORE INSERT ON phara_audit_events FOR EACH ROW EXECUTE FUNCTION phara_draft_voice_fail_audit()`,`DROP TRIGGER phara_draft_voice_fail_audit ON phara_audit_events; DROP FUNCTION phara_draft_voice_fail_audit()`},
	}{exec(failure.create);if got,e:=apply(a,pending,password,code);got!=freshOwnerObsolete||e==nil{t.Fatal("synthetic failure did not roll back")};if state(pending)!="prepared"||step()!=before||audit()!=0{t.Fatal("failure leaked proof/action/audit")};exec(failure.drop)}
	start:=make(chan struct{});results:=make(chan freshOwnerResult,2);failures:=make(chan error,2)
	for range 2{go func(){<-start;result,e:=apply(a,pending,password,code);results<-result;failures<-e}()};close(start)
	r1,r2:=<-results,<-results;e1,e2:=<-failures,<-failures
	if e1!=nil||e2!=nil||!(r1==freshOwnerCommitted&&r2==freshOwnerObsolete||r2==freshOwnerCommitted&&r1==freshOwnerObsolete){t.Fatalf("one approval CAS not proven: %d %d error types %T %T",r1,r2,e1,e2)}
	if state(pending)!="approved"||step()!=now().Unix()/30||audit()!=1{t.Fatal("exact approval/OTP/audit mismatch")}
	want(a,pending,password,code,freshOwnerObsolete,nil)
	// Same consumed OTP is rejected by the ordinary login path too.
	challenge:=cookie(call("/api/auth/login",map[string]string{"email":email,"password":password},"",200),"phara_totp");call("/api/auth/totp",map[string]string{"code":code},challenge,401)
	var finalOK bool
	e=db.QueryRow(ctx,`SELECT (SELECT max(version)=68 FROM phara_schema_migrations) AND (SELECT count(*)=$1 FROM phara_web_sessions WHERE account_id=$2) AND (SELECT count(*)=1 FROM phara_draft_voice_canary_owner_actions WHERE state='approved') AND (SELECT count(*)=1 FROM phara_audit_events WHERE action='messenger.voice-canary-approve' AND outcome='success' AND actor_id=$2 AND origin='web' AND space_id IS NULL AND object_kind IS NULL AND object_id IS NULL AND related_id IS NULL AND role IS NULL AND window_start IS NULL) AND NOT EXISTS(SELECT 1 FROM phara_platform_config WHERE capture_enabled)`,sessionsBefore,owner).Scan(&finalOK)
	if e!=nil||!finalOK{t.Fatal("unexpected session, schema, audit, action or outbox result",e)}
	t.Log("actual fresh voice owner review: normal password/TOTP login, exact prepared DB digest and session/M065 ABA, expiry/replay denied, mutation and audit rollback preserve OTP, concurrent approval CAS exactly one, metadata-only audit, login OTP replay denied, schema68 and sessions unchanged; no route, provider or live permit")
	// Separate review-only claim slice on the exact approved action above.
	// Both signer identities are purely synthetic. No external observation,
	// private issuer registration, real provider or runtime SFU is called.
	observer,authority:=voiceClaimTestKeys();pub:=observer.Public().(ed25519.PublicKey);authPub:=authority.Public().(ed25519.PublicKey)
	permitID:=func(handle string)string{t.Helper();var id string;if e:=db.QueryRow(ctx,`SELECT permit_id::text FROM phara_draft_voice_canary_owner_actions WHERE challenge_hash=$1`,hashToken(handle)).Scan(&id);e!=nil{t.Fatal(e)};return id}
	id:=permitID(pending);nonce:=strings.Repeat("d",64)
	makeReceipt:=func(id,nonce string)voiceSignedReview{return voiceClaimTestSigned(t,voiceObserverReviewDomain,observer,voiceClaimTestObservation(id,scope,strings.Repeat("a",64),nonce,now()))}
	if receipt,e:=s.claimVoiceCanaryReview(ctx,id,nonce,makeReceipt(id,nonce),pub,authority);e==nil||len(receipt.Payload)!=0||state(pending)!="approved"{t.Fatal("premature claim was not inert")}
	advance(5*time.Minute)
	receipt:=makeReceipt(id,nonce)
	if out,e:=s.claimVoiceCanaryReview(ctx,id,nonce,receipt,pub,observer);e==nil||len(out.Payload)!=0||state(pending)!="approved"{t.Fatal("same observer/authority key accepted")}
	forged:=voiceClaimTestSigned(t,voiceObserverReviewDomain,authority,voiceClaimTestObservation(id,scope,strings.Repeat("a",64),nonce,now()))
	if out,e:=s.claimVoiceCanaryReview(ctx,id,nonce,forged,pub,authority);e==nil||len(out.Payload)!=0||state(pending)!="approved"{t.Fatal("forged observation burned approved permit or claimed")}
	claimGate:=make(chan struct{});type claimResult struct{signed voiceSignedReview;e error};claims:=make(chan claimResult,2)
	for range 2{go func(){<-claimGate;out,e:=s.claimVoiceCanaryReview(ctx,id,nonce,receipt,pub,authority);claims<-claimResult{out,e}}()};close(claimGate)
	c1,c2:=<-claims,<-claims;var winner voiceSignedReview
	if c1.e==nil&&c2.e!=nil&&len(c2.signed.Payload)==0{winner=c1.signed}else if c2.e==nil&&c1.e!=nil&&len(c1.signed.Payload)==0{winner=c2.signed}else{t.Fatal("one-use durable claim CAS failed")}
	payload,ok:=verifyVoiceAuthorityReview(authPub,winner,id,nonce,now());if !ok||payload.Intent.Accounts!=([2]int64{memberA,memberB})||payload.Intent.Channel!=channel||payload.Owner!=owner||state(pending)!="claimed"{t.Fatal("signed authority did not bind exact committed claim")}
	if out,e:=s.claimVoiceCanaryReview(ctx,id,nonce,receipt,pub,authority);e==nil||len(out.Payload)!=0{t.Fatal("claimed permit replay signed again")}
	if valid,e:=s.currentVoiceCanaryClaimReview(ctx,id,nonce,winner,receipt,authPub,pub);e!=nil||!valid{t.Fatal("current committed claim not authorized")}
	if changed,e:=s.terminateVoiceCanaryReview(ctx,id,strings.Repeat("e",64),false);e!=nil||changed||state(pending)!="claimed"{t.Fatal("wrong instance revoked active claim")}
	if changed,e:=s.terminateVoiceCanaryReview(ctx,id,nonce,true);e!=nil||changed||state(pending)!="claimed"{t.Fatal("early expiry changed active claim")}
	advance(time.Minute)
	if _,ok:=verifyVoiceAuthorityReview(authPub,winner,id,nonce,now());ok{t.Fatal("expired signed lease accepted")}
	if changed,e:=s.terminateVoiceCanaryReview(ctx,id,nonce,true);e!=nil||!changed||state(pending)!="expired"{t.Fatal("durable expiry CAS failed")}
	if out,e:=s.claimVoiceCanaryReview(ctx,id,nonce,makeReceipt(id,nonce),pub,authority);e==nil||len(out.Payload)!=0{t.Fatal("expired permit reopened")}
		pending=prepare(a);want(a,pending,password,totpCode(secret,now().Unix()/30),freshOwnerCommitted,nil);id=permitID(pending);nonce=strings.Repeat("1",64);advance(5*time.Minute)
	receipt=makeReceipt(id,nonce);winner,e=s.claimVoiceCanaryReview(ctx,id,nonce,receipt,pub,authority);if e!=nil{t.Fatal("new exact synthetic claim failed",e)}
	if changed,e:=s.terminateVoiceCanaryReview(ctx,id,nonce,false);e!=nil||!changed||state(pending)!="revoked"{t.Fatal("explicit terminal revoke CAS failed")}
	if _,ok:=verifyVoiceAuthorityReview(authPub,winner,id,nonce,now());!ok{t.Fatal("expected still-valid signature during revoked lease")}
	if valid,_:=s.currentVoiceCanaryClaimReview(ctx,id,nonce,winner,receipt,authPub,pub);valid{t.Fatal("signature bypassed durable revocation")}
	if changed,e:=s.terminateVoiceCanaryReview(ctx,id,nonce,false);e!=nil||changed{t.Fatal("terminal revoke was not one-use")}
	advance(30*time.Second)
	pending=prepare(a);want(a,pending,password,totpCode(secret,now().Unix()/30),freshOwnerCommitted,nil);id=permitID(pending);nonce=strings.Repeat("e",64);advance(5*time.Minute)
	stale:=voiceClaimTestSigned(t,voiceObserverReviewDomain,observer,voiceClaimTestObservation(id,scope,strings.Repeat("a",64),nonce,now().Add(-time.Minute)))
	if out,e:=s.claimVoiceCanaryReview(ctx,id,nonce,stale,pub,authority);e==nil||len(out.Payload)!=0||state(pending)!="revoked"{t.Fatal("exact stale authenticated observation did not terminally close")}
	if out,e:=s.claimVoiceCanaryReview(ctx,id,nonce,makeReceipt(id,nonce),pub,authority);e==nil||len(out.Payload)!=0{t.Fatal("fresh receipt reopened terminal stale claim")}
	advance(30*time.Second);pending=prepare(a);want(a,pending,password,totpCode(secret,now().Unix()/30),freshOwnerCommitted,nil);id=permitID(pending);nonce=strings.Repeat("f",64);advance(5*time.Minute)
	exec(`UPDATE phara_accounts SET is_first_admin=false WHERE id=$1`,owner);exec(`UPDATE phara_accounts SET is_first_admin=true WHERE id=$1`,owner)
	if out,e:=s.claimVoiceCanaryReview(ctx,id,nonce,makeReceipt(id,nonce),pub,authority);e==nil||len(out.Payload)!=0||state(pending)!="revoked"{t.Fatal("approved authority ABA not terminally denied")}
	t.Log("synthetic independent signed observation and authority: premature/forged denied, concurrent one durable claim, exact replay/instance expiry CAS, stale signed observation and owner ABA terminal, no reopen; no real WAN/provider/route/keys")
	// Actual auth-owned durable transaction and current status over strictly
	// pinned synthetic HTTPS loopback transport; no service route registered.
	runtimeKey:=ed25519.NewKeyFromSeed(bytes.Repeat([]byte{43},ed25519.SeedSize));runtimePub:=runtimeKey.Public().(ed25519.PublicKey)
	handler:=voicepermitreview.LoopbackHandler(func(ctx context.Context,signed voicepermitreview.Signed)(voicepermitreview.Signed,error){return s.voiceCanaryClaimTransportReview(ctx,signed,runtimePub,pub,authority)},func(ctx context.Context,signed voicepermitreview.Signed)(voicepermitreview.Signed,error){return s.voiceCanaryStatusTransportReview(ctx,signed,runtimePub,pub,authority)})
	server:=httptest.NewUnstartedServer(handler);server.TLS=&tls.Config{MinVersion:tls.VersionTLS13};server.StartTLS();defer server.Close()
	roots:=x509.NewCertPool();roots.AddCert(server.Certificate());client,e:=voicepermitreview.NewLoopbackClient(server.URL,roots);if e!=nil{t.Fatal(e)}
	advance(30*time.Second);pending=prepare(a);want(a,pending,password,totpCode(secret,now().Unix()/30),freshOwnerCommitted,nil);id=permitID(pending);nonce=strings.Repeat("2",64);advance(5*time.Minute)
	receipt=makeReceipt(id,nonce);poll,e:=voicepermitreview.NewPollNonce();if e!=nil{t.Fatal(e)}
	cr:=voicepermitreview.ClaimRequest{Permit:id,InstanceNonceSHA256:nonce,PollNonce:poll,IssuedUnix:now().Unix(),Observation:receipt};request,ok:=voicepermitreview.Sign(voicepermitreview.ClaimRequestDomain,runtimeKey,cr);if !ok{t.Fatal("claim request sign")}
	out,e:=client.Claim(ctx,request);if e!=nil{t.Fatal("actual signed loopback claim",e)}
	claim,claimed,ok:=voicepermitreview.VerifyClaimResponse(out,request,cr,authPub,now());if !ok||state(pending)!="claimed"{t.Fatal("durable TLS claim receipt invalid")}
	if _,e=client.Claim(ctx,request);e==nil{t.Fatal("replayed private claim transport accepted")}
	status:=func() (voicepermitreview.Signed,voicepermitreview.StatusRequest,voicepermitreview.Signed,time.Time){t.Helper();poll,e:=voicepermitreview.NewPollNonce();if e!=nil{t.Fatal(e)};r:=voicepermitreview.StatusRequest{Permit:id,InstanceNonceSHA256:nonce,PollNonce:poll,IssuedUnix:now().Unix(),Claim:claim,Observation:receipt};signed,ok:=voicepermitreview.Sign(voicepermitreview.StatusRequestDomain,runtimeKey,r);if !ok{t.Fatal("status sign")};_,_,_,until,ok:=voicepermitreview.VerifyStatusRequest(signed,runtimePub,authPub,pub,now());if !ok{t.Fatal("status request invalid")};out,e:=client.Status(ctx,signed);if e!=nil{t.Fatal("signed status transport",e)};return signed,r,out,until}
	signed,r,response,until:=status();if _,ok:=voicepermitreview.VerifyStatusResponse(response,signed,r,claimed,authPub,now(),until);!ok{t.Fatal("current durable TLS status denied")}
	if changed,e:=s.terminateVoiceCanaryReview(ctx,id,nonce,false);e!=nil||!changed{t.Fatal("transport claim terminal revoke")}
	signed2,request2,response2,until2:=status();if _,ok:=voicepermitreview.VerifyStatusResponse(response2,signed2,request2,claimed,authPub,now(),until2);ok{t.Fatal("revoked durable status authorized")};if _,ok:=voicepermitreview.VerifyStatusResponse(response,signed2,request2,claimed,authPub,now(),until2);ok{t.Fatal("old positive status replay accepted")}
	t.Log("actual auth-owned signed claim/status over pinned synthetic TLS loopback, one-use claim, current status, durable revoke and old poll replay denied; no ordinary registration, actual WAN or real provider")
	// Separate one-use device diagnostic seam. This row can never authorize
	// voice, and a synthetic receipt is not a trusted WAN observer.
	diagnosticDDL,e:=os.ReadFile("../../docs/draft-voice-supervised-device-diagnostic.sql");if e!=nil{t.Fatal(e)};exec(string(diagnosticDDL))
	advance(30*time.Second);pending=prepare(a);want(a,pending,password,totpCode(secret,now().Unix()/30),freshOwnerCommitted,nil);id=permitID(pending);nonce=strings.Repeat("3",64)
	device:=ed25519.NewKeyFromSeed(bytes.Repeat([]byte{44},ed25519.SeedSize));devicePub:=device.Public().(ed25519.PublicKey)
	target:=voiceSupervisedExpectedTarget{IPv4:"8.8.8.8",SiteCertSHA256:strings.Repeat("7",64),TURNCertSHA256:strings.Repeat("8",64),ListenerManifestSHA256:strings.Repeat("9",64)}
	deviceChallenge,e:=s.prepareSupervisedDeviceReview(ctx,id,nonce,target,devicePub,authority);if e!=nil{t.Fatal("auth-owned diagnostic challenge",e)}
	if duplicate,e:=s.prepareSupervisedDeviceReview(ctx,id,nonce,target,devicePub,authority);e==nil||len(duplicate.Payload)!=0{t.Fatal("duplicate diagnostic challenge issued")}
	chosen,ok:=voicepermitreview.VerifySupervisedChallenge(authPub,devicePub,deviceChallenge,now());if !ok{t.Fatal("challenge signature/binding")}
	dns:=func(name string)voicepermitreview.DeviceDNSDiagnostic{return voicepermitreview.DeviceDNSDiagnostic{Name:name,CanonicalName:chosen.SiteName,Addresses:[]string{chosen.ExpectedIPv4},SampleUnix:now().Unix()}}
	tlsEvidence:=func(name,cert string,ready bool)voicepermitreview.DeviceTLSDiagnostic{return voicepermitreview.DeviceTLSDiagnostic{Name:name,RemoteIPv4:chosen.ExpectedIPv4,Port:443,LeafSHA256:cert,ChainVerified:true,Ready:ready,SampleUnix:now().Unix()}}
	diagnostic:=voicepermitreview.SupervisedDeviceEvidence{ChallengeSHA256:voicepermitreview.Digest(deviceChallenge.Payload),Permit:id,Scope:scope,InstanceNonceSHA256:nonce,ChallengeNonce:chosen.ChallengeNonce,DeviceKeySHA256:chosen.DeviceKeySHA256,DNSKind:"device-system-resolver",SiteDNS:dns(chosen.SiteName),TURNDNS:dns(chosen.TURNName),SiteTLS:tlsEvidence(chosen.SiteName,chosen.SiteCertSHA256,true),TURNTLS:tlsEvidence(chosen.TURNName,chosen.TURNCertSHA256,false),FinishedUnix:now().Unix()}
	deviceEvidence,ok:=voicepermitreview.Sign(voicepermitreview.SupervisedDeviceDomain,device,diagnostic);if !ok{t.Fatal("synthetic diagnostic sign")}
	if valid,e:=s.completeSupervisedDeviceReview(ctx,deviceChallenge,deviceEvidence,authPub,pub);e==nil||valid{t.Fatal("wrong diagnostic device accepted")}
	if valid,e:=s.completeSupervisedDeviceReview(ctx,deviceChallenge,deviceEvidence,authPub,devicePub);e!=nil||!valid{t.Fatal("exact one-use diagnostic receipt denied",e)}
	if valid,e:=s.completeSupervisedDeviceReview(ctx,deviceChallenge,deviceEvidence,authPub,devicePub);e!=nil||valid{t.Fatal("diagnostic replay consumed")}
	if state(pending)!="approved"{t.Fatal("diagnostic changed voice authority state")}
	if out,e:=s.claimVoiceCanaryReview(ctx,id,nonce,deviceEvidence,devicePub,authority);e==nil||len(out.Payload)!=0{t.Fatal("device diagnostic promoted to WAN observation")}
	if state(pending)!="approved"{t.Fatal("invalid diagnostic burned voice authority")}
	var diagnosticRows int;if e=db.QueryRow(ctx,`SELECT count(*) FROM phara_draft_voice_supervised_device_diagnostics WHERE permit_id=$1::uuid AND consumed_unix IS NOT NULL AND evidence_sha256=$2`,id,voicepermitreview.Digest(deviceEvidence.Payload)).Scan(&diagnosticRows);e!=nil||diagnosticRows!=1{t.Fatal("diagnostic one-use persisted receipt mismatch",e)}
	t.Log("actual auth-owned diagnostic challenge, absent wrong device, one-use measured receipt CAS and replay denial; device evidence cannot authorize live voice or replace WAN observer")

	// Private runtime binding is a distinct durable process/identity fence.
	// All IPs/cert hashes and keys below are synthetic. No private listener,
	// actual certificate provisioning or network registration occurs here.
	bindingDDL,e:=os.ReadFile("../../docs/draft-voice-runtime-bindings.sql");if e!=nil{t.Fatal(e)};exec(string(bindingDDL))
	retire(pending);advance(30*time.Second);bindingStart:=now();pending=prepare(a);want(a,pending,password,totpCode(secret,now().Unix()/30),freshOwnerCommitted,nil);id=permitID(pending);nonce=strings.Repeat("4",64)
	bindingIntent:=voicepermitreview.Intent{Scope:scope,Channel:channel,Accounts:[2]int64{memberA,memberB},ManifestSHA256:strings.Repeat("a",64),MembershipSHA256:strings.Repeat("b",64),MaintenanceSHA256:strings.Repeat("c",64),StartUnix:bindingStart.Add(5*time.Minute).Unix(),EndUnix:bindingStart.Add(30*time.Minute).Unix()}
	spec:=voicepermitreview.PrivateAuthoritySpec{Scope:scope,ManifestSHA256:bindingIntent.ManifestSHA256,AuthorityIPv4:"192.168.244.2",RuntimeIPv4:"192.168.244.3",AuthorityCertSHA256:strings.Repeat("5",64),RuntimeCertSHA256:strings.Repeat("6",64)}
	foreignKey:=ed25519.NewKeyFromSeed(bytes.Repeat([]byte{77},32));foreignPub:=foreignKey.Public().(ed25519.PublicKey)
	badSpec:=spec;badSpec.ManifestSHA256=strings.Repeat("7",64)
	if out,e:=s.bindVoicePrivateRuntimeReview(ctx,badSpec,id,nonce,runtimePub,pub,authority);e==nil||len(out.Payload)!=0{t.Fatal("wrong manifest runtime bound")}
	if out,e:=s.bindVoicePrivateRuntimeReview(ctx,spec,id,nonce,pub,pub,authority);e==nil||len(out.Payload)!=0{t.Fatal("reused observer key bound")}
	// Deliberate synthetic DB failure: receipt must not escape uncommitted row.
	exec("CREATE FUNCTION phara_draft_voice_fail_binding() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic binding failure'; END $$; CREATE TRIGGER phara_draft_voice_fail_binding BEFORE INSERT ON phara_draft_voice_runtime_bindings FOR EACH ROW EXECUTE FUNCTION phara_draft_voice_fail_binding()")
	if out,e:=s.bindVoicePrivateRuntimeReview(ctx,spec,id,nonce,runtimePub,pub,authority);e==nil||len(out.Payload)!=0{t.Fatal("failed runtime binding leaked signed receipt")}
	exec("DROP TRIGGER phara_draft_voice_fail_binding ON phara_draft_voice_runtime_bindings; DROP FUNCTION phara_draft_voice_fail_binding()")
	bindStart:=make(chan struct{});boundResults:=make(chan claimResult,2)
	for range 2{go func(){<-bindStart;out,e:=s.bindVoicePrivateRuntimeReview(ctx,spec,id,nonce,runtimePub,pub,authority);boundResults<-claimResult{out,e}}()};close(bindStart)
	b1,b2:=<-boundResults,<-boundResults;var bound voicepermitreview.Signed
	if b1.e==nil&&b2.e!=nil&&len(b2.signed.Payload)==0{bound=b1.signed}else if b2.e==nil&&b1.e!=nil&&len(b1.signed.Payload)==0{bound=b2.signed}else{t.Fatal("one-use runtime binding CAS failed")}
	if _,ok:=voicepermitreview.VerifyPrivateRuntimeBinding(authPub,runtimePub,bound,spec,bindingIntent,id,nonce,now());!ok{t.Fatal("committed exact binding receipt invalid")}
	if out,e:=s.bindVoicePrivateRuntimeReview(ctx,spec,id,strings.Repeat("8",64),foreignPub,pub,authority);e==nil||len(out.Payload)!=0{t.Fatal("second process rebound permit")}
	var rows int;if e=db.QueryRow(ctx,"SELECT count(*) FROM phara_draft_voice_runtime_bindings WHERE permit_id=$1::uuid",id).Scan(&rows);e!=nil||rows!=1{t.Fatal("expected one durable runtime binding",e)}
	advance(5*time.Minute);receipt=makeReceipt(id,nonce);poll,e=voicepermitreview.NewPollNonce();if e!=nil{t.Fatal(e)}
	cr=voicepermitreview.ClaimRequest{Permit:id,InstanceNonceSHA256:nonce,PollNonce:poll,IssuedUnix:now().Unix(),Observation:receipt};request,ok=voicepermitreview.Sign(voicepermitreview.ClaimRequestDomain,runtimeKey,cr);if !ok{t.Fatal("private claim sign")}
	forgedRequest,_:=voicepermitreview.Sign(voicepermitreview.ClaimRequestDomain,foreignKey,cr)
	selected,e:=s.privateVoiceRuntimeKeyReview(ctx,spec,forgedRequest,false);if e!=nil||!bytes.Equal(selected,runtimePub){t.Fatal("untrusted request replaced selected runtime key",e)}
	if out,e:=s.voiceCanaryClaimTransportReview(ctx,forgedRequest,selected,pub,authority);e==nil||len(out.Payload)!=0||state(pending)!="approved"{t.Fatal("forged selector authorized claim")}
	badSpec=spec;badSpec.RuntimeCertSHA256=strings.Repeat("9",64);if _,e=s.privateVoiceRuntimeKeyReview(ctx,badSpec,request,false);e==nil{t.Fatal("different private certificate selected binding")}
	selected,e=s.privateVoiceRuntimeKeyReview(ctx,spec,request,false);if e!=nil||!bytes.Equal(selected,runtimePub){t.Fatal("exact runtime binding selection",e)}
	out,e=s.voiceCanaryClaimTransportReview(ctx,request,selected,pub,authority);if e!=nil{t.Fatal("bound runtime claim",e)}
	claim,claimed,ok=voicepermitreview.VerifyClaimResponse(out,request,cr,authPub,now());if !ok||state(pending)!="claimed"{t.Fatal("bound runtime claim invalid")}
	poll,e=voicepermitreview.NewPollNonce();if e!=nil{t.Fatal(e)}
	r=voicepermitreview.StatusRequest{Permit:id,InstanceNonceSHA256:nonce,PollNonce:poll,IssuedUnix:now().Unix(),Claim:claim,Observation:receipt};signed,_=voicepermitreview.Sign(voicepermitreview.StatusRequestDomain,runtimeKey,r)
	selected,e=s.privateVoiceRuntimeKeyReview(ctx,spec,signed,true);if e!=nil||!bytes.Equal(selected,runtimePub){t.Fatal("exact bound status selection",e)}
	response,e=s.voiceCanaryStatusTransportReview(ctx,signed,selected,pub,authority);if e!=nil{t.Fatal("exact bound status",e)}
	_,_,_,until,ok=voicepermitreview.VerifyStatusRequest(signed,runtimePub,authPub,pub,now());if !ok{t.Fatal("bound status request validation")}
	if _,ok:=voicepermitreview.VerifyStatusResponse(response,signed,r,claimed,authPub,now(),until);!ok{t.Fatal("bound current status failed")}
	if changed,e:=s.terminateVoiceCanaryReview(ctx,id,nonce,false);e!=nil||!changed{t.Fatal("bound durable revoke")}
	if _,e=s.privateVoiceRuntimeKeyReview(ctx,spec,signed,true);e==nil{t.Fatal("terminal permit retained runtime access")}
	if out,e:=s.bindVoicePrivateRuntimeReview(ctx,spec,id,nonce,runtimePub,pub,authority);e==nil||len(out.Payload)!=0{t.Fatal("terminal permit rebound")}
	if e=db.QueryRow(ctx,"SELECT count(*) FROM phara_draft_voice_runtime_bindings WHERE permit_id=$1::uuid AND instance_nonce_sha256=$2",id,nonce).Scan(&rows);e!=nil||rows!=1{t.Fatal("terminal binding audit evidence lost",e)}
	advance(30*time.Second);pending=prepare(a);want(a,pending,password,totpCode(secret,now().Unix()/30),freshOwnerCommitted,nil);id=permitID(pending)
	if out,e:=s.bindVoicePrivateRuntimeReview(ctx,spec,id,nonce,runtimePub,pub,authority);e==nil||len(out.Payload)!=0{t.Fatal("historical runtime nonce reused on new permit")}
	exec("UPDATE phara_accounts SET is_first_admin=false WHERE id=$1",owner);exec("UPDATE phara_accounts SET is_first_admin=true WHERE id=$1",owner)
	if out,e:=s.bindVoicePrivateRuntimeReview(ctx,spec,id,strings.Repeat("8",64),runtimePub,pub,authority);e==nil||len(out.Payload)!=0{t.Fatal("owner ABA bound new runtime")}
	t.Log("actual owner PG immutable private runtime binding: wrong manifest/key and failed insert inert; one concurrent CAS, committed exact signed receipt; forged selector cannot choose key/claim, current signed status, terminal revoke denies and preserves historical nonce, cross-permit nonce replay and owner ABA denied; no actual private transport or WAN")

	// Actual private authority constructor/adapters on disposable PG. The
	// certificate handshake is real local TLS. Direct handler calls below
	// explicitly substitute synthetic socket metadata; no actual private
	// subnet/listener, real authority, WAN or production route is claimed.
	retire(pending);advance(30*time.Second);bindingStart=now();pending=prepare(a);want(a,pending,password,totpCode(secret,now().Unix()/30),freshOwnerCommitted,nil);id=permitID(pending);nonce=strings.Repeat("a",64);advance(5*time.Minute)
	bindingIntent.StartUnix=bindingStart.Add(5*time.Minute).Unix();bindingIntent.EndUnix=bindingStart.Add(30*time.Minute).Unix()
	privateRoots,privateServerCert,privateRuntimeCert:=voicePrivatePGTestCerts(t)
	spec.AuthorityCertSHA256=voicepermitreview.Digest(privateServerCert.Certificate[0]);spec.RuntimeCertSHA256=voicepermitreview.Digest(privateRuntimeCert.Certificate[0])
	plan:=voicepermitreview.PrivateInstalledPlan{Spec:spec,Permit:id,Intent:bindingIntent,AuthorityKeySHA256:voicepermitreview.Digest(authPub),ObserverKeySHA256:voicepermitreview.Digest(pub),ObserverExpectedSHA256:strings.Repeat("d",64),SchemaManifestSHA256:strings.Repeat("b",64),RecoverySHA256:strings.Repeat("c",64),IssuedUnix:now().Unix(),ExpiresUnix:now().Add(45*time.Second).Unix()}
	planInput:=PrivateVoicePlanReviewInputs{Spec:spec,Permit:id,Intent:bindingIntent,ExpectedSchemaSHA256:plan.SchemaManifestSHA256,RecoverySHA256:plan.RecoverySHA256,ExpectedObserverSHA256:plan.ObserverExpectedSHA256,Authority:authority,Observer:pub,VerifyOperational:func(ctx context.Context,specIn voicepermitreview.PrivateAuthoritySpec,intentIn voicepermitreview.Intent,schema,recovery,observerExpected string)error{if specIn!=spec||intentIn!=bindingIntent||schema!=plan.SchemaManifestSHA256||recovery!=plan.RecoverySHA256||observerExpected!=plan.ObserverExpectedSHA256{return errVoiceClaimReview};return nil}}
 badPlanInput:=planInput;badPlanInput.VerifyOperational=func(context.Context,voicepermitreview.PrivateAuthoritySpec,voicepermitreview.Intent,string,string,string)error{return errVoiceClaimReview};if out,e:=s.issuePrivateVoicePlanReview(ctx,badPlanInput);e==nil||len(out.Payload)!=0{t.Fatal("missing operational proof signed plan")}
 planSigned,e:=s.issuePrivateVoicePlanReview(ctx,planInput);if e!=nil||!voicepermitreview.VerifyCanonical(voicepermitreview.PrivatePlanDomain,authPub,planSigned,&plan){t.Fatal("actual owner committed installed plan",e)}
	preflight:=voicepermitreview.PrivateReadiness{PlanSHA256:voicepermitreview.Digest(planSigned.Payload),SchemaManifestSHA256:plan.SchemaManifestSHA256,RecoverySHA256:plan.RecoverySHA256,Observation:voiceClaimTestObservation(id,scope,spec.ManifestSHA256,voicepermitreview.PrivatePlanNonce(plan),now())}
	readySigned,_:=voicepermitreview.Sign(voicepermitreview.PrivateReadinessDomain,observer,preflight)
	collectCalls,checks:=0,0
	input:=PrivateVoiceAuthorityReviewInputs{Plan:planSigned,Readiness:readySigned,ExpectedScope:scope,ExpectedSchemaSHA256:plan.SchemaManifestSHA256,Authority:authority,Observer:pub,Roots:privateRoots,Certificate:privateServerCert,CheckSchema:func(ctx context.Context,digest string)error{checks++;var good bool;e:=db.QueryRow(ctx,"SELECT (SELECT max(version)=68 FROM phara_schema_migrations) AND to_regclass('phara_draft_voice_runtime_bindings') IS NOT NULL AND to_regclass('phara_draft_voice_canary_owner_actions') IS NOT NULL AND to_regclass('phara_draft_voice_supervised_device_diagnostics') IS NOT NULL").Scan(&good);if e!=nil||!good||digest!=plan.SchemaManifestSHA256{return errVoiceClaimReview};return nil},Collect:func(ctx context.Context,p voicepermitreview.PrivateInstalledPlan,n string)(voicepermitreview.Signed,error){collectCalls++;if p!=plan||n!=nonce{return voicepermitreview.Signed{},errVoiceClaimReview};return makeReceipt(id,n),nil}}
	badInput:=input;badInput.Readiness=voicepermitreview.Signed{};if x,e:=s.BuildPrivateVoiceAuthorityReview(ctx,badInput);e==nil||x!=nil||checks!=0{t.Fatal("missing independent readiness reached schema or listener")}
	badInput=input;badInput.CheckSchema=func(context.Context,string)error{return errVoiceClaimReview};if x,e:=s.BuildPrivateVoiceAuthorityReview(ctx,badInput);e==nil||x!=nil{t.Fatal("schema failure constructed listener")}
	privateServer,e:=s.BuildPrivateVoiceAuthorityReview(ctx,input);if e!=nil||privateServer==nil||privateServer.Addr!="192.168.244.2:8443"||checks!=1{t.Fatal("exact private listener constructor",e)}
	// Real local TLS handshake only obtains verified cert state. The unmodified
	// production handler must reject the actual loopback source address.
	states:=make(chan *tls.ConnectionState,1);tlsTest:=httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){states<-r.TLS;privateServer.Handler.ServeHTTP(w,r)}));tlsTest.TLS=privateServer.TLSConfig;tlsTest.StartTLS();defer tlsTest.Close()
	clientTLS,e:=voicepermitreview.PrivateAuthorityClientTLS(spec,privateRoots,privateRuntimeCert);if e!=nil{t.Fatal(e)}
	tr:=&http.Transport{TLSClientConfig:clientTLS,DisableKeepAlives:true};defer tr.CloseIdleConnections();localClient:=&http.Client{Transport:tr,Timeout:2*time.Second}
	reg:=voicepermitreview.PrivateRegistrationRequest{Permit:id,Scope:scope,ManifestSHA256:spec.ManifestSHA256,InstanceNonceSHA256:nonce,RuntimePublicKey:runtimePub,IssuedUnix:now().Unix()};regSigned,_:=voicepermitreview.Sign(voicepermitreview.PrivateRegistrationDomain,runtimeKey,reg);rawReg,_:=json.Marshal(regSigned)
	req,e:=http.NewRequestWithContext(ctx,"POST",tlsTest.URL+voicepermitreview.PrivateRegistrationPath,bytes.NewReader(rawReg));if e!=nil{t.Fatal(e)};req.Host=voicepermitreview.PrivateAuthorityName+":"+voicepermitreview.PrivateAuthorityPort;req.Header.Set("Content-Type","application/json")
	resp,e:=localClient.Do(req);if e!=nil{t.Fatal("actual synthetic mTLS handshake",e)};resp.Body.Close();if resp.StatusCode!=403{t.Fatal("loopback private source was accepted")}
	var verifiedTLS *tls.ConnectionState;select{case verifiedTLS=<-states:case <-time.After(time.Second):t.Fatal("verified TLS state missing")}
	invoke:=func(path string,signed voicepermitreview.Signed)(voicepermitreview.Signed,int){t.Helper();raw,_:=json.Marshal(signed);r:=httptest.NewRequest("POST",path,bytes.NewReader(raw));r.Host=voicepermitreview.PrivateAuthorityName+":"+voicepermitreview.PrivateAuthorityPort;r.RemoteAddr=spec.RuntimeIPv4+":12345";r.TLS=verifiedTLS;r.Header.Set("Content-Type","application/json");w:=httptest.NewRecorder();privateServer.Handler.ServeHTTP(w,r);var out voicepermitreview.Signed;if w.Code==200&&json.Unmarshal(w.Body.Bytes(),&out)!=nil{t.Fatal("private response malformed")};return out,w.Code}
	if _,code:=invoke(voicepermitreview.PrivateObservationPath,regSigned);code!=503||collectCalls!=0{t.Fatal("unbound proof reached collector")}
	forgedReg,_:=voicepermitreview.Sign(voicepermitreview.PrivateRegistrationDomain,foreignKey,reg);if _,code:=invoke(voicepermitreview.PrivateRegistrationPath,forgedReg);code!=503{t.Fatal("forged registration accepted")}
	bound,privateCode:=invoke(voicepermitreview.PrivateRegistrationPath,regSigned);if privateCode!=200{t.Fatal("actual bound registration failed",privateCode)};if _,ok:=voicepermitreview.VerifyPrivateRuntimeBinding(authPub,runtimePub,bound,spec,bindingIntent,id,nonce,now());!ok{t.Fatal("runtime registration receipt invalid")}
	if _,code:=invoke(voicepermitreview.PrivateRegistrationPath,regSigned);code!=503{t.Fatal("registration replay accepted")};if out,e:=s.issuePrivateVoicePlanReview(ctx,planInput);e==nil||len(out.Payload)!=0{t.Fatal("new plan issued for already bound permit")}
	receipt,privateCode=invoke(voicepermitreview.PrivateObservationPath,regSigned);if privateCode!=200||collectCalls!=1{t.Fatal("bound distinct observation failed",privateCode)};var observed voicepermitreview.Observation;if !voicepermitreview.VerifyCanonical(voicepermitreview.ObserverDomain,pub,receipt,&observed){t.Fatal("observer proof invalid")}
	poll,e=voicepermitreview.NewPollNonce();if e!=nil{t.Fatal(e)};cr=voicepermitreview.ClaimRequest{Permit:id,InstanceNonceSHA256:nonce,PollNonce:poll,IssuedUnix:now().Unix(),Observation:receipt};request,_=voicepermitreview.Sign(voicepermitreview.ClaimRequestDomain,runtimeKey,cr);out,privateCode=invoke(voicepermitreview.PrivateClaimPath,request);if privateCode!=200{t.Fatal("registered private claim failed",privateCode)};claim,claimed,ok=voicepermitreview.VerifyClaimResponse(out,request,cr,authPub,now());if !ok{t.Fatal("registered claim response invalid")}
	poll,e=voicepermitreview.NewPollNonce();if e!=nil{t.Fatal(e)};r=voicepermitreview.StatusRequest{Permit:id,InstanceNonceSHA256:nonce,PollNonce:poll,IssuedUnix:now().Unix(),Claim:claim,Observation:receipt};signed,_=voicepermitreview.Sign(voicepermitreview.StatusRequestDomain,runtimeKey,r);response,privateCode=invoke(voicepermitreview.PrivateStatusPath,signed);if privateCode!=200{t.Fatal("registered status failed",privateCode)};_,_,_,until,ok=voicepermitreview.VerifyStatusRequest(signed,runtimePub,authPub,pub,now());if !ok{t.Fatal("registered status request invalid")};if _,ok=voicepermitreview.VerifyStatusResponse(response,signed,r,claimed,authPub,now(),until);!ok{t.Fatal("registered current status invalid")}
	if changed,e:=s.terminateVoiceCanaryReview(ctx,id,nonce,false);e!=nil||!changed{t.Fatal("registered permit revoke")}
	if _,code:=invoke(voicepermitreview.PrivateObservationPath,regSigned);code!=503||collectCalls!=1{t.Fatal("terminal registered proof reached collector")}
	if _,code:=invoke(voicepermitreview.PrivateStatusPath,signed);code!=503{t.Fatal("terminal registered status authorized")}
	t.Log("actual owner PG extended authority constructor/schema callback, actual local mTLS rejects loopback; synthetic exact socket metadata tests bind CAS, distinct observer sample, signed claim/status, terminal revoke; no actual private subnet or independent WAN source")
}

func voicePrivatePGTestCerts(t *testing.T)(*x509.CertPool,tls.Certificate,tls.Certificate){
	t.Helper();now:=time.Now();caPub,caKey,e:=ed25519.GenerateKey(rand.Reader);if e!=nil{t.Fatal(e)};ca:=&x509.Certificate{SerialNumber:big.NewInt(1),NotBefore:now.Add(-time.Hour),NotAfter:now.Add(time.Hour),IsCA:true,BasicConstraintsValid:true,KeyUsage:x509.KeyUsageCertSign};raw,e:=x509.CreateCertificate(rand.Reader,ca,ca,caPub,caKey);if e!=nil{t.Fatal(e)};root,e:=x509.ParseCertificate(raw);if e!=nil{t.Fatal(e)};roots:=x509.NewCertPool();roots.AddCert(root)
	leaf:=func(id int64,name string,usage x509.ExtKeyUsage)tls.Certificate{pub,key,e:=ed25519.GenerateKey(rand.Reader);if e!=nil{t.Fatal(e)};c:=&x509.Certificate{SerialNumber:big.NewInt(id),NotBefore:now.Add(-time.Hour),NotAfter:now.Add(time.Hour),DNSNames:[]string{name},KeyUsage:x509.KeyUsageDigitalSignature,ExtKeyUsage:[]x509.ExtKeyUsage{usage}};der,e:=x509.CreateCertificate(rand.Reader,c,root,pub,caKey);if e!=nil{t.Fatal(e)};return tls.Certificate{Certificate:[][]byte{der,raw},PrivateKey:key}}
	return roots,leaf(2,voicepermitreview.PrivateAuthorityName,x509.ExtKeyUsageServerAuth),leaf(3,voicepermitreview.PrivateRuntimeName,x509.ExtKeyUsageClientAuth)
}
