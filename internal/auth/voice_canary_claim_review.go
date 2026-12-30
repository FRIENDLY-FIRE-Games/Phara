package auth

// Review-only auth-owned claim model. No registration, migration, real key,
// provider, runtime wiring or caller. Synthetic signatures exercise independent
// trust boundaries only; no real WAN observer is implemented by this file.
import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
	"phara/internal/voicepermitreview"
)

const voiceObserverReviewDomain = voicepermitreview.ObserverDomain
const voiceAuthorityReviewDomain = voicepermitreview.AuthorityDomain

var errVoiceClaimReview = errors.New("voice canary claim unavailable")

type voiceObserverReviewReceipt = voicepermitreview.Observation
type voiceSignedReview = voicepermitreview.Signed
type voiceAuthorityReviewPayload = voicepermitreview.Claim
func voiceReviewVerify(domain string,pub ed25519.PublicKey,signed voiceSignedReview,out any)bool{return voicepermitreview.VerifyCanonical(domain,pub,signed,out)}
func voiceReviewObserverDeadline(r voiceObserverReviewReceipt,id,nonce string,intent voiceCanaryOwnerIntent,now time.Time)(time.Time,bool){return voicepermitreview.ObserverDeadline(r,id,nonce,intent,now)}
func voiceAuthorityPayloadValid(p voiceAuthorityReviewPayload,id,nonce string,now time.Time)bool{return voicepermitreview.ClaimValid(p,id,nonce,now)}
func verifyVoiceAuthorityReview(pub ed25519.PublicKey,signed voiceSignedReview,id,nonce string,now time.Time)(voiceAuthorityReviewPayload,bool){return voicepermitreview.VerifyClaim(pub,signed,id,nonce,now)}
type voiceClaimReviewRow struct {
	voiceCanaryPreparedAction
	approved time.Time
}

func (p voiceClaimReviewRow) payload(a freshOwnerAuthority, nonce string, receipt voiceSignedReview, observer ed25519.PublicKey, now time.Time)(voiceAuthorityReviewPayload,bool){
	d,ok:=voiceCanaryOwnerDigest(p.intent)
	if !ok || p.state!="approved" || p.purpose!=voiceCanaryOwnerPurpose || p.intent.Scope!=a.scope || p.actor!=a.id || p.epoch!=a.epoch || p.revision!=a.revision || !bytes.Equal(p.session,a.sessionDigest[:]) || !bytes.Equal(p.digest,d[:]) || p.approved.IsZero() || p.approved.Before(p.issued) || !p.approved.Before(p.deadline) || p.approved.After(time.Unix(p.intent.StartUnix,0)) || now.Unix()<p.intent.StartUnix || now.Unix()>=p.intent.EndUnix || !now.Before(a.expires){return voiceAuthorityReviewPayload{},false}
	var e voiceObserverReviewReceipt
	if !voiceReviewVerify(voiceObserverReviewDomain,observer,receipt,&e){return voiceAuthorityReviewPayload{},false}
	deadline,ok:=voiceReviewObserverDeadline(e,p.id,nonce,p.intent,now);if !ok{return voiceAuthorityReviewPayload{},false}
	for _,x:=range []time.Time{a.expires,time.Unix(p.intent.EndUnix,0)}{if x.Before(deadline){deadline=x}}
	digest:=sha256.Sum256(receipt.Payload)
	out:=voiceAuthorityReviewPayload{Purpose:voiceCanaryOwnerPurpose,Permit:p.id,Owner:a.id,OwnerEpoch:a.epoch,OwnerRevision:a.revision,Intent:p.intent,InstanceNonceSHA256:nonce,IntentSHA256:hex.EncodeToString(d[:]),ObserverSHA256:hex.EncodeToString(digest[:]),WAN:e.WAN,ApprovedUnix:p.approved.Unix(),ClaimedUnix:now.Unix(),LeaseUntilUnix:deadline.Unix()}
	return out,voiceAuthorityPayloadValid(out,p.id,nonce,now)
}

