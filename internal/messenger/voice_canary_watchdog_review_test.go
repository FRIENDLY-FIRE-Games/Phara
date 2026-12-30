package messenger

import (
 "bytes"
 "context"
 "crypto/ed25519"
 "crypto/tls"
 "crypto/x509"
 "encoding/hex"
 "errors"
 "net/http/httptest"
 "strings"
 "sync/atomic"
 "testing"
 "time"
 "phara/internal/platform"
 "phara/internal/voicepermitreview"
)

func watchdogReviewFixture(t *testing.T)(*VoiceController,*voiceCanaryWatchdogReview,*fakeVoiceSFU,*atomic.Int64,*atomic.Bool,voicepermitreview.Signed){
 t.Helper();var clock atomic.Int64;clock.Store(time.Unix(1_800_000_000,0).Unix());now:=func()time.Time{return time.Unix(clock.Load(),0).UTC()}
 runtime:=ed25519.NewKeyFromSeed(bytes.Repeat([]byte{61},32));authority:=ed25519.NewKeyFromSeed(bytes.Repeat([]byte{62},32));observer:=ed25519.NewKeyFromSeed(bytes.Repeat([]byte{63},32))
 runtimePub:=runtime.Public().(ed25519.PublicKey);authPub:=authority.Public().(ed25519.PublicKey);observerPub:=observer.Public().(ed25519.PublicKey)
 id:="99999999-9999-4999-8999-999999999999";nonce:=strings.Repeat("d",64);intent:=voicepermitreview.Intent{Scope:voiceScope,Channel:voiceChannel,Accounts:[2]int64{1,2},ManifestSHA256:strings.Repeat("a",64),MembershipSHA256:strings.Repeat("b",64),MaintenanceSHA256:strings.Repeat("c",64),StartUnix:now().Add(-time.Minute).Unix(),EndUnix:now().Add(10*time.Minute).Unix()}
 digest,ok:=voicepermitreview.IntentDigest(intent);if !ok{t.Fatal("bad intent")};wan:="8.8.8.8"
 o:=voicepermitreview.Observation{Permit:id,Scope:voiceScope,Manifest:intent.ManifestSHA256,InstanceNonceSHA256:nonce,WAN:wan,External:wan,Node:wan,Site:[2]string{wan,wan},TURN:[2]string{wan,wan},SiteNoAAAA:[2]bool{true,true},TURNNoAAAA:[2]bool{true,true},CertificateHealthy:true,RuntimeIdentityVerified:true,RevocationHealthy:true,ObservedUnix:now().Unix(),SiteUnix:now().Unix(),TURNUnix:now().Unix()}
 receipt,ok:=voicepermitreview.Sign(voicepermitreview.ObserverDomain,observer,o);if !ok{t.Fatal("bad observation")}
 p:=voicepermitreview.Claim{Purpose:voicepermitreview.OwnerPurpose,Permit:id,Owner:42,OwnerEpoch:5,OwnerRevision:8,Intent:intent,InstanceNonceSHA256:nonce,IntentSHA256:hex.EncodeToString(digest[:]),ObserverSHA256:voicepermitreview.Digest(receipt.Payload),WAN:wan,ApprovedUnix:intent.StartUnix,ClaimedUnix:now().Unix(),LeaseUntilUnix:now().Add(60*time.Second).Unix()}
 claim,ok:=voicepermitreview.Sign(voicepermitreview.AuthorityDomain,authority,p);if !ok{t.Fatal("bad claim")}
 allowed:=&atomic.Bool{};allowed.Store(true)
 // Synthetic authority callback only. Actual DB status adapter is tested
 // separately in the isolated PG fixture; no real WAN provider or SFU here.
 handler:=voicepermitreview.LoopbackHandler(nil,func(_ context.Context,signed voicepermitreview.Signed)(voicepermitreview.Signed,error){
  request,claim,_,until,ok:=voicepermitreview.VerifyStatusRequest(signed,runtimePub,authPub,observerPub,now());if !ok{return voicepermitreview.Signed{},voicepermitreview.ErrReviewTransport};out,ok:=voicepermitreview.Sign(voicepermitreview.StatusResponseDomain,authority,voicepermitreview.StatusFor(signed,request,claim,now(),until,allowed.Load()));if !ok{return voicepermitreview.Signed{},voicepermitreview.ErrReviewTransport};return out,nil
 })
 server:=httptest.NewUnstartedServer(handler);server.TLS=&tls.Config{MinVersion:tls.VersionTLS13};server.StartTLS();t.Cleanup(server.Close)
 roots:=x509.NewCertPool();roots.AddCert(server.Certificate());client,e:=voicepermitreview.NewLoopbackClient(server.URL,roots);if e!=nil{t.Fatal(e)}
 f:=&fakeVoiceSFU{rooms:map[string]int{},active:map[string]bool{}}
 v,w,e:=newVoiceCanaryWatchdogReview(voiceScope,intent.ManifestSHA256,id,nonce,claim,runtime,authPub,observerPub,client.Status,now,"voice-key-1",voiceTestSecret,func(_ context.Context,cap platform.Capability,ticket,channel string)error{if ticket!="ticket"{return errVoiceDenied};return nil},f);if e!=nil{t.Fatal(e)}
 return v,w,f,&clock,allowed,receipt
}

