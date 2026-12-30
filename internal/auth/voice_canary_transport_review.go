package auth

// Review-only private wire adapters. No route registration, actual TLS/key
// provisioning, runtime config, event or provider. Call only in fixtures.
import (
 "context"
 "crypto/ed25519"
 "phara/internal/voicepermitreview"
)

func (s *Service) voiceCanaryClaimTransportReview(ctx context.Context,signed voicepermitreview.Signed,runtime,observer ed25519.PublicKey,authority ed25519.PrivateKey)(voicepermitreview.Signed,error){
 if len(authority)!=ed25519.PrivateKeySize{return voicepermitreview.Signed{},errVoiceClaimReview}
 public:=authority.Public().(ed25519.PublicKey)
 request,ok:=voicepermitreview.VerifyClaimRequest(signed,runtime,public,observer,s.now().UTC());if !ok{return voicepermitreview.Signed{},errVoiceClaimReview}
 // The actual auth-owned transaction owns claim, no precommit data leaves.
 claim,e:=s.claimVoiceCanaryReview(ctx,request.Permit,request.InstanceNonceSHA256,request.Observation,observer,authority);if e!=nil{return voicepermitreview.Signed{},e}
 out,ok:=voicepermitreview.Sign(voicepermitreview.ClaimResponseDomain,authority,voicepermitreview.ClaimResponse{PollNonce:request.PollNonce,RequestSHA256:voicepermitreview.Digest(signed.Payload),Claim:claim});if !ok{return voicepermitreview.Signed{},errVoiceClaimReview};return out,nil
}

func (s *Service) voiceCanaryStatusTransportReview(ctx context.Context,signed voicepermitreview.Signed,runtime,observer ed25519.PublicKey,authority ed25519.PrivateKey)(voicepermitreview.Signed,error){
 if len(authority)!=ed25519.PrivateKeySize{return voicepermitreview.Signed{},errVoiceClaimReview}
 public:=authority.Public().(ed25519.PublicKey)
 request,p,_,_,ok:=voicepermitreview.VerifyStatusRequest(signed,runtime,public,observer,s.now().UTC());if !ok{return voicepermitreview.Signed{},errVoiceClaimReview}
 current,e:=s.currentVoiceCanaryClaimReview(ctx,request.Permit,request.InstanceNonceSHA256,request.Claim,request.Observation,public,observer)
 // Repeat freshness after the DB query; no positive result can escape a
 // timed-out status, revoked/unknown DB result or expired observation/claim.
 now:=s.now().UTC()
 _,_,_,until,fresh:=voicepermitreview.VerifyStatusRequest(signed,runtime,public,observer,now)
 out,ok:=voicepermitreview.Sign(voicepermitreview.StatusResponseDomain,authority,voicepermitreview.StatusFor(signed,request,p,now,until,current&&e==nil&&fresh));if !ok{return voicepermitreview.Signed{},errVoiceClaimReview};return out,nil
}
