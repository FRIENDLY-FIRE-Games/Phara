package auth

// Review-only auth-owned supervised device diagnostic. No production route,
// migration registration, device enrollment/key provisioning or WAN observer.
// Completes a one-use measurement receipt only; it cannot claim voice or sign
// an Observation. Existing current owner/observer guard stays mandatory.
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

// Expected values may come only from a separately reviewed server-owned
// manifest/current readiness record. These are comparison targets, not proof
// of current WAN or runtime actual state. No browser/env/static authority.
type voiceSupervisedExpectedTarget struct {
 IPv4,SiteCertSHA256,TURNCertSHA256,ListenerManifestSHA256 string
}

// Acquire current auth scope/owner/session locks first, then the exact
// immutable approved action row. Both issue and consume recheck real owner
// session epoch/M065 revision and canonical approved intent. No network I/O.
func(s *Service) supervisedApprovedReview(ctx context.Context,tx pgx.Tx,id string)(voiceClaimReviewRow,freshOwnerAuthority,error){
 var p voiceClaimReviewRow;var owner int64;var session []byte
 if e:=tx.QueryRow(ctx,`SELECT actor_id,session_hash FROM phara_draft_voice_canary_owner_actions WHERE permit_id=$1::uuid AND state='approved'`,id).Scan(&owner,&session);e!=nil{return p,freshOwnerAuthority{},e}
 a,e:=s.lockFreshOwnerIdentity(ctx,tx,owner,session,false);if e!=nil{return p,freshOwnerAuthority{},e}
 e=tx.QueryRow(ctx,`SELECT permit_id::text,purpose,state,actor_id,session_epoch,authority_revision,session_hash,intent_hash,issued_at,expires_at,server_scope::text,channel_id::text,account_a,account_b,manifest_sha256,membership_sha256,maintenance_sha256,start_unix,end_unix,approved_at FROM phara_draft_voice_canary_owner_actions WHERE permit_id=$1::uuid AND state='approved' FOR UPDATE`,id).Scan(&p.id,&p.purpose,&p.state,&p.actor,&p.epoch,&p.revision,&p.session,&p.digest,&p.issued,&p.deadline,&p.intent.Scope,&p.intent.Channel,&p.intent.Accounts[0],&p.intent.Accounts[1],&p.intent.ManifestSHA256,&p.intent.MembershipSHA256,&p.intent.MaintenanceSHA256,&p.intent.StartUnix,&p.intent.EndUnix,&p.approved);if e!=nil{return p,freshOwnerAuthority{},e}
 d,ok:=voiceCanaryOwnerDigest(p.intent);now:=s.now().UTC();v:=a.authority
 if !ok||p.id!=id||p.state!="approved"||p.purpose!=voiceCanaryOwnerPurpose||p.actor!=v.id||p.epoch!=v.epoch||p.revision!=v.revision||p.intent.Scope!=v.scope||!bytes.Equal(p.session,v.sessionDigest[:])||!bytes.Equal(p.digest,d[:])||p.approved.IsZero()||p.approved.Before(p.issued)||!p.approved.Before(p.deadline)||p.approved.After(now)||p.approved.After(time.Unix(p.intent.StartUnix,0))||!p.deadline.After(p.issued)||p.deadline.Sub(p.issued)>freshOwnerActionTTL||!now.Before(v.expires)||now.Unix()>=p.intent.EndUnix{return voiceClaimReviewRow{},freshOwnerAuthority{},errVoiceClaimReview}
 return p,v,nil
}

