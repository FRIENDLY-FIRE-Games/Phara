package messenger

// Distinct supervised-direct gate. Never constructs a strict WAN observation.
// Exact current app ACL/audio-only publication and close/removal remain the
// existing VoiceController behavior. No ordinary caller or provider yet.
import (
 "context"
 "crypto/ed25519"
 "sync"
 "sync/atomic"
 "time"
 "phara/internal/voicepermitreview"
)
type voiceDirectSnapshot struct {observation voicepermitreview.DirectObservation;deadline time.Time}
type voiceDirectGateState struct {maintenance voicepermitreview.DirectMaintenance;claim voicepermitreview.DirectClaim;current atomic.Pointer[voiceDirectSnapshot]}
func(g *voiceCanaryGate) directDeadline(now time.Time)(time.Time,bool){
 if g.direct==nil||g.closed.Load(){return time.Time{},false};s:=g.direct.current.Load();if s==nil{return time.Time{},false};p:=g.direct.claim;until,ok:=voicepermitreview.DirectObservationDeadline(s.observation,g.direct.maintenance,p.Permit,p.InstanceNonceSHA256,p.Intent,now);if !ok||!s.deadline.After(now)||!now.Before(g.permit.end){g.closed.Store(true);return time.Time{},false};if s.deadline.Before(until){until=s.deadline};return until,!g.closed.Load()
}
func(v *VoiceController) observeVoiceDirect(o voicepermitreview.DirectObservation,deadline time.Time)bool{
 g:=v.canary;if g==nil||g.direct==nil||!g.requireStatus{return false};now:=v.now();g.mu.Lock();p:=g.direct.claim;until,valid:=voicepermitreview.DirectObservationDeadline(o,g.direct.maintenance,p.Permit,p.InstanceNonceSHA256,p.Intent,now);valid=valid&&deadline.After(now)&&!deadline.After(until)&&!deadline.After(g.permit.end)
 if old:=g.direct.current.Load();old!=nil{_,oldOK:=g.directDeadline(now);previous:=old.observation;valid=valid&&oldOK&&previous.AdvertisedIPv4==o.AdvertisedIPv4&&o.EgressUnix>=previous.EgressUnix&&o.SiteUnix>=previous.SiteUnix&&o.TLSUnix>=previous.TLSUnix&&o.RuntimeUnix>=previous.RuntimeUnix&&o.ObservedUnix>=previous.ObservedUnix}
 if !valid||g.closed.Load(){g.closed.Store(true);g.mu.Unlock();v.closeCanaryReview();return false};g.direct.current.Store(&voiceDirectSnapshot{observation:o,deadline:deadline});g.mu.Unlock();return !g.closed.Load()
}
type voiceDirectWatchdogReview struct {v *VoiceController;claim voicepermitreview.Signed;permit voicepermitreview.DirectClaim;maintenance voicepermitreview.DirectMaintenance;runtime ed25519.PrivateKey;authority,observer ed25519.PublicKey;exchange voicepermitreview.Exchange;mu sync.Mutex}
func newVoiceDirectWatchdogReview(scope,manifest,id,nonce string,maintenance voicepermitreview.DirectMaintenance,claim voicepermitreview.Signed,runtime ed25519.PrivateKey,authority,observer ed25519.PublicKey,exchange voicepermitreview.Exchange,now func()time.Time,key string,secret []byte,authorize VoiceAuthorization,transport VoiceRoomTransport)(*VoiceController,*voiceDirectWatchdogReview,error){
 if now==nil||exchange==nil||len(runtime)!=ed25519.PrivateKeySize||!voicepermitreview.DistinctKeys(runtime.Public().(ed25519.PublicKey),authority,observer){return nil,nil,errVoiceDenied};p,ok:=voicepermitreview.VerifyDirectClaim(authority,claim,maintenance,id,nonce,now());if !ok||p.Intent.Scope!=scope||p.Intent.ManifestSHA256!=manifest{return nil,nil,errVoiceDenied}
 permit:=voiceCanaryPermit{scope:p.Intent.Scope,channel:p.Intent.Channel,accounts:p.Intent.Accounts,start:time.Unix(p.Intent.StartUnix,0),end:time.Unix(p.LeaseUntilUnix,0)};v,g,e:=newVoiceCanaryReviewController(permit,key,secret,authorize,transport);if e!=nil{return nil,nil,e};g.requireStatus=true;g.direct=&voiceDirectGateState{maintenance:maintenance,claim:p};v.now=now
 w:=&voiceDirectWatchdogReview{v:v,claim:voicepermitreview.Signed{Payload:append([]byte(nil),claim.Payload...),Signature:append([]byte(nil),claim.Signature...)},permit:p,maintenance:maintenance,runtime:append(ed25519.PrivateKey(nil),runtime...),authority:append(ed25519.PublicKey(nil),authority...),observer:append(ed25519.PublicKey(nil),observer...),exchange:exchange};return v,w,nil
}
func(w *voiceDirectWatchdogReview) step(parent context.Context,receipt voicepermitreview.Signed)bool{
 w.mu.Lock();defer w.mu.Unlock();if w.v.canary.closed.Load(){return false};fail:=func()bool{w.v.closeCanaryReview();return false};now:=w.v.now();nonce,e:=voicepermitreview.NewPollNonce();if e!=nil{return fail()};p:=w.permit;r:=voicepermitreview.StatusRequest{Permit:p.Permit,InstanceNonceSHA256:p.InstanceNonceSHA256,PollNonce:nonce,IssuedUnix:now.Unix(),Claim:w.claim,Observation:receipt};signed,ok:=voicepermitreview.Sign(voicepermitreview.DirectStatusRequestDomain,w.runtime,r);if !ok{return fail()};pub:=w.runtime.Public().(ed25519.PublicKey);if _,_,_,_,ok=voicepermitreview.VerifyDirectStatusRequest(signed,pub,w.authority,w.observer,w.maintenance,now);!ok{return fail()};ctx,cancel:=context.WithTimeout(parent,2*time.Second);defer cancel();response,e:=w.exchange(ctx,signed);if e!=nil||ctx.Err()!=nil{return fail()};now=w.v.now();request,p2,o,until,ok:=voicepermitreview.VerifyDirectStatusRequest(signed,pub,w.authority,w.observer,w.maintenance,now);if !ok||p2!=p{return fail()};deadline,ok:=voicepermitreview.VerifyDirectStatusResponse(response,signed,request,p,w.authority,now,until);if !ok||!w.v.observeVoiceDirect(o,deadline){return fail()};return true
}
func(w *voiceDirectWatchdogReview) run(ctx context.Context,collect func(context.Context)(voicepermitreview.Signed,error)){defer w.v.closeCanaryReview();if collect==nil{return};ticker:=time.NewTicker(3*time.Second);defer ticker.Stop();for{sampleCtx,cancel:=context.WithTimeout(ctx,2*time.Second);receipt,e:=collect(sampleCtx);timedOut:=sampleCtx.Err()!=nil;cancel();if e!=nil||timedOut||!w.step(ctx,receipt){return};select{case <-ctx.Done():return;case <-ticker.C:}}}