func TestVoiceCanaryWatchdogReviewVerifiedStatusRevokesBoth(t *testing.T){
 v,w,f,clock,allowed,receipt:=watchdogReviewFixture(t);ctx:=context.Background();now:=time.Unix(clock.Load(),0)
 a:=voiceCap(1,"44444444-4444-4444-8444-444444444444",now);b:=voiceCap(2,"55555555-5555-4555-8555-555555555555",now);c:=voiceCap(3,"66666666-6666-4666-8666-666666666666",now)
 if v.observeCanaryReview(canaryTestObservation(now)){t.Fatal("unsigned observation bypassed new status gate")}
 if _,e:=v.Join(ctx,a,"ticket",voiceChannel,voiceTabA);!errors.Is(e,errVoiceDenied){t.Fatal("signed claim alone granted",e)}
 if !w.step(ctx,receipt){t.Fatal("exact signed TLS status denied")}
 if _,e:=v.Join(ctx,c,"ticket",voiceChannel,voiceTabC);!errors.Is(e,errVoiceDenied){t.Fatal("outsider passed",e)}
 ja,e:=v.Join(ctx,a,"ticket",voiceChannel,voiceTabA);if e!=nil||!ja.TokenExpiresAt.Equal(now.Add(voicepermitreview.StatusFreshness)){t.Fatal("status freshness did not clamp grant",e)}
 jb,e:=v.Join(ctx,b,"ticket",voiceChannel,voiceTabB);if e!=nil{t.Fatal(e)}
 sa,ra,e:=v.AuthorizeSignal(ctx,a,"ticket",ja.Token,voiceTabA,true);if e!=nil{t.Fatal(e)};defer ra();sb,rb,e:=v.AuthorizeSignal(ctx,b,"ticket",jb.Token,voiceTabB,true);if e!=nil{t.Fatal(e)};defer rb()
 f.active[ja.Session.ParticipantID]=true;f.active[jb.Session.ParticipantID]=true;f.removeErr=true
 allowed.Store(false);clock.Add(1);if w.step(ctx,receipt){t.Fatal("signed denial passed")}
 for _,s:=range []context.Context{sa,sb}{select{case <-s.Done():default:t.Fatal("status denial did not cancel both signals")}}
 v.Reconcile(ctx);if len(v.blocked)!=2||len(f.removed)!=0{t.Fatal("private removal failures lost")};f.removeErr=false;v.Reconcile(ctx);if len(v.blocked)!=0||len(f.active)!=0||len(f.removed)!=2{t.Fatal("exact removal retry failed")}
 allowed.Store(true);if w.step(ctx,receipt){t.Fatal("fresh allowed response reopened sticky close")}
}

func TestVoiceCanaryWatchdogReviewReplayAndStatusGap(t *testing.T){
 ctx:=context.Background()
 t.Run("replay",func(t *testing.T){v,w,_,_,_,receipt:=watchdogReviewFixture(t);original:=w.exchange;var old voicepermitreview.Signed;w.exchange=func(ctx context.Context,r voicepermitreview.Signed)(voicepermitreview.Signed,error){out,e:=original(ctx,r);old=out;return out,e};if !w.step(ctx,receipt){t.Fatal("first status failed")};w.exchange=func(context.Context,voicepermitreview.Signed)(voicepermitreview.Signed,error){return old,nil};if w.step(ctx,receipt)||!v.canary.closed.Load(){t.Fatal("old poll nonce replay accepted")}})
 t.Run("status-gap",func(t *testing.T){v,w,_,clock,_,receipt:=watchdogReviewFixture(t);if !w.step(ctx,receipt){t.Fatal("first status failed")};clock.Add(int64(voicepermitreview.StatusFreshness/time.Second));if w.step(ctx,receipt)||!v.canary.closed.Load(){t.Fatal("status gap silently reopened")}})
 t.Run("transport-error",func(t *testing.T){v,w,_,_,_,receipt:=watchdogReviewFixture(t);w.exchange=func(context.Context,voicepermitreview.Signed)(voicepermitreview.Signed,error){return voicepermitreview.Signed{},voicepermitreview.ErrReviewTransport};if w.step(ctx,receipt)||!v.canary.closed.Load(){t.Fatal("transport failure allowed")}})
 t.Run("stale-observation",func(t *testing.T){v,w,_,clock,_,receipt:=watchdogReviewFixture(t);clock.Add(60);if w.step(ctx,receipt)||!v.canary.closed.Load(){t.Fatal("stale observation/claim accepted")}})
}
