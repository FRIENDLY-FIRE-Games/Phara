package messenger

// Review-only signed owner status + independent observation adapter. Neither
// ordinary startup nor a public request can construct this watchdog. A real
// WAN collector, identity keys, private transport and continuous renewal are
// still missing; only a nonrenewing short synthetic claim is accepted.
import (
 "context"
 "crypto/ed25519"
 "net/netip"
 "sync"
 "time"
 "phara/internal/voicepermitreview"
)

type voiceCanaryWatchdogReview struct {
 v *VoiceController
 claim voicepermitreview.Signed
 permit voicepermitreview.Claim
 runtime ed25519.PrivateKey
 authority,observer ed25519.PublicKey
 exchange voicepermitreview.Exchange
 mu sync.Mutex
}

func newVoiceCanaryWatchdogReview(scope,manifest,id,nonce string,claim voicepermitreview.Signed,runtime ed25519.PrivateKey,authority,observer ed25519.PublicKey,exchange voicepermitreview.Exchange,now func()time.Time,key string,secret []byte,authorize VoiceAuthorization,transport VoiceRoomTransport)(*VoiceController,*voiceCanaryWatchdogReview,error){
 if now==nil||exchange==nil||len(runtime)!=ed25519.PrivateKeySize||!voicepermitreview.DistinctKeys(runtime.Public().(ed25519.PublicKey),authority,observer){return nil,nil,errVoiceDenied}
 p,ok:=voicepermitreview.VerifyClaim(authority,claim,id,nonce,now());if !ok||p.Intent.Scope!=scope||p.Intent.ManifestSHA256!=manifest{return nil,nil,errVoiceDenied}
 permit:=voiceCanaryPermit{scope:p.Intent.Scope,channel:p.Intent.Channel,accounts:p.Intent.Accounts,start:time.Unix(p.Intent.StartUnix,0),end:time.Unix(p.LeaseUntilUnix,0)}
 v,g,e:=newVoiceCanaryReviewController(permit,key,secret,authorize,transport);if e!=nil{return nil,nil,e};g.requireStatus=true;v.now=now
 w:=&voiceCanaryWatchdogReview{v:v,claim:voicepermitreview.Signed{Payload:append([]byte(nil),claim.Payload...),Signature:append([]byte(nil),claim.Signature...)},permit:p,runtime:append(ed25519.PrivateKey(nil),runtime...),authority:append(ed25519.PublicKey(nil),authority...),observer:append(ed25519.PublicKey(nil),observer...),exchange:exchange}
 return v,w,nil
}

func (w *voiceCanaryWatchdogReview) step(parent context.Context,receipt voicepermitreview.Signed)bool{
 w.mu.Lock();defer w.mu.Unlock()
 if w.v.canary.closed.Load(){return false}
 fail:=func()bool{w.v.closeCanaryReview();return false}
 now:=w.v.now();nonce,e:=voicepermitreview.NewPollNonce();if e!=nil{return fail()}
 p:=w.permit;r:=voicepermitreview.StatusRequest{Permit:p.Permit,InstanceNonceSHA256:p.InstanceNonceSHA256,PollNonce:nonce,IssuedUnix:now.Unix(),Claim:w.claim,Observation:receipt}
 signed,ok:=voicepermitreview.Sign(voicepermitreview.StatusRequestDomain,w.runtime,r);if !ok{return fail()}
 pub:=w.runtime.Public().(ed25519.PublicKey)
 _,_,_,_,ok=voicepermitreview.VerifyStatusRequest(signed,pub,w.authority,w.observer,now);if !ok{return fail()}
 ctx,cancel:=context.WithTimeout(parent,2*time.Second);defer cancel()
 response,e:=w.exchange(ctx,signed);if e!=nil||ctx.Err()!=nil{return fail()}
 now=w.v.now();request,p2,o,until,ok:=voicepermitreview.VerifyStatusRequest(signed,pub,w.authority,w.observer,now);if !ok||p2!=p{return fail()}
 deadline,ok:=voicepermitreview.VerifyStatusResponse(response,signed,request,p,w.authority,now,until);if !ok{return fail()}
 observation:=voiceCanaryObservation{observedAt:time.Unix(o.ObservedUnix,0),siteAt:time.Unix(o.SiteUnix,0),turnAt:time.Unix(o.TURNUnix,0),router:netip.MustParseAddr(o.WAN),external:netip.MustParseAddr(o.External),node:netip.MustParseAddr(o.Node),site:[2]netip.Addr{netip.MustParseAddr(o.Site[0]),netip.MustParseAddr(o.Site[1])},turn:[2]netip.Addr{netip.MustParseAddr(o.TURN[0]),netip.MustParseAddr(o.TURN[1])},dnsVerified:true,certificateHealthy:o.CertificateHealthy,runtimeIdentityVerified:o.RuntimeIdentityVerified,revocationHealthy:o.RevocationHealthy}
 if !w.v.observeCanaryAndStatusReview(observation,&deadline){return fail()};return true
}

// A separately reviewed caller must run both this watchdog and the existing
// VoiceController.Run (private SFU removal retry). One failed sample/status,
// timeout or shutdown closes local signaling immediately and queues removal;
// a fresh observation never reopens. Provider implementations must honor ctx.
func(w *voiceCanaryWatchdogReview)run(ctx context.Context,collect func(context.Context)(voicepermitreview.Signed,error)){
 defer w.v.closeCanaryReview();if collect==nil{return}
 ticker:=time.NewTicker(3*time.Second);defer ticker.Stop()
 for{
  sampleCtx,cancel:=context.WithTimeout(ctx,2*time.Second);receipt,e:=collect(sampleCtx);timedOut:=sampleCtx.Err()!=nil;cancel();if e!=nil||timedOut||!w.step(ctx,receipt){return}
  select{case <-ctx.Done():return;case <-ticker.C:}
 }
}
