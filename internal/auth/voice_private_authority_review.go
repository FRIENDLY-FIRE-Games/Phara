package auth

// Review-only auth-owned private authority binding and handler. No ordinary
// routes/listener, real device/provider/key registration or migration. The
// future owner-controlled readiness/registration process must authenticate
// exact mTLS peer/manifest/maintenance before calling the internal binder.
import (
 "context"
 "crypto/ed25519"
 "encoding/hex"
 "net/http"
 "time"
 "github.com/jackc/pgx/v5"
 "phara/internal/platform"
 "phara/internal/voicepermitreview"
)

// One immutable permitted process public key/nonce per exact current approved
// owner permit. Signed binding receipt leaves only after outer commit; it is
// NOT an observer or a claim. No automatic rebind after restart/expiry.
func(s *Service) bindVoicePrivateRuntimeReview(parent context.Context,spec voicepermitreview.PrivateAuthoritySpec,id,nonce string,runtime,observer ed25519.PublicKey,authority ed25519.PrivateKey)(voicepermitreview.Signed,error){return s.bindVoicePrivateRuntimeExactReview(parent,spec,id,nonce,runtime,observer,authority,nil)}
func(s *Service) bindVoicePrivateRuntimeExactReview(parent context.Context,spec voicepermitreview.PrivateAuthoritySpec,id,nonce string,runtime,observer ed25519.PublicKey,authority ed25519.PrivateKey,expected *voicepermitreview.Intent)(voicepermitreview.Signed,error){
 if !spec.Valid()||!platform.ValidID(id)||!voicepermitreview.ReviewHash(nonce)||len(authority)!=ed25519.PrivateKeySize||!voicepermitreview.DistinctKeys(runtime,observer,authority.Public().(ed25519.PublicKey)){return voicepermitreview.Signed{},errVoiceClaimReview}
 ctx,cancel:=context.WithTimeout(parent,freshOwnerWorkTimeout);defer cancel();var signed voicepermitreview.Signed
 e:=pgx.BeginFunc(ctx,s.db,func(tx pgx.Tx)error{
  p,a,e:=s.supervisedApprovedReview(ctx,tx,id);if e!=nil{return e};now:=s.now().UTC()
  if p.intent.Scope!=spec.Scope||p.intent.ManifestSHA256!=spec.ManifestSHA256||(expected!=nil&&p.intent!=*expected){return errVoiceClaimReview}
  // Use same exact upper bound as the owner claim. A future longer start
  // window must defer binding until <=1h, not create a long-lived identity.
  until:=time.Unix(p.intent.EndUnix,0);if a.expires.Before(until){until=a.expires};if !now.Before(until)||until.Unix()-now.Unix()>3600{return errVoiceClaimReview}
  receipt:=voicepermitreview.PrivateRuntimeBinding{Permit:id,Scope:spec.Scope,IntentSHA256:hex.EncodeToString(p.digest),ManifestSHA256:spec.ManifestSHA256,InstanceNonceSHA256:nonce,RuntimeKeySHA256:voicepermitreview.Digest(runtime),AuthorityIPv4:spec.AuthorityIPv4,RuntimeIPv4:spec.RuntimeIPv4,AuthorityCertSHA256:spec.AuthorityCertSHA256,RuntimeCertSHA256:spec.RuntimeCertSHA256,IssuedUnix:now.Unix(),ExpiresUnix:until.Unix()}
  out,ok:=voicepermitreview.Sign(voicepermitreview.PrivateRuntimeBindingDomain,authority,receipt);if !ok{return errVoiceClaimReview};if _,ok=voicepermitreview.VerifyPrivateRuntimeBinding(authority.Public().(ed25519.PublicKey),runtime,out,spec,p.intent,id,nonce,now);!ok{return errVoiceClaimReview}
  row,e:=tx.Exec(ctx,`INSERT INTO phara_draft_voice_runtime_bindings(permit_id,server_scope,intent_sha256,manifest_sha256,instance_nonce_sha256,runtime_public_key,runtime_key_sha256,authority_ipv4,runtime_ipv4,authority_cert_sha256,runtime_cert_sha256,issued_unix,expires_unix) VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,$7,$8::inet,$9::inet,$10,$11,$12,$13) ON CONFLICT DO NOTHING`,id,spec.Scope,receipt.IntentSHA256,receipt.ManifestSHA256,nonce,[]byte(runtime),receipt.RuntimeKeySHA256,spec.AuthorityIPv4,spec.RuntimeIPv4,spec.AuthorityCertSHA256,spec.RuntimeCertSHA256,receipt.IssuedUnix,receipt.ExpiresUnix);if e!=nil{return e};if row.RowsAffected()!=1{return errVoiceClaimReview};signed=out;return nil
 });if e!=nil{return voicepermitreview.Signed{},e};return signed,nil
}

