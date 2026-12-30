package auth

// Separate owner-supervised direct real-app claim/status. Reuse the exact
// M069 immutable owner action, owner/session/epoch/revision lock and one-use
// CAS. The direct maintenance policy is committed in Intent.MaintenanceSHA256;
// distinct claim/observation/status domains do not accept strict WAN receipts.
// No ordinary handler/provider is registered by this file.
import (
 "bytes"
 "context"
 "crypto/ed25519"
 "encoding/hex"
 "time"
 "github.com/jackc/pgx/v5"
 "phara/internal/platform"
 "phara/internal/voicepermitreview"
)
func(s *Service) claimVoiceDirectReview(parent context.Context,id,nonce string,maintenance voicepermitreview.DirectMaintenance,receipt voicepermitreview.Signed,observer ed25519.PublicKey,signer ed25519.PrivateKey)(voicepermitreview.Signed,error){
 if !platform.ValidID(id)||!voicepermitreview.ReviewHash(nonce)||len(observer)!=ed25519.PublicKeySize||len(signer)!=ed25519.PrivateKeySize||bytes.Equal(observer,signer.Public().(ed25519.PublicKey)){return voicepermitreview.Signed{},errVoiceClaimReview};if _,ok:=voicepermitreview.DirectMaintenanceDigest(maintenance);!ok{return voicepermitreview.Signed{},errVoiceClaimReview}
 ctx,cancel:=context.WithTimeout(parent,freshOwnerWorkTimeout);defer cancel();var result voicepermitreview.Signed;terminal:=false
 e:=pgx.BeginFunc(ctx,s.db,func(tx pgx.Tx)error{
  p,a,e:=s.supervisedApprovedReview(ctx,tx,id);if e!=nil{return e};now:=s.now().UTC();if !voicepermitreview.DirectMaintenanceMatches(maintenance,p.intent)||now.Unix()<p.intent.StartUnix{return errVoiceClaimReview}
  var o voicepermitreview.DirectObservation;if !voicepermitreview.VerifyCanonical(voicepermitreview.DirectObservationDomain,observer,receipt,&o)||o.Policy!=voicepermitreview.SupervisedDirectPolicy||o.Permit!=id||o.Scope!=p.intent.Scope||o.ManifestSHA256!=p.intent.ManifestSHA256||o.MaintenanceSHA256!=p.intent.MaintenanceSHA256||o.InstanceNonceSHA256!=nonce{return errVoiceClaimReview}
  if _,ok:=voicepermitreview.DirectObservationDeadline(o,maintenance,id,nonce,p.intent,now);!ok{row,e:=tx.Exec(ctx,`UPDATE phara_draft_voice_canary_owner_actions SET state='revoked' WHERE permit_id=$1::uuid AND state='approved' AND intent_hash=$2`,id,p.digest);if e!=nil{return e};if row.RowsAffected()!=1{return errVoiceClaimReview};terminal=true;return nil}
  until:=now.Add(voicepermitreview.ClaimTTL);for _,d:=range []time.Time{a.expires,time.Unix(p.intent.EndUnix,0)}{if d.Before(until){until=d}};until=time.Unix(until.Unix(),0).UTC()
  // The initial observation is fresh, not a 60s reachability assertion.
  // Admission still needs separately fresh status <=10s throughout lease.
  claim:=voicepermitreview.DirectClaim{Policy:voicepermitreview.SupervisedDirectPolicy,Permit:id,Owner:a.id,OwnerEpoch:a.epoch,OwnerRevision:a.revision,Intent:p.intent,InstanceNonceSHA256:nonce,IntentSHA256:hex.EncodeToString(p.digest),ObserverSHA256:voicepermitreview.Digest(receipt.Payload),AdvertisedIPv4:maintenance.AdvertisedIPv4,ApprovedUnix:p.approved.Unix(),ClaimedUnix:now.Unix(),LeaseUntilUnix:until.Unix()}
  if !voicepermitreview.DirectClaimValid(claim,maintenance,id,nonce,now)||!s.now().UTC().Before(until){return errVoiceClaimReview};out,ok:=voicepermitreview.Sign(voicepermitreview.DirectClaimDomain,signer,claim);if !ok{return errVoiceClaimReview}
  row,e:=tx.Exec(ctx,`UPDATE phara_draft_voice_canary_owner_actions SET state='claimed',claim_nonce_sha256=$2,claimed_at=$3,claim_lease_until=$4,observer_sha256=$5 WHERE permit_id=$1::uuid AND state='approved' AND intent_hash=$6 AND claim_nonce_sha256 IS NULL`,id,nonce,now,until,claim.ObserverSHA256,p.digest);if e!=nil{return e};if row.RowsAffected()!=1{return errVoiceClaimReview};result=out;return nil
 });if e!=nil{return voicepermitreview.Signed{},e};if terminal{return voicepermitreview.Signed{},errVoiceClaimReview};return result,nil
}
func(s *Service) currentVoiceDirectClaimReview(parent context.Context,id,nonce string,m voicepermitreview.DirectMaintenance,claim,receipt voicepermitreview.Signed,authority,observer ed25519.PublicKey)(bool,error){
 if len(authority)!=ed25519.PublicKeySize||len(observer)!=ed25519.PublicKeySize||bytes.Equal(authority,observer){return false,errVoiceClaimReview};now:=s.now().UTC();p,ok:=voicepermitreview.VerifyDirectClaim(authority,claim,m,id,nonce,now);if !ok{return false,errVoiceClaimReview};var r voicepermitreview.DirectObservation;if !voicepermitreview.VerifyCanonical(voicepermitreview.DirectObservationDomain,observer,receipt,&r){return false,errVoiceClaimReview};if _,ok=voicepermitreview.DirectObservationDeadline(r,m,id,nonce,p.Intent,now);!ok{return false,errVoiceClaimReview}
 ctx,cancel:=context.WithTimeout(parent,freshOwnerWorkTimeout);defer cancel();current:=false;e:=pgx.BeginFunc(ctx,s.db,func(tx pgx.Tx)error{
  var owner int64;var session []byte;if e:=tx.QueryRow(ctx,`SELECT actor_id,session_hash FROM phara_draft_voice_canary_owner_actions WHERE permit_id=$1::uuid AND state='claimed' AND claim_nonce_sha256=$2`,id,nonce).Scan(&owner,&session);e!=nil{return e};a,e:=s.lockFreshOwnerIdentity(ctx,tx,owner,session,false);if e!=nil{return e};now=s.now().UTC();if a.authority.id!=p.Owner||a.authority.scope!=p.Intent.Scope||a.authority.epoch!=p.OwnerEpoch||a.authority.revision!=p.OwnerRevision||!now.Before(a.authority.expires)||!voicepermitreview.DirectClaimValid(p,m,id,nonce,now){return nil};if _,ok:=voicepermitreview.DirectObservationDeadline(r,m,id,nonce,p.Intent,now);!ok{return nil}
  var matches bool;e=tx.QueryRow(ctx,`SELECT actor_id=$3 AND session_hash=$4 AND session_epoch=$5 AND authority_revision=$6 AND server_scope=$7::uuid AND intent_hash=decode($8,'hex') AND observer_sha256=$9 AND claim_lease_until=$10 AND purpose=$11 AND approved_at IS NOT NULL AND claim_lease_until>$12 AND channel_id=$13::uuid AND account_a=$14 AND account_b=$15 AND manifest_sha256=$16 AND membership_sha256=$17 AND maintenance_sha256=$18 AND start_unix=$19 AND end_unix=$20 AND floor(EXTRACT(EPOCH FROM approved_at))=$21 AND floor(EXTRACT(EPOCH FROM claimed_at))=$22 FROM phara_draft_voice_canary_owner_actions WHERE permit_id=$1::uuid AND state='claimed' AND claim_nonce_sha256=$2 FOR SHARE`,id,nonce,p.Owner,a.authority.sessionDigest[:],p.OwnerEpoch,p.OwnerRevision,p.Intent.Scope,p.IntentSHA256,p.ObserverSHA256,time.Unix(p.LeaseUntilUnix,0).UTC(),voiceCanaryOwnerPurpose,now,p.Intent.Channel,p.Intent.Accounts[0],p.Intent.Accounts[1],p.Intent.ManifestSHA256,p.Intent.MembershipSHA256,p.Intent.MaintenanceSHA256,p.Intent.StartUnix,p.Intent.EndUnix,p.ApprovedUnix,p.ClaimedUnix).Scan(&matches);if e!=nil{return e};current=matches;return nil
 });if e!=nil{return false,e};return current,nil
}
func(s *Service) voiceDirectClaimTransportReview(ctx context.Context,signed voicepermitreview.Signed,runtime,observer ed25519.PublicKey,authority ed25519.PrivateKey,m voicepermitreview.DirectMaintenance)(voicepermitreview.Signed,error){
 if len(authority)!=ed25519.PrivateKeySize{return voicepermitreview.Signed{},errVoiceClaimReview};request,ok:=voicepermitreview.VerifyDirectClaimRequest(signed,runtime,authority.Public().(ed25519.PublicKey),observer,s.now().UTC());if !ok{return voicepermitreview.Signed{},errVoiceClaimReview};claim,e:=s.claimVoiceDirectReview(ctx,request.Permit,request.InstanceNonceSHA256,m,request.Observation,observer,authority);if e!=nil{return voicepermitreview.Signed{},e};out,ok:=voicepermitreview.Sign(voicepermitreview.DirectClaimResponseDomain,authority,voicepermitreview.ClaimResponse{PollNonce:request.PollNonce,RequestSHA256:voicepermitreview.Digest(signed.Payload),Claim:claim});if !ok{return voicepermitreview.Signed{},errVoiceClaimReview};return out,nil
}
func(s *Service) voiceDirectStatusTransportReview(ctx context.Context,signed voicepermitreview.Signed,runtime,observer ed25519.PublicKey,authority ed25519.PrivateKey,m voicepermitreview.DirectMaintenance)(voicepermitreview.Signed,error){
 if len(authority)!=ed25519.PrivateKeySize{return voicepermitreview.Signed{},errVoiceClaimReview};pub:=authority.Public().(ed25519.PublicKey);request,p,_,_,ok:=voicepermitreview.VerifyDirectStatusRequest(signed,runtime,pub,observer,m,s.now().UTC());if !ok{return voicepermitreview.Signed{},errVoiceClaimReview};current,e:=s.currentVoiceDirectClaimReview(ctx,request.Permit,request.InstanceNonceSHA256,m,request.Claim,request.Observation,pub,observer);now:=s.now().UTC();_,_,_,until,fresh:=voicepermitreview.VerifyDirectStatusRequest(signed,runtime,pub,observer,m,now);allowed:=current&&e==nil&&fresh;if !allowed{_,_=s.terminateVoiceCanaryReview(ctx,request.Permit,request.InstanceNonceSHA256,false)};out,ok:=voicepermitreview.Sign(voicepermitreview.DirectStatusResponseDomain,authority,voicepermitreview.DirectStatusFor(signed,request,p,now,until,allowed));if !ok{return voicepermitreview.Signed{},errVoiceClaimReview};return out,nil
}