// One diagnostic challenge per fresh-approved permit. It binds exact device
// identity and expected manifest/endpoint hashes; release signature only
// after committed insertion. Real enrolled device identity and current local
// target readiness are separate prerequisites, not created here.
func(s *Service) prepareSupervisedDeviceReview(parent context.Context,id,instance string,target voiceSupervisedExpectedTarget,device ed25519.PublicKey,authority ed25519.PrivateKey)(voicepermitreview.Signed,error){
 if !platform.ValidID(id)||!voicepermitreview.ReviewHash(instance)||len(device)!=ed25519.PublicKeySize||len(authority)!=ed25519.PrivateKeySize||bytes.Equal(device,authority.Public().(ed25519.PublicKey)){return voicepermitreview.Signed{},errVoiceClaimReview}
 ctx,cancel:=context.WithTimeout(parent,freshOwnerWorkTimeout);defer cancel();var signed voicepermitreview.Signed
 e:=pgx.BeginFunc(ctx,s.db,func(tx pgx.Tx)error{
  p,a,e:=s.supervisedApprovedReview(ctx,tx,id);if e!=nil{return e};now:=s.now().UTC();until:=now.Add(voicepermitreview.SupervisedTTL);for _,d:=range []time.Time{a.expires,time.Unix(p.intent.EndUnix,0)}{if d.Before(until){until=d}}
  nonce,e:=voicepermitreview.NewPollNonce();if e!=nil{return e}
  c:=voicepermitreview.SupervisedChallenge{Permit:id,Scope:p.intent.Scope,IntentSHA256:hex.EncodeToString(p.digest),ManifestSHA256:p.intent.ManifestSHA256,InstanceNonceSHA256:instance,ChallengeNonce:nonce,DeviceKeySHA256:voicepermitreview.Digest(device),ExpectedIPv4:target.IPv4,SiteName:voicepermitreview.SupervisedSiteName,TURNName:voicepermitreview.SupervisedTURNName,SiteCertSHA256:target.SiteCertSHA256,TURNCertSHA256:target.TURNCertSHA256,ListenerManifestSHA256:target.ListenerManifestSHA256,IssuedUnix:now.Unix(),ExpiresUnix:until.Unix()}
  if !voicepermitreview.SupervisedChallengeValid(c,now){return errVoiceClaimReview};out,ok:=voicepermitreview.Sign(voicepermitreview.SupervisedChallengeDomain,authority,c);if !ok{return errVoiceClaimReview}
  row,e:=tx.Exec(ctx,`INSERT INTO phara_draft_voice_supervised_device_diagnostics(permit_id,challenge_sha256,instance_nonce_sha256,challenge_nonce,device_key_sha256,issued_unix,expires_unix) VALUES($1::uuid,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`,id,voicepermitreview.Digest(out.Payload),instance,nonce,c.DeviceKeySHA256,c.IssuedUnix,c.ExpiresUnix);if e!=nil{return e};if row.RowsAffected()!=1{return errVoiceClaimReview};signed=out;return nil
 });if e!=nil{return voicepermitreview.Signed{},e};return signed,nil
}

// Accept only an independently enrolled signed device receipt for the exact
// persisted fresh challenge, with current approved owner and immutable intent.
// Atomic one-use CAS stores only hashes/time, no raw device data or credentials.
// This diagnostic receipt never changes approved state, claims or grants voice.
func(s *Service) completeSupervisedDeviceReview(parent context.Context,challenge,evidence voicepermitreview.Signed,authority,device ed25519.PublicKey)(bool,error){
 ctx,cancel:=context.WithTimeout(parent,freshOwnerWorkTimeout);defer cancel();now:=s.now().UTC();_,c,ok:=voicepermitreview.VerifySupervisedDeviceEvidence(authority,device,evidence,challenge,now);if !ok{return false,errVoiceClaimReview}
 consumed:=false
 e:=pgx.BeginFunc(ctx,s.db,func(tx pgx.Tx)error{
  p,_,e:=s.supervisedApprovedReview(ctx,tx,c.Permit);if e!=nil{return e};now=s.now().UTC();_,current,ok:=voicepermitreview.VerifySupervisedDeviceEvidence(authority,device,evidence,challenge,now);if !ok||current!=c||p.intent.Scope!=c.Scope||p.intent.ManifestSHA256!=c.ManifestSHA256||hex.EncodeToString(p.digest)!=c.IntentSHA256{return errVoiceClaimReview}
  row,e:=tx.Exec(ctx,`UPDATE phara_draft_voice_supervised_device_diagnostics SET consumed_unix=$2,evidence_sha256=$3 WHERE permit_id=$1::uuid AND challenge_sha256=$4 AND instance_nonce_sha256=$5 AND challenge_nonce=$6 AND device_key_sha256=$7 AND issued_unix=$8 AND expires_unix=$9 AND consumed_unix IS NULL AND expires_unix>$2`,c.Permit,now.Unix(),voicepermitreview.Digest(evidence.Payload),voicepermitreview.Digest(challenge.Payload),c.InstanceNonceSHA256,c.ChallengeNonce,c.DeviceKeySHA256,c.IssuedUnix,c.ExpiresUnix);if e!=nil{return e};consumed=row.RowsAffected()==1;return nil
 });if e!=nil{return false,e};return consumed,nil
}
