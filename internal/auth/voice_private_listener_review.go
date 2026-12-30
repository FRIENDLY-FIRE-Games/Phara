package auth

import (
 "bytes"
 "context"
 "crypto/ed25519"
 "crypto/tls"
 "crypto/x509"
 "net"
 "net/http"
 "time"
 "github.com/jackc/pgx/v5"
 "phara/internal/voicepermitreview"
)

// Collector must independently acquire current router, outside source, two
// resolver, actual node/listener and revocation readiness facts and return
// them signed under the separate installed observer key. No actual collector
// is installed yet. Auth never signs on its behalf.
type PrivateVoiceObservationCollector func(context.Context,voicepermitreview.PrivateInstalledPlan,string)(voicepermitreview.Signed,error)

type PrivateVoiceAuthorityReviewInputs struct {
 Plan,Readiness voicepermitreview.Signed
 ExpectedScope,ExpectedSchemaSHA256 string
 Authority ed25519.PrivateKey
 Observer ed25519.PublicKey
 Roots *x509.CertPool
 Certificate tls.Certificate
 Collect PrivateVoiceObservationCollector
 // Actual schema verifier must validate exact proposed/approved owner migration
 // and ACL fingerprint, not just presence of three tables or a numeric MAX.
 CheckSchema func(context.Context,string)error
}

// BuildPrivateVoiceAuthorityReview constructs only a dedicated private
// listener after the approved scope/schema/recovery/observer prereqs. It does
// not listen; callers must separately opt in to starting the returned server.
// Never reuse the ordinary app mux or bind a public/host-mapped address.
func(s *Service) BuildPrivateVoiceAuthorityReview(ctx context.Context,in PrivateVoiceAuthorityReviewInputs)(*http.Server,error){
 if s==nil||s.db==nil||ctx.Err()!=nil||in.Collect==nil||in.CheckSchema==nil||len(in.Authority)!=ed25519.PrivateKeySize{return nil,errVoiceClaimReview}
 authority:=append(ed25519.PrivateKey(nil),in.Authority...);observer:=append(ed25519.PublicKey(nil),in.Observer...);pub:=authority.Public().(ed25519.PublicKey)
 plan,ok:=voicepermitreview.VerifyPrivateStartupPlan(pub,observer,in.Plan,in.Readiness,in.ExpectedScope,in.ExpectedSchemaSHA256,s.now().UTC());if !ok{return nil,errVoiceClaimReview}
 config,e:=voicepermitreview.PrivateAuthorityServerTLS(plan.Spec,in.Roots,in.Certificate);if e!=nil{return nil,errVoiceClaimReview}
 check,cancel:=context.WithTimeout(ctx,freshOwnerWorkTimeout);defer cancel()
 if e=in.CheckSchema(check,plan.SchemaManifestSHA256);e!=nil||check.Err()!=nil{return nil,errVoiceClaimReview}
 // Real durable owner permit must already be approved for this exact intent;
 // no route can manufacture a permit from mounted values. No binding exists.
 e=pgx.BeginFunc(check,s.db,func(tx pgx.Tx)error{p,_,e:=s.supervisedApprovedReview(check,tx,plan.Permit);if e!=nil||p.intent!=plan.Intent{return errVoiceClaimReview};var exists bool;e=tx.QueryRow(check,"SELECT EXISTS(SELECT 1 FROM phara_draft_voice_runtime_bindings WHERE permit_id=$1::uuid)",plan.Permit).Scan(&exists);if e!=nil||exists{return errVoiceClaimReview};return nil});if e!=nil{return nil,errVoiceClaimReview}
 exchange:=func(status bool)voicepermitreview.Exchange{return func(ctx context.Context,signed voicepermitreview.Signed)(voicepermitreview.Signed,error){
  id,_,ok:=voicepermitreview.PrivateBindingSelector(signed,status);if !ok||id!=plan.Permit||s.now().Unix()>=plan.ExpiresUnix{return voicepermitreview.Signed{},errVoiceClaimReview}
  runtime,e:=s.privateVoiceRuntimeKeyReview(ctx,plan.Spec,signed,status);if e!=nil||!voicepermitreview.DistinctKeys(runtime,observer,pub){return voicepermitreview.Signed{},errVoiceClaimReview}
  if status{return s.voiceCanaryStatusTransportReview(ctx,signed,runtime,observer,authority)};return s.voiceCanaryClaimTransportReview(ctx,signed,runtime,observer,authority)
 }}
 register:=func(ctx context.Context,signed voicepermitreview.Signed)(voicepermitreview.Signed,error){
  r,ok:=voicepermitreview.VerifyPrivateRegistration(signed,plan.Spec,plan.Permit,s.now().UTC(),true);if !ok||s.now().Unix()>=plan.ExpiresUnix{return voicepermitreview.Signed{},errVoiceClaimReview}
  return s.bindVoicePrivateRuntimeExactReview(ctx,plan.Spec,plan.Permit,r.InstanceNonceSHA256,ed25519.PublicKey(r.RuntimePublicKey),observer,authority,&plan.Intent)
 }
 collect:=func(ctx context.Context,signed voicepermitreview.Signed)(voicepermitreview.Signed,error){
  r,ok:=voicepermitreview.VerifyPrivateRegistration(signed,plan.Spec,plan.Permit,s.now().UTC(),false);if !ok||s.now().Unix()>=plan.ExpiresUnix{return voicepermitreview.Signed{},errVoiceClaimReview}
  runtime,e:=s.privateVoiceRuntimeIdentityReview(ctx,plan.Spec,plan.Permit,r.InstanceNonceSHA256);if e!=nil||!bytes.Equal(runtime,r.RuntimePublicKey)||!voicepermitreview.DistinctKeys(runtime,observer,pub){return voicepermitreview.Signed{},errVoiceClaimReview}
  out,e:=in.Collect(ctx,plan,r.InstanceNonceSHA256);if e!=nil||ctx.Err()!=nil{return voicepermitreview.Signed{},errVoiceClaimReview}
  var observed voicepermitreview.Observation;if !voicepermitreview.VerifyCanonical(voicepermitreview.ObserverDomain,observer,out,&observed){return voicepermitreview.Signed{},errVoiceClaimReview};if _,ok:=voicepermitreview.ObserverDeadline(observed,plan.Permit,r.InstanceNonceSHA256,plan.Intent,s.now().UTC());!ok{return voicepermitreview.Signed{},errVoiceClaimReview};return out,nil
 }
 handler,e:=voicepermitreview.PrivateAuthorityExtendedHandler(plan.Spec,exchange(false),exchange(true),register,collect);if e!=nil{return nil,errVoiceClaimReview}
 return &http.Server{Addr:net.JoinHostPort(plan.Spec.AuthorityIPv4,voicepermitreview.PrivateAuthorityPort),Handler:handler,TLSConfig:config,ReadHeaderTimeout:2*time.Second,ReadTimeout:3*time.Second,WriteTimeout:3*time.Second,IdleTimeout:2*time.Second,MaxHeaderBytes:4096},nil
}
