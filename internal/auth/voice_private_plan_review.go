package auth

import (
 "bytes"
 "context"
 "crypto/ed25519"
 "time"
 "github.com/jackc/pgx/v5"
 "phara/internal/platform"
 "phara/internal/voicepermitreview"
)

// Review-only trusted operational attestation seam. The implementation must
// independently verify the actual installed manifest/private network and
// current exact owner-schema ACL, fresh encrypted recovery+restore evidence
// and specifically approved maintenance receipt. No caller/ENV boolean, no
// browser approval or untrusted client can supply this function.
type PrivateVoiceOperationalProof func(context.Context,voicepermitreview.PrivateAuthoritySpec,voicepermitreview.Intent,string,string,string)error

type PrivateVoicePlanReviewInputs struct {
 Spec voicepermitreview.PrivateAuthoritySpec
 Permit string
 Intent voicepermitreview.Intent
 ExpectedSchemaSHA256,RecoverySHA256,ExpectedObserverSHA256 string
 Authority ed25519.PrivateKey
 Observer ed25519.PublicKey
 VerifyOperational PrivateVoiceOperationalProof
}

// Issue only the domain-separated installed plan after actual owner approval
// and real operational verification (outside DB locks). No observation,
// runtime binding or permission to activate is issued. None of the actual
// operational verifier, credentials or invocation is installed in main.
func(s *Service) issuePrivateVoicePlanReview(ctx context.Context,in PrivateVoicePlanReviewInputs)(voicepermitreview.Signed,error){
 if s==nil||s.db==nil||ctx.Err()!=nil||!in.Spec.Valid()||!platform.ValidID(in.Permit)||in.Intent.Scope!=in.Spec.Scope||in.Intent.ManifestSHA256!=in.Spec.ManifestSHA256||!voicepermitreview.ReviewHash(in.ExpectedSchemaSHA256)||!voicepermitreview.ReviewHash(in.RecoverySHA256)||!voicepermitreview.ReviewHash(in.ExpectedObserverSHA256)||len(in.Authority)!=ed25519.PrivateKeySize||len(in.Observer)!=ed25519.PublicKeySize||in.VerifyOperational==nil{return voicepermitreview.Signed{},errVoiceClaimReview}
 if _,ok:=voicepermitreview.IntentDigest(in.Intent);!ok{return voicepermitreview.Signed{},errVoiceClaimReview};authority:=append(ed25519.PrivateKey(nil),in.Authority...);defer clear(authority);pub:=authority.Public().(ed25519.PublicKey);observer:=append(ed25519.PublicKey(nil),in.Observer...);if bytes.Equal(pub,observer){return voicepermitreview.Signed{},errVoiceClaimReview}
 check,stop:=context.WithTimeout(ctx,freshOwnerWorkTimeout);if e:=in.VerifyOperational(check,in.Spec,in.Intent,in.ExpectedSchemaSHA256,in.RecoverySHA256,in.ExpectedObserverSHA256);e!=nil||check.Err()!=nil{stop();return voicepermitreview.Signed{},errVoiceClaimReview};stop()
 work,cancel:=context.WithTimeout(ctx,freshOwnerWorkTimeout);defer cancel();var result voicepermitreview.Signed
 e:=pgx.BeginFunc(work,s.db,func(tx pgx.Tx)error{
  p,a,e:=s.supervisedApprovedReview(work,tx,in.Permit);if e!=nil||p.intent!=in.Intent{return errVoiceClaimReview};now:=s.now().UTC();until:=time.Unix(p.intent.EndUnix,0);if a.expires.Before(until){until=a.expires};if now.Unix()<p.intent.StartUnix||!now.Before(until)||until.Unix()-now.Unix()>3600{return errVoiceClaimReview}
  var bound bool;e=tx.QueryRow(work,"SELECT EXISTS(SELECT 1 FROM phara_draft_voice_runtime_bindings WHERE permit_id=$1::uuid)",in.Permit).Scan(&bound);if e!=nil||bound{return errVoiceClaimReview}
  plan:=voicepermitreview.PrivateInstalledPlan{Spec:in.Spec,Permit:in.Permit,Intent:p.intent,AuthorityKeySHA256:voicepermitreview.Digest(pub),ObserverKeySHA256:voicepermitreview.Digest(observer),ObserverExpectedSHA256:in.ExpectedObserverSHA256,SchemaManifestSHA256:in.ExpectedSchemaSHA256,RecoverySHA256:in.RecoverySHA256,IssuedUnix:now.Unix(),ExpiresUnix:until.Unix()}
  signed,ok:=voicepermitreview.Sign(voicepermitreview.PrivatePlanDomain,authority,plan);if !ok{return errVoiceClaimReview};result=signed;return nil
 });if e!=nil{return voicepermitreview.Signed{},e};return result,nil
}
