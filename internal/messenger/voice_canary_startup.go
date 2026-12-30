package messenger

// Explicit trusted-code startup composition for a single consenting audio
// canary. No environment, user request, synthetic receipt or ordinary service
// bearer can supply a real provider. That provider remains unimplemented; the
// normal executable deliberately passes nil until separately reviewed.
import (
 "context"
 "crypto/ed25519"
 "sync"
 "time"
 "phara/internal/platform"
 "phara/internal/voicepermitreview"
)

type VoiceCanaryStartupRequest struct {
 Scope string
 InstanceNonceSHA256 string
 RuntimePublicKey ed25519.PublicKey
 // Narrow one-use proof-of-possession signer, not a general signing API.
 ProvePrivateRegistration func(string,string)(voicepermitreview.Signed,bool)
}

type VoiceCanaryStartupInputs struct {
 // Trusted provider must independently validate current installed reviewed
 // manifest, exact fresh recovery/maintenance and real signed WAN evidence.
 ManifestSHA256 string
 PermitID string
 Intent voicepermitreview.Intent
 Claim voicepermitreview.Exchange
 Authority,Observer ed25519.PublicKey
 Status voicepermitreview.Exchange
 Collect func(context.Context)(voicepermitreview.Signed,error)
 // Installed private provider defers binding until exact current room ACL.
 BindPrivate func(context.Context)error
 SFUOrigin,SFUKey string
 SFUSecret []byte
}

type VoiceCanaryStartupProvider func(context.Context,VoiceCanaryStartupRequest)(VoiceCanaryStartupInputs,error)