// Lookup uses untrusted selector only for a bounded exact query; actual
// runtime Ed25519 signature is verified by the existing claim/status adapter.
// A request cannot choose the public key. Terminal parent denies access.
func(s *Service) privateVoiceRuntimeKeyReview(parent context.Context,spec voicepermitreview.PrivateAuthoritySpec,signed voicepermitreview.Signed,status bool)(ed25519.PublicKey,error){
 if !spec.Valid(){return nil,errVoiceClaimReview};id,nonce,ok:=voicepermitreview.PrivateBindingSelector(signed,status);if !ok{return nil,errVoiceClaimReview};return s.privateVoiceRuntimeIdentityReview(parent,spec,id,nonce)
}
func(s *Service) privateVoiceRuntimeIdentityReview(parent context.Context,spec voicepermitreview.PrivateAuthoritySpec,id,nonce string)(ed25519.PublicKey,error){
 if !spec.Valid()||!platform.ValidID(id)||!voicepermitreview.ReviewHash(nonce){return nil,errVoiceClaimReview}
 ctx,cancel:=context.WithTimeout(parent,freshOwnerWorkTimeout);defer cancel();var runtime []byte;var digest string
 e:=s.db.QueryRow(ctx,`SELECT b.runtime_public_key,b.runtime_key_sha256 FROM phara_draft_voice_runtime_bindings b JOIN phara_draft_voice_canary_owner_actions p ON p.permit_id=b.permit_id WHERE b.permit_id=$1::uuid AND b.instance_nonce_sha256=$2 AND b.server_scope=$3::uuid AND b.manifest_sha256=$4 AND b.authority_ipv4=$5::inet AND b.runtime_ipv4=$6::inet AND b.authority_cert_sha256=$7 AND b.runtime_cert_sha256=$8 AND b.issued_unix<=$9 AND b.expires_unix>$9 AND p.server_scope=b.server_scope AND p.manifest_sha256=b.manifest_sha256 AND encode(p.intent_hash,'hex')=b.intent_sha256 AND p.state IN ('approved','claimed') AND (p.state='approved' OR p.claim_nonce_sha256=b.instance_nonce_sha256)`,id,nonce,spec.Scope,spec.ManifestSHA256,spec.AuthorityIPv4,spec.RuntimeIPv4,spec.AuthorityCertSHA256,spec.RuntimeCertSHA256,s.now().UTC().Unix()).Scan(&runtime,&digest)
 if e!=nil||len(runtime)!=ed25519.PublicKeySize||voicepermitreview.Digest(runtime)!=digest{return nil,errVoiceClaimReview};return ed25519.PublicKey(runtime),nil
}

// Dedicated private listener handler only. Transport verifies mTLS leaf/SAN
// and exact private socket peer; actual adapter verifies existing signed
// request, durable current owner/instance and independently signed observer.
// No ordinary mux registration and no generic platform service bearer.
func(s *Service) privateVoiceAuthorityHandlerReview(spec voicepermitreview.PrivateAuthoritySpec,observer ed25519.PublicKey,authority ed25519.PrivateKey)(http.Handler,error){
 if s==nil||s.db==nil||!spec.Valid()||len(observer)!=ed25519.PublicKeySize||len(authority)!=ed25519.PrivateKeySize{return nil,errVoiceClaimReview}
 pub:=authority.Public().(ed25519.PublicKey)
 exchange:=func(status bool)voicepermitreview.Exchange{return func(ctx context.Context,signed voicepermitreview.Signed)(voicepermitreview.Signed,error){runtime,e:=s.privateVoiceRuntimeKeyReview(ctx,spec,signed,status);if e!=nil||!voicepermitreview.DistinctKeys(runtime,observer,pub){return voicepermitreview.Signed{},errVoiceClaimReview};if status{return s.voiceCanaryStatusTransportReview(ctx,signed,runtime,observer,authority)};return s.voiceCanaryClaimTransportReview(ctx,signed,runtime,observer,authority)}}
 return voicepermitreview.PrivateAuthorityHandler(spec,exchange(false),exchange(true))
}
