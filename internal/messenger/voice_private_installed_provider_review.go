package messenger

import (
 "context"
 "crypto/ed25519"
 "crypto/tls"
 "crypto/x509"
 "time"
 "phara/internal/voicepermitreview"
)

type VoicePrivateInstalledReviewInputs struct {
 Plan,Readiness voicepermitreview.Signed
 ExpectedScope,ExpectedSchemaSHA256 string
 Authority,Observer ed25519.PublicKey
 Roots *x509.CertPool
 Certificate tls.Certificate
 SFUKey string
 SFUSecret []byte
}

// Construct exact installed provider locally, before any private network
// call. Only separately verified installed credentials/plan and independent
// readiness may enter. No env-only grant, default, legacy mode or static
// observation. The binding is deferred until current real room ACL check.
func NewVoicePrivateInstalledProviderReview(in VoicePrivateInstalledReviewInputs)(VoiceCanaryStartupProvider,error){
 if len(in.SFUKey)<8||len(in.SFUSecret)<32{return nil,errVoiceUnavailable}
 in.Authority=append(ed25519.PublicKey(nil),in.Authority...);in.Observer=append(ed25519.PublicKey(nil),in.Observer...);in.SFUSecret=append([]byte(nil),in.SFUSecret...)
 plan,ok:=voicepermitreview.VerifyPrivateStartupPlan(in.Authority,in.Observer,in.Plan,in.Readiness,in.ExpectedScope,in.ExpectedSchemaSHA256,time.Now().UTC());if !ok{return nil,errVoiceUnavailable}
 client,e:=voicepermitreview.NewPrivateAuthorityClient(plan.Spec,in.Roots,in.Certificate);if e!=nil{return nil,errVoiceUnavailable}
 return func(ctx context.Context,r VoiceCanaryStartupRequest)(VoiceCanaryStartupInputs,error){
  if r.Scope!=plan.Spec.Scope||r.ProvePrivateRegistration==nil||!voicepermitreview.ReviewHash(r.InstanceNonceSHA256)||!voicepermitreview.DistinctKeys(r.RuntimePublicKey,in.Authority,in.Observer){return VoiceCanaryStartupInputs{},errVoiceUnavailable}
  var proof voicepermitreview.Signed;bound:=false
  bind:=func(ctx context.Context)error{
   if bound||ctx.Err()!=nil{return errVoiceUnavailable}
   if _,ok:=voicepermitreview.VerifyPrivateStartupPlan(in.Authority,in.Observer,in.Plan,in.Readiness,in.ExpectedScope,in.ExpectedSchemaSHA256,time.Now().UTC());!ok{return errVoiceUnavailable}
   signed,ok:=r.ProvePrivateRegistration(plan.Permit,plan.Spec.ManifestSHA256);if !ok{return errVoiceUnavailable}
   registration,ok:=voicepermitreview.VerifyPrivateRegistration(signed,plan.Spec,plan.Permit,time.Now().UTC(),true);if !ok||registration.InstanceNonceSHA256!=r.InstanceNonceSHA256||voicepermitreview.Digest(registration.RuntimePublicKey)!=voicepermitreview.Digest(r.RuntimePublicKey){return errVoiceUnavailable}
   receipt,e:=client.Register(ctx,signed);if e!=nil||ctx.Err()!=nil{return errVoiceUnavailable}
   if _,ok=voicepermitreview.VerifyPrivateRuntimeBinding(in.Authority,r.RuntimePublicKey,receipt,plan.Spec,plan.Intent,plan.Permit,r.InstanceNonceSHA256,time.Now().UTC());!ok{return errVoiceUnavailable};proof=signed;bound=true;return nil
  }
  collect:=func(ctx context.Context)(voicepermitreview.Signed,error){if !bound||ctx.Err()!=nil{return voicepermitreview.Signed{},errVoiceUnavailable};signed,e:=client.Observation(ctx,proof);if e!=nil{return voicepermitreview.Signed{},errVoiceUnavailable};var sample voicepermitreview.Observation;if !voicepermitreview.VerifyCanonical(voicepermitreview.ObserverDomain,in.Observer,signed,&sample){return voicepermitreview.Signed{},errVoiceUnavailable};if _,ok:=voicepermitreview.ObserverDeadline(sample,plan.Permit,r.InstanceNonceSHA256,plan.Intent,time.Now().UTC());!ok{return voicepermitreview.Signed{},errVoiceUnavailable};return signed,nil}
  return VoiceCanaryStartupInputs{ManifestSHA256:plan.Spec.ManifestSHA256,PermitID:plan.Permit,Intent:plan.Intent,Authority:in.Authority,Observer:in.Observer,Claim:client.Claim,Status:client.Status,Collect:collect,BindPrivate:bind,SFUOrigin:"http://livekit:7880",SFUKey:in.SFUKey,SFUSecret:in.SFUSecret},nil
 },nil
}
