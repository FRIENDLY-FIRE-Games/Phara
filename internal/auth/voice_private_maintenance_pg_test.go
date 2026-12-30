package auth

// Disposable actual owner and distinct Messenger database membership proof.
// No live routes/provider/keys/credentials, no user grant or real media.
import (
 "bytes"
 "context"
 "crypto/ed25519"
 "encoding/base64"
 "encoding/json"
 "net/http"
 "net/http/httptest"
 "os"
 "strings"
 "sync/atomic"
 "testing"
 "time"
 "github.com/jackc/pgx/v5/pgxpool"
 "phara/internal/messenger"
 "phara/internal/platform"
 "phara/internal/voicepermitreview"
)
const voiceMaintenanceOwnerDSN="postgres://phara:synthetic-maintenance-only@127.0.0.1:5432/phara?sslmode=disable"
const voiceMaintenanceMessengerDSN="postgres://phara_messenger:synthetic-membership-only@127.0.0.1:5432/messenger?sslmode=disable"

func TestVoicePrivateMaintenanceReviewPostgres(t *testing.T){
 if os.Getenv("PHARA_VOICE_MAINTENANCE_LOCAL_FIXTURE")!="1"{t.Skip("explicit isolated membership maintenance fixture")}
 if os.Getenv("PHARA_TEST_VOICE_MAINTENANCE_OWNER_URL")!=voiceMaintenanceOwnerDSN||os.Getenv("PHARA_TEST_VOICE_MAINTENANCE_MESSENGER_URL")!=voiceMaintenanceMessengerDSN{t.Fatal("not exact disposable role targets")}
 voiceOwnerFixtureLoopbackOnly(t)
 ctx,cancel:=context.WithTimeout(t.Context(),60*time.Second);defer cancel()
 ownerDB,e:=pgxpool.New(ctx,voiceMaintenanceOwnerDSN);if e!=nil{t.Fatal(e)};defer ownerDB.Close()
 messengerDB,e:=pgxpool.New(ctx,voiceMaintenanceMessengerDSN);if e!=nil{t.Fatal(e)};defer messengerDB.Close()
 var ready bool
 e=ownerDB.QueryRow(ctx,"SELECT current_database()='phara' AND current_user='phara' AND inet_server_addr()='127.0.0.1'::inet AND inet_client_addr()='127.0.0.1'::inet AND (SELECT max(version)=69 FROM phara_schema_migrations) AND NOT EXISTS(SELECT 1 FROM phara_accounts) AND NOT EXISTS(SELECT 1 FROM phara_draft_voice_canary_owner_actions) AND NOT EXISTS(SELECT 1 FROM phara_draft_voice_runtime_bindings)").Scan(&ready);if e!=nil||!ready{t.Fatal("fresh exact ordinary M069 fixture required",e)}
 e=messengerDB.QueryRow(ctx,"SELECT current_database()='messenger' AND current_user='phara_messenger' AND inet_server_addr()='127.0.0.1'::inet AND inet_client_addr()='127.0.0.1'::inet AND to_regclass('messenger_schema_migrations') IS NULL").Scan(&ready);if e!=nil||!ready{t.Fatal("fresh exact Messenger fixture required",e)}
 for _,dsn:=range []string{"postgres://phara:synthetic-maintenance-only@127.0.0.1:5432/messenger?sslmode=disable","postgres://phara_messenger:synthetic-membership-only@127.0.0.1:5432/phara?sslmode=disable"}{bad,e:=pgxpool.New(ctx,dsn);if e==nil{e=bad.Ping(ctx);bad.Close()};if e==nil{t.Fatal("cross-database synthetic roles not isolated")}}
 var scope string;if e=ownerDB.QueryRow(ctx,"SELECT server_scope::text FROM phara_platform_config WHERE singleton").Scan(&scope);e!=nil{t.Fatal(e)}
 store:=messenger.Store{DB:messengerDB,Scope:scope};if e=store.Migrate(ctx);e!=nil{t.Fatal("actual Messenger migration",e)}
 if e=messengerDB.QueryRow(ctx,"SELECT (SELECT max(version)=9 FROM messenger_schema_migrations) AND to_regclass('phara_accounts') IS NULL").Scan(&ready);e!=nil||!ready{t.Fatal("Messenger schema boundary",e)}
 var offset atomic.Int64;now:=func()time.Time{return time.Now().UTC().Add(time.Duration(offset.Load()))}
 const origin="http://127.0.0.1:18080";s,e:=New(ownerDB,origin,base64.StdEncoding.EncodeToString(make([]byte,32)));if e!=nil{t.Fatal(e)};s.now=now
 mux:=http.NewServeMux();s.Register(mux)
 for _,path:=range []string{"/api/auth/admin/voice-canary/prepare","/api/auth/admin/voice-canary/maintenance","/internal/platform/voice-canary/claim"}{if _,pattern:=mux.Handler(httptest.NewRequest("POST",path,nil));pattern!=""{t.Fatal("unexpected ordinary maintenance route")}}
 const email="voice-maint-owner@example.test";const password="synthetic voice maintenance long password!"
 hash,e:=newPassword(password);if e!=nil{t.Fatal(e)};defer clear(hash);secret:=bytes.Repeat([]byte{79},20);defer clear(secret);sealed:=s.secrets.Seal(nil,nil,secret,[]byte(email));defer clear(sealed)
 var owner,a,b,outsider int64
 if e=ownerDB.QueryRow(ctx,"INSERT INTO phara_accounts(email,activated_at,totp_secret,password_hash,is_first_admin,last_totp_step) VALUES($1,$2,$3,$4,true,-1) RETURNING id",email,now(),sealed,hash).Scan(&owner);e!=nil{t.Fatal(e)}
 for _,x:=range []struct{email string;id *int64}{{"voice-maint-a@example.test",&a},{"voice-maint-b@example.test",&b},{"voice-maint-outsider@example.test",&outsider}}{if e=ownerDB.QueryRow(ctx,"INSERT INTO phara_accounts(email,activated_at,totp_secret) VALUES($1,$2,'') RETURNING id",x.email,now()).Scan(x.id);e!=nil{t.Fatal(e)}}
 call:=func(path string,body any,totp string,want int)*httptest.ResponseRecorder{t.Helper();raw,_:=json.Marshal(body);r:=httptest.NewRequest("POST",path,bytes.NewReader(raw));r.Header.Set("Origin",origin);r.Header.Set("Content-Type","application/json");if totp!=""{r.AddCookie(&http.Cookie{Name:"phara_totp",Value:totp})};w:=httptest.NewRecorder();mux.ServeHTTP(w,r);if w.Code!=want{t.Fatalf("actual auth %s %d expected %d",path,w.Code,want)};return w}
 cookie:=func(w *httptest.ResponseRecorder,name string)string{t.Helper();for _,c:=range w.Result().Cookies(){if c.Name==name&&c.Value!=""{return c.Value}};t.Fatal("missing actual auth cookie");return ""}
 challenge:=cookie(call("/api/auth/login",map[string]string{"email":email,"password":password},"",200),"phara_totp");session:=cookie(call("/api/auth/totp",map[string]string{"code":totpCode(secret,now().Unix()/30)},challenge,200),"phara_session")
 channel:=platform.RandomID();if _,e=messengerDB.Exec(ctx,"INSERT INTO messenger_channels(id,kind,visibility,name,creator_id) VALUES($1::uuid,'voice','private','Synthetic maintenance room',$2)",channel,a);e!=nil{t.Fatal(e)};if _,e=messengerDB.Exec(ctx,"INSERT INTO messenger_channel_members(channel_id,account_id,role) VALUES($1::uuid,$2,'creator')",channel,a);e!=nil{t.Fatal(e)}
 if e=store.ChangeMember(ctx,a,channel,b,true);e!=nil{t.Fatal("actual member mutation",e)}
 accounts:=[2]int64{a,b};digest,e:=store.VoiceCanaryMembershipDigest(ctx,channel,accounts);if e!=nil||!voicepermitreview.ReviewHash(digest){t.Fatal("actual private membership digest",e)}
 intent:=voicepermitreview.Intent{Scope:scope,Channel:channel,Accounts:accounts,ManifestSHA256:strings.Repeat("a",64),MembershipSHA256:digest,MaintenanceSHA256:strings.Repeat("b",64),StartUnix:now().Add(5*time.Minute).Unix(),EndUnix:now().Add(30*time.Minute).Unix()}
 membershipKey:=ed25519.NewKeyFromSeed(bytes.Repeat([]byte{80},32));foreign:=ed25519.NewKeyFromSeed(bytes.Repeat([]byte{81},32));authority:=ed25519.NewKeyFromSeed(bytes.Repeat([]byte{82},32));observer:=ed25519.NewKeyFromSeed(bytes.Repeat([]byte{83},32));mp:=membershipKey.Public().(ed25519.PublicKey)
 signed,e:=store.PrivateVoiceMembershipReceiptReview(ctx,intent,membershipKey);if e!=nil||!voicepermitreview.VerifyPrivateMembershipReceipt(mp,signed,intent,now()){t.Fatal("actual current signed membership",e)}
 spec:=voicepermitreview.PrivateAuthoritySpec{Scope:scope,ManifestSHA256:intent.ManifestSHA256,AuthorityIPv4:"192.168.244.2",RuntimeIPv4:"192.168.244.3",AuthorityCertSHA256:strings.Repeat("c",64),RuntimeCertSHA256:strings.Repeat("d",64)}
 in:=PrivateVoiceMaintenanceReviewInputs{Intent:intent,Spec:spec,Membership:signed,MembershipKey:mp,AuthorityKey:authority.Public().(ed25519.PublicKey),ObserverKey:observer.Public().(ed25519.PublicKey),ExpectedSchemaSHA256:strings.Repeat("e",64),RecoverySHA256:strings.Repeat("f",64),ExpectedObserverSHA256:strings.Repeat("1",64),VerifyOperational:func(ctx context.Context,p voicepermitreview.PrivateAuthoritySpec,i voicepermitreview.Intent,schema,recovery,observerExpected string)error{if p!=spec||i!=intent||schema!=strings.Repeat("e",64)||recovery!=strings.Repeat("f",64)||observerExpected!=strings.Repeat("1",64){return errFreshOwnerBinding};return nil}}
 rows:=func()int{t.Helper();var n int;if e:=ownerDB.QueryRow(ctx,"SELECT count(*) FROM phara_draft_voice_canary_owner_actions").Scan(&n);e!=nil{t.Fatal(e)};return n}
 bad:=in;bad.MembershipKey=foreign.Public().(ed25519.PublicKey);if p,e:=s.preparePrivateVoiceMaintenanceReview(ctx,owner,hashToken(session),bad);e==nil||p.Handle!=""||rows()!=0{t.Fatal("foreign membership signer prepared owner action")}
 stale,_:=voicepermitreview.Sign(voicepermitreview.PrivateMembershipReceiptDomain,membershipKey,voicepermitreview.PrivateMembershipReceipt{Intent:intent,MeasuredUnix:now().Add(-time.Minute).Unix()});bad=in;bad.Membership=stale;if p,e:=s.preparePrivateVoiceMaintenanceReview(ctx,owner,hashToken(session),bad);e==nil||p.Handle!=""||rows()!=0{t.Fatal("stale signed membership prepared owner action")}
 bad=in;bad.VerifyOperational=nil;if p,e:=s.preparePrivateVoiceMaintenanceReview(ctx,owner,hashToken(session),bad);e==nil||p.Handle!=""||rows()!=0{t.Fatal("missing operational proof prepared owner action")}
 if p,e:=s.preparePrivateVoiceMaintenanceReview(ctx,owner,hashToken("synthetic-wrong-session"),in);e==nil||p.Handle!=""||rows()!=0{t.Fatal("wrong owner session prepared action")}
 prepared,e:=s.preparePrivateVoiceMaintenanceReview(ctx,owner,hashToken(session),in);if e!=nil||prepared.Handle==""||prepared.PermitID==""||prepared.Intent!=intent||rows()!=1{t.Fatal("actual owner maintenance preparation",e)}
 if p,e:=s.preparePrivateVoiceMaintenanceReview(ctx,owner,hashToken(session),in);e==nil||p.Handle!=""||rows()!=1{t.Fatal("duplicate active maintenance action")}
 offset.Store(int64(30*time.Second));result,e:=s.approveVoiceCanaryReview(ctx,owner,hashToken(session),prepared.Handle,password,totpCode(secret,now().Unix()/30));if e!=nil||result!=freshOwnerCommitted{t.Fatal("actual distinct owner password/TOTP approval",e)}
 var state string;if e=ownerDB.QueryRow(ctx,"SELECT state FROM phara_draft_voice_canary_owner_actions WHERE permit_id=$1::uuid AND membership_sha256=$2",prepared.PermitID,digest).Scan(&state);e!=nil||state!="approved"{t.Fatal("exact approved intent missing",e)}
 if e=store.ChangeMember(ctx,a,channel,outsider,true);e!=nil{t.Fatal(e)};if _,e=store.VoiceCanaryMembershipDigest(ctx,channel,accounts);e==nil{t.Fatal("extra private member digest accepted")};if out,e:=store.PrivateVoiceMembershipReceiptReview(ctx,intent,membershipKey);e==nil||len(out.Payload)!=0{t.Fatal("extra member received receipt")}
 if e=store.ChangeMember(ctx,a,channel,outsider,false);e!=nil{t.Fatal(e)};if e=store.ChangeMember(ctx,a,channel,b,false);e!=nil{t.Fatal(e)};if e=store.ChangeMember(ctx,a,channel,b,true);e!=nil{t.Fatal(e)}
 changed,e:=store.VoiceCanaryMembershipDigest(ctx,channel,accounts);if e!=nil||changed==digest{t.Fatal("remove/rejoin ABA digest did not change",e)};if out,e:=store.PrivateVoiceMembershipReceiptReview(ctx,intent,membershipKey);e==nil||len(out.Payload)!=0{t.Fatal("old approved membership reissued")}
 if _,e=messengerDB.Exec(ctx,"UPDATE messenger_channels SET visibility='public' WHERE id=$1::uuid",channel);e!=nil{t.Fatal(e)};if _,e=store.VoiceCanaryMembershipDigest(ctx,channel,accounts);e==nil{t.Fatal("public channel accepted")}
 if _,e=messengerDB.Exec(ctx,"UPDATE messenger_channels SET visibility='private',archived_at=now() WHERE id=$1::uuid",channel);e!=nil{t.Fatal(e)};if _,e=store.VoiceCanaryMembershipDigest(ctx,channel,accounts);e==nil{t.Fatal("archived channel accepted")}
 if e=ownerDB.QueryRow(ctx,"SELECT NOT EXISTS(SELECT 1 FROM phara_draft_voice_runtime_bindings) AND NOT EXISTS(SELECT 1 FROM phara_draft_voice_canary_owner_actions WHERE state='claimed')").Scan(&ready);e!=nil||!ready{t.Fatal("membership/owner approval activated voice",e)}
 t.Log("PASS actual separate Messenger current membership/receipt, extra/remove-rejoin/public/archive denial, actual owner fresh MFA maintenance preparation, wrong signer/session/operational and duplicate denial, approved only without grant/runtime; no real user, WAN or media")
}