// All arguments are selected by internal reviewed code, not browser input.
// This draft has no real caller or key registration. It is intentionally a
// single short nonrenewing claim; a real multi-minute pilot needs separately
// reviewed continuous authority/observation leases, revoke fanout and restart
// fencing. Sign locally inside txn, release ONLY after commit. If signature
// or CAS fails, no claim receipt escapes. Never sign with observer's key.
func (s *Service) claimVoiceCanaryReview(parent context.Context,id,nonce string,receipt voiceSignedReview,observer ed25519.PublicKey,signer ed25519.PrivateKey)(voiceSignedReview,error){
	if !platform.ValidID(id)||!voiceCanaryReviewHash(nonce)||len(observer)!=ed25519.PublicKeySize||len(signer)!=ed25519.PrivateKeySize||bytes.Equal(observer,signer.Public().(ed25519.PublicKey)){return voiceSignedReview{},errVoiceClaimReview}
	ctx,cancel:=context.WithTimeout(parent,freshOwnerWorkTimeout);defer cancel()
	var signed voiceSignedReview
	terminalRejected:=false
	e:=pgx.BeginFunc(ctx,s.db,func(tx pgx.Tx)error{
		// Preliminary identity lookup acquires no row lock; always acquire
		// authority locks first, then compare the same row under FOR UPDATE.
		var owner int64;var session []byte
		if e:=tx.QueryRow(ctx,`SELECT actor_id,session_hash FROM phara_draft_voice_canary_owner_actions WHERE permit_id=$1::uuid AND state='approved'`,id).Scan(&owner,&session);e!=nil{return e}
		a,e:=s.lockFreshOwnerIdentity(ctx,tx,owner,session,false);if e!=nil{return e}
		var p voiceClaimReviewRow
		e=tx.QueryRow(ctx,`SELECT permit_id::text,purpose,state,actor_id,session_epoch,authority_revision,session_hash,intent_hash,issued_at,expires_at,server_scope::text,channel_id::text,account_a,account_b,manifest_sha256,membership_sha256,maintenance_sha256,start_unix,end_unix,approved_at FROM phara_draft_voice_canary_owner_actions WHERE permit_id=$1::uuid AND state='approved' FOR UPDATE`,id).Scan(&p.id,&p.purpose,&p.state,&p.actor,&p.epoch,&p.revision,&p.session,&p.digest,&p.issued,&p.deadline,&p.intent.Scope,&p.intent.Channel,&p.intent.Accounts[0],&p.intent.Accounts[1],&p.intent.ManifestSHA256,&p.intent.MembershipSHA256,&p.intent.MaintenanceSHA256,&p.intent.StartUnix,&p.intent.EndUnix,&p.approved);if e!=nil{return e}
		now:=s.now().UTC()
		payload,ok:=p.payload(a.authority,nonce,receipt,observer,now)
		if !ok {
			// Only a cryptographically authenticated receipt for this exact
			// permit/instance/manifest can terminally close a failed claim.
			// Invalid signatures or another instance cannot burn its permit.
			var observed voiceObserverReviewReceipt
			if !voiceReviewVerify(voiceObserverReviewDomain,observer,receipt,&observed)||observed.Permit!=p.id||observed.Scope!=p.intent.Scope||observed.Manifest!=p.intent.ManifestSHA256||observed.InstanceNonceSHA256!=nonce{return errVoiceClaimReview}
			// A claim before the authorized start is not yet due, and cannot
			// itself destroy a valid later window. All other exact bound
			// invalid evidence/authority is terminal (requires a new permit).
			if now.Unix()<p.intent.StartUnix{return errVoiceClaimReview}
			state:="revoked";if now.Unix()>=p.intent.EndUnix{state="expired"}
			row,e:=tx.Exec(ctx,`UPDATE phara_draft_voice_canary_owner_actions SET state=$2 WHERE permit_id=$1::uuid AND state='approved' AND intent_hash=$3`,id,state,p.digest);if e!=nil{return e};if row.RowsAffected()!=1{return errVoiceClaimReview};terminalRejected=true;return nil
		}
		raw,e:=json.Marshal(payload);if e!=nil{return e}
		signature:=ed25519.Sign(signer,append([]byte(voiceAuthorityReviewDomain),raw...))
		if _,ok:=verifyVoiceAuthorityReview(signer.Public().(ed25519.PublicKey),voiceSignedReview{Payload:raw,Signature:signature},id,nonce,now);!ok{return errVoiceClaimReview}
		lease:=time.Unix(payload.LeaseUntilUnix,0).UTC();if !s.now().UTC().Before(lease){return errVoiceClaimReview}
		marked,e:=tx.Exec(ctx,`UPDATE phara_draft_voice_canary_owner_actions SET state='claimed',claim_nonce_sha256=$2,claimed_at=$3,claim_lease_until=$4,observer_sha256=$5 WHERE permit_id=$1::uuid AND state='approved' AND intent_hash=$6 AND claim_nonce_sha256 IS NULL`,id,nonce,now,lease,payload.ObserverSHA256,p.digest);if e!=nil{return e};if marked.RowsAffected()!=1{return errVoiceClaimReview}
		signed=voiceSignedReview{Payload:raw,Signature:signature};return nil
	})
	if e!=nil{return voiceSignedReview{},e};if terminalRejected{return voiceSignedReview{},errVoiceClaimReview};return signed,nil
}

