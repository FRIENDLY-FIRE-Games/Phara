package auth

import (
 "bytes"
 "context"
 "crypto/ed25519"
 "phara/internal/voicepermitreview"
)

// Review-only typed owner maintenance preparation. Real current owner session
// and future password/TOTP approval are still handled by existing fresh-owner
// binder. The membership signer and operational proof must come from trusted
// separately reviewed private installation; no HTTP/user/env route exists.
type PrivateVoiceMaintenanceReviewInputs struct {
 Intent voicepermitreview.Intent
 Spec voicepermitreview.PrivateAuthoritySpec
 Membership voicepermitreview.Signed
 MembershipKey,AuthorityKey,ObserverKey ed25519.PublicKey
 ExpectedSchemaSHA256,RecoverySHA256,ExpectedObserverSHA256 string
 VerifyOperational PrivateVoiceOperationalProof
}

func(s *Service) preparePrivateVoiceMaintenanceReview(ctx context.Context,actor int64,sessionHash []byte,in PrivateVoiceMaintenanceReviewInputs)(voiceOwnerPreparedReview,error){
 if s==nil||s.db==nil||actor<=0||len(sessionHash)!=32||ctx.Err()!=nil||!in.Spec.Valid()||in.Intent.Scope!=in.Spec.Scope||in.Intent.ManifestSHA256!=in.Spec.ManifestSHA256||len(in.MembershipKey)!=ed25519.PublicKeySize||len(in.AuthorityKey)!=ed25519.PublicKeySize||len(in.ObserverKey)!=ed25519.PublicKeySize||bytes.Equal(in.MembershipKey,in.AuthorityKey)||bytes.Equal(in.MembershipKey,in.ObserverKey)||bytes.Equal(in.AuthorityKey,in.ObserverKey)||!voicepermitreview.ReviewHash(in.ExpectedSchemaSHA256)||!voicepermitreview.ReviewHash(in.RecoverySHA256)||!voicepermitreview.ReviewHash(in.ExpectedObserverSHA256)||in.VerifyOperational==nil{return voiceOwnerPreparedReview{},errFreshOwnerBinding}
 if !voicepermitreview.VerifyPrivateMembershipReceipt(in.MembershipKey,in.Membership,in.Intent,s.now().UTC()){return voiceOwnerPreparedReview{},errFreshOwnerBinding}
 // Actual fixed operational verifier runs outside transaction/locks. Recheck
 // current receipt afterwards; existing owner preparation locks owner/scope.
 check,cancel:=context.WithTimeout(ctx,freshOwnerWorkTimeout);defer cancel()
 if e:=in.VerifyOperational(check,in.Spec,in.Intent,in.ExpectedSchemaSHA256,in.RecoverySHA256,in.ExpectedObserverSHA256);e!=nil||check.Err()!=nil||!voicepermitreview.VerifyPrivateMembershipReceipt(in.MembershipKey,in.Membership,in.Intent,s.now().UTC()){return voiceOwnerPreparedReview{},errFreshOwnerBinding}
 return s.prepareVoiceCanaryOwnerReview(ctx,actor,sessionHash,in.Intent)
}
