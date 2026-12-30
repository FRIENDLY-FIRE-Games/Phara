package messenger

// Review-only composition of *specific* private mTLS authority client,
// owner-signed runtime registration and real signed observation collector.
// This helper does not register/install these missing authorities, does not
// read config/env or create production keys, and is not called by main.
import (
 "bytes"
 "context"
 "crypto/ed25519"
 "time"
 "phara/internal/platform"
 "phara/internal/voicepermitreview"
)

type VoicePrivateProviderReviewInputs struct {
 Spec voicepermitreview.PrivateAuthoritySpec
 Intent voicepermitreview.Intent
 PermitID string
 Authority,Observer ed25519.PublicKey
 Client *voicepermitreview.PrivateAuthorityClient
 // Future trusted registration must verify current owner approval and
 // actual reviewed mTLS deployment identity; no generic bearer/client key
 // body. Returns auth-signed exact immutable DB binding, never a claim.
 BindRuntime func(context.Context,VoiceCanaryStartupRequest)(voicepermitreview.Signed,error)
 // Must be actual independently authenticated router/external/DNS/runtime
 // collector for this exact instance. No synthetic/static/web fallback.
 Collect func(context.Context,VoiceCanaryStartupRequest,voicepermitreview.Intent)(voicepermitreview.Signed,error)
 SFUKey string
 SFUSecret []byte
}

func NewVoicePrivateProviderReview(in VoicePrivateProviderReviewInputs)(VoiceCanaryStartupProvider,error){
 if !in.Spec.Valid()||!platform.ValidID(in.PermitID)||in.Intent.Scope!=in.Spec.Scope||in.Intent.ManifestSHA256!=in.Spec.ManifestSHA256||len(in.Authority)!=ed25519.PublicKeySize||len(in.Observer)!=ed25519.PublicKeySize||bytes.Equal(in.Authority,in.Observer)||in.BindRuntime==nil||in.Collect==nil||!in.Client.MatchesSpec(in.Spec)||len(in.SFUKey)<8||len(in.SFUSecret)<32{return nil,errVoiceUnavailable}
 if _,ok:=voicepermitreview.IntentDigest(in.Intent);!ok{return nil,errVoiceUnavailable}
 // Keep exact immutable trusted config copy; callers cannot later replace
 // public key or SFU secret bytes. No provider default/fallback.
 in.Authority=append(ed25519.PublicKey(nil),in.Authority...);in.Observer=append(ed25519.PublicKey(nil),in.Observer...);in.SFUSecret=append([]byte(nil),in.SFUSecret...)
 return func(ctx context.Context,r VoiceCanaryStartupRequest)(VoiceCanaryStartupInputs,error){
  if r.Scope!=in.Spec.Scope||!voicepermitreview.ReviewHash(r.InstanceNonceSHA256)||!voicepermitreview.DistinctKeys(r.RuntimePublicKey,in.Authority,in.Observer){return VoiceCanaryStartupInputs{},errVoiceUnavailable}
  bound,e:=in.BindRuntime(ctx,r);if e!=nil||ctx.Err()!=nil{return VoiceCanaryStartupInputs{},errVoiceUnavailable}
  if _,ok:=voicepermitreview.VerifyPrivateRuntimeBinding(in.Authority,r.RuntimePublicKey,bound,in.Spec,in.Intent,in.PermitID,r.InstanceNonceSHA256,time.Now().UTC());!ok{return VoiceCanaryStartupInputs{},errVoiceUnavailable}
  return VoiceCanaryStartupInputs{ManifestSHA256:in.Spec.ManifestSHA256,PermitID:in.PermitID,Intent:in.Intent,Authority:in.Authority,Observer:in.Observer,Claim:in.Client.Claim,Status:in.Client.Status,Collect:func(ctx context.Context)(voicepermitreview.Signed,error){return in.Collect(ctx,r,in.Intent)},SFUOrigin:"http://livekit:7880",SFUKey:in.SFUKey,SFUSecret:in.SFUSecret},nil
 },nil
}