// StartVoiceCanary is called only during construction of Server, before its
// HTTP mux is served. Never install a partial controller or fall back to the
// old unrestricted implementation. Ordinary text startup can continue on
// any error. The process runtime key and nonce are freshly generated HERE;
// a restarted process cannot reuse a previously signed claim/instance.
func(s *Server) StartVoiceCanary(ctx context.Context,provider VoiceCanaryStartupProvider)error{
 if s==nil||s.Voice!=nil||s.VoiceMedia!=nil||provider==nil||ctx.Err()!=nil||!platform.ValidID(s.Store.Scope)||s.Store.DB==nil||s.Identity==nil{return errVoiceUnavailable}
 public,runtime,e:=ed25519.GenerateKey(nil);if e!=nil{return errVoiceUnavailable};defer clear(runtime)
 raw,e:=voicepermitreview.NewPollNonce();if e!=nil{return errVoiceUnavailable};nonce:=voicepermitreview.Digest([]byte(raw))
 startup,cancel:=context.WithTimeout(ctx,6*time.Second);defer cancel()
 var proofMu sync.Mutex;proofUsed:=false
 prove:=func(permit,manifest string)(voicepermitreview.Signed,bool){proofMu.Lock();defer proofMu.Unlock();if proofUsed||startup.Err()!=nil||!platform.ValidID(permit)||!voicepermitreview.ReviewHash(manifest){return voicepermitreview.Signed{},false};proofUsed=true;return voicepermitreview.Sign(voicepermitreview.PrivateRegistrationDomain,runtime,voicepermitreview.PrivateRegistrationRequest{Permit:permit,Scope:s.Store.Scope,ManifestSHA256:manifest,InstanceNonceSHA256:nonce,RuntimePublicKey:public,IssuedUnix:s.now().Unix()})}
 inputs,e:=provider(startup,VoiceCanaryStartupRequest{Scope:s.Store.Scope,InstanceNonceSHA256:nonce,RuntimePublicKey:append(ed25519.PublicKey(nil),public...),ProvePrivateRegistration:prove});if e!=nil||startup.Err()!=nil||inputs.Collect==nil||inputs.Claim==nil||inputs.Status==nil||!voicepermitreview.ReviewHash(inputs.ManifestSHA256)||!voicepermitreview.DistinctKeys(public,inputs.Authority,inputs.Observer){return errVoiceUnavailable}
 // Read current channel membership before claiming a permit; the provider's
 // expected intent must be exactly the auth-signed intent after claim. The
 // normal current AuthorizeVoice ACL still applies at every later operation.
 if _,ok:=voicepermitreview.IntentDigest(inputs.Intent);!ok||inputs.Intent.Scope!=s.Store.Scope||inputs.Intent.ManifestSHA256!=inputs.ManifestSHA256||!platform.ValidID(inputs.PermitID){return errVoiceUnavailable}
 for _,account:=range inputs.Intent.Accounts{channel,e:=s.Store.Channel(startup,account,inputs.Intent.Channel);if e!=nil||!channel.Member||channel.Kind!="voice"{return errVoiceUnavailable}}
 media,e:=NewLiveKitVoice(inputs.SFUOrigin,inputs.SFUKey,inputs.SFUSecret);if e!=nil{return errVoiceUnavailable}
 if inputs.BindPrivate!=nil{
  if digest,e:=s.Store.VoiceCanaryMembershipDigest(startup,inputs.Intent.Channel,inputs.Intent.Accounts);e!=nil||digest!=inputs.Intent.MembershipSHA256{return errVoiceUnavailable};if e=inputs.BindPrivate(startup);e!=nil||startup.Err()!=nil{return errVoiceUnavailable}
  collect:=inputs.Collect;inputs.Collect=func(ctx context.Context)(voicepermitreview.Signed,error){if digest,e:=s.Store.VoiceCanaryMembershipDigest(ctx,inputs.Intent.Channel,inputs.Intent.Accounts);e!=nil||digest!=inputs.Intent.MembershipSHA256{return voicepermitreview.Signed{},errVoiceUnavailable};return collect(ctx)}
 }
 sampleCtx,stop:=context.WithTimeout(startup,2*time.Second);receipt,e:=inputs.Collect(sampleCtx);stale:=sampleCtx.Err()!=nil;stop();if e!=nil||stale{return errVoiceUnavailable}
 var observation voicepermitreview.Observation
 if !voicepermitreview.VerifyCanonical(voicepermitreview.ObserverDomain,inputs.Observer,receipt,&observation){return errVoiceUnavailable}
 if _,ok:=voicepermitreview.ObserverDeadline(observation,inputs.PermitID,nonce,inputs.Intent,s.now());!ok{return errVoiceUnavailable}
 // Startup retains its ephemeral private runtime key. A trusted provider
 // only receives the public key and exact process nonce; it cannot ask the
 // caller to reuse a signed old claim. Sign and verify one claim on this
 // process, no retry after an unknown claim result.
 poll,e:=voicepermitreview.NewPollNonce();if e!=nil{return errVoiceUnavailable}
 request:=voicepermitreview.ClaimRequest{Permit:inputs.PermitID,InstanceNonceSHA256:nonce,PollNonce:poll,IssuedUnix:s.now().Unix(),Observation:receipt}
 signed,ok:=voicepermitreview.Sign(voicepermitreview.ClaimRequestDomain,runtime,request);if !ok{return errVoiceUnavailable}
 claimCtx,stopClaim:=context.WithTimeout(startup,2*time.Second);claimResponse,e:=inputs.Claim(claimCtx,signed);unknown:=claimCtx.Err()!=nil;stopClaim();if e!=nil||unknown{return errVoiceUnavailable}
 claimSigned,claim,ok:=voicepermitreview.VerifyClaimResponse(claimResponse,signed,request,inputs.Authority,s.now());if !ok||claim.Intent!=inputs.Intent{return errVoiceUnavailable}
 controller,watchdog,e:=newVoiceCanaryWatchdogReview(s.Store.Scope,inputs.ManifestSHA256,inputs.PermitID,nonce,claimSigned,runtime,inputs.Authority,inputs.Observer,inputs.Status,s.now,inputs.SFUKey,inputs.SFUSecret,s.AuthorizeVoice,media);if e!=nil{return errVoiceUnavailable}
 controller.SetModerationStore(s.Store)
 if !watchdog.step(startup,receipt)||startup.Err()!=nil||ctx.Err()!=nil{controller.closeCanaryReview();return errVoiceUnavailable}
 // Publish only the already verified live narrow gate; then keep polling
 // in the actual lifecycle. No optional social ring/events are available
 // for a canary controller, even if an old client requests them.
 s.Voice=controller;s.VoiceMedia=media
 go controller.Run(ctx)
 go watchdog.run(ctx,inputs.Collect)
 return nil
}

func(s Server) voiceCanaryOnly()bool{return s.Voice!=nil&&s.Voice.canary!=nil}