// Terminal CAS for a trusted internal revoke/expiry signal. The exact
// claimed instance nonce is required; no reopening by a new observation or
// automatic restart. Pending approved rows can expire/revoke with empty nonce.
// No runtime callback/HTTP route is registered; failed/unknown DB state must
// independently close the caller's controller immediately, not await CAS.
func (s *Service) terminateVoiceCanaryReview(parent context.Context,id,nonce string,expired bool)(bool,error){
	if !platform.ValidID(id)||(nonce!=""&&!voiceCanaryReviewHash(nonce)){return false,errVoiceClaimReview}
	ctx,cancel:=context.WithTimeout(parent,freshOwnerWorkTimeout);defer cancel()
	state:="revoked";if expired{state="expired"}
	row,e:=s.db.Exec(ctx,`UPDATE phara_draft_voice_canary_owner_actions SET state=$3 WHERE permit_id=$1::uuid AND ((state='approved' AND $2='' AND ($3='revoked' OR end_unix<=EXTRACT(EPOCH FROM $4::timestamptz))) OR (state='claimed' AND claim_nonce_sha256=$2 AND $2<>'' AND ($3='revoked' OR claim_lease_until<=$4::timestamptz)))`,id,nonce,state,s.now().UTC());if e!=nil{return false,e};return row.RowsAffected()==1,nil
}

// Read-only current-status boundary for the exact nonrenewing claim. A
// receiving controller must close immediately on false OR any error, before
// attempting durable termination/private SFU removal. A signature by itself
// cannot keep a revoked call alive. No caller/real observer is installed.
func (s *Service) currentVoiceCanaryClaimReview(parent context.Context,id,nonce string,claim,receipt voiceSignedReview,authority,observer ed25519.PublicKey)(bool,error){
	if len(authority)!=ed25519.PublicKeySize||len(observer)!=ed25519.PublicKeySize||bytes.Equal(authority,observer){return false,errVoiceClaimReview}
	now:=s.now().UTC();p,ok:=verifyVoiceAuthorityReview(authority,claim,id,nonce,now);if !ok{return false,errVoiceClaimReview}
	var r voiceObserverReviewReceipt
	if !voiceReviewVerify(voiceObserverReviewDomain,observer,receipt,&r)||r.WAN!=p.WAN{return false,errVoiceClaimReview}
	if _,ok:=voiceReviewObserverDeadline(r,id,nonce,p.Intent,now);!ok{return false,errVoiceClaimReview}
	ctx,cancel:=context.WithTimeout(parent,freshOwnerWorkTimeout);defer cancel()
	current:=false
	e:=pgx.BeginFunc(ctx,s.db,func(tx pgx.Tx)error{
		var owner int64;var session []byte
		if e:=tx.QueryRow(ctx,`SELECT actor_id,session_hash FROM phara_draft_voice_canary_owner_actions WHERE permit_id=$1::uuid AND state='claimed' AND claim_nonce_sha256=$2`,id,nonce).Scan(&owner,&session);e!=nil{return e}
		a,e:=s.lockFreshOwnerIdentity(ctx,tx,owner,session,false);if e!=nil{return e}
		now=s.now().UTC()
		if a.authority.id!=p.Owner||a.authority.scope!=p.Intent.Scope||a.authority.epoch!=p.OwnerEpoch||a.authority.revision!=p.OwnerRevision||!now.Before(a.authority.expires)||!voiceAuthorityPayloadValid(p,id,nonce,now){return nil}
		if _,ok:=voiceReviewObserverDeadline(r,id,nonce,p.Intent,now);!ok{return nil}
		var matches bool
		e=tx.QueryRow(ctx,`SELECT actor_id=$3 AND session_hash=$4 AND session_epoch=$5 AND authority_revision=$6 AND server_scope=$7::uuid AND intent_hash=decode($8,'hex') AND observer_sha256=$9 AND claim_lease_until=$10 AND purpose=$11 AND approved_at IS NOT NULL AND claim_lease_until>$12 AND channel_id=$13::uuid AND account_a=$14 AND account_b=$15 AND manifest_sha256=$16 AND membership_sha256=$17 AND maintenance_sha256=$18 AND start_unix=$19 AND end_unix=$20 AND floor(EXTRACT(EPOCH FROM approved_at))=$21 AND floor(EXTRACT(EPOCH FROM claimed_at))=$22 FROM phara_draft_voice_canary_owner_actions WHERE permit_id=$1::uuid AND state='claimed' AND claim_nonce_sha256=$2 FOR SHARE`,id,nonce,p.Owner,a.authority.sessionDigest[:],p.OwnerEpoch,p.OwnerRevision,p.Intent.Scope,p.IntentSHA256,p.ObserverSHA256,time.Unix(p.LeaseUntilUnix,0).UTC(),voiceCanaryOwnerPurpose,now,p.Intent.Channel,p.Intent.Accounts[0],p.Intent.Accounts[1],p.Intent.ManifestSHA256,p.Intent.MembershipSHA256,p.Intent.MaintenanceSHA256,p.Intent.StartUnix,p.Intent.EndUnix,p.ApprovedUnix,p.ClaimedUnix).Scan(&matches);if e!=nil{return e}
		current=matches;return nil
	})
	if e!=nil{return false,e};return current,nil
}
