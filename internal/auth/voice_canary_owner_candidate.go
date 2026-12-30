package auth

// Review-only typed fresh-owner action. No HTTP registration, preparation,
// claim, live permit issuance, signing key, observer or production migration.
// This consumes only an immutable auth-owned prepared row through the existing
// reviewed fresh-owner transaction. Approval alone never authorizes voice.
import (
	"bytes"
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
	"phara/internal/voicepermitreview"
)

const voiceCanaryOwnerPurpose = voicepermitreview.OwnerPurpose

var errVoiceCanaryOwnerConflict = errors.New("voice canary owner action conflict")

type voiceCanaryOwnerIntent = voicepermitreview.Intent
func voiceCanaryReviewHash(s string) bool { return voicepermitreview.ReviewHash(s) }
func voiceCanaryOwnerDigest(i voiceCanaryOwnerIntent) ([32]byte,bool) { return voicepermitreview.IntentDigest(i) }
type voiceCanaryPreparedAction struct {
	id, purpose, state string
	actor, epoch, revision int64
	session, digest []byte
	issued, deadline time.Time
	intent voiceCanaryOwnerIntent
}

func (p voiceCanaryPreparedAction) matches(a freshOwnerAuthority, now time.Time) bool {
	digest, ok := voiceCanaryOwnerDigest(p.intent)
	if !ok || !platform.ValidID(p.id) || p.intent.Scope != a.scope || p.actor != a.id || p.epoch != a.epoch || p.revision != a.revision || !bytes.Equal(p.session, a.sessionDigest[:]) || !bytes.Equal(p.digest, digest[:]) || p.purpose != voiceCanaryOwnerPurpose || p.state != "prepared" || p.issued.IsZero() || !p.deadline.After(p.issued) || p.deadline.Sub(p.issued) > freshOwnerActionTTL || now.Before(p.issued) || !now.Before(p.deadline) || !now.Before(a.expires) {
		return false
	}
	start := time.Unix(p.intent.StartUnix, 0).UTC()
	return !start.Before(now) && !start.After(now.Add(time.Hour))
}

// The future caller must derive the account and session hash from a current
// exact-bound human owner request under same-origin/CSRF checks. Browser input
// cannot choose a purpose, scope, actor, receipt, policy, window or apply body.
// Only the opaque challenge handle and password/TOTP are presented on apply.
// No caller is registered. A new prepared row must come only from the future
// auth-owned preparation transaction after independently verified receipts.
func (s *Service) approveVoiceCanaryReview(ctx context.Context, actor int64, sessionHash []byte, handle, password, code string) (freshOwnerResult, error) {
	return s.approveVoiceCanaryIntentReview(ctx,actor,sessionHash,handle,password,code,nil)
}
func (s *Service) approveVoiceCanaryIntentReview(ctx context.Context, actor int64, sessionHash []byte, handle, password, code string, expected *voicepermitreview.Intent) (freshOwnerResult, error) {
	if !validToken(handle) { return freshOwnerObsolete, errFreshOwnerBinding }
	challengeHash := hashToken(handle)
	return s.runFreshOwnerAction(ctx, actor, sessionHash, freshOwnerVoiceCanary, password, code, func(ctx context.Context, tx freshOwnerQueryer, authority freshOwnerAuthority) (*freshOwnerBoundAction, error) {
		var p voiceCanaryPreparedAction
		e := tx.QueryRow(ctx, `SELECT permit_id::text,purpose,state,actor_id,session_epoch,authority_revision,session_hash,intent_hash,issued_at,expires_at,server_scope::text,channel_id::text,account_a,account_b,manifest_sha256,membership_sha256,maintenance_sha256,start_unix,end_unix FROM phara_draft_voice_canary_owner_actions WHERE challenge_hash=$1 FOR UPDATE`, challengeHash).Scan(&p.id, &p.purpose, &p.state, &p.actor, &p.epoch, &p.revision, &p.session, &p.digest, &p.issued, &p.deadline, &p.intent.Scope, &p.intent.Channel, &p.intent.Accounts[0], &p.intent.Accounts[1], &p.intent.ManifestSHA256, &p.intent.MembershipSHA256, &p.intent.MaintenanceSHA256, &p.intent.StartUnix, &p.intent.EndUnix)
		if errors.Is(e, pgx.ErrNoRows) { return nil, nil }
		if e != nil { return nil, e }
		if (expected!=nil&&p.intent!=*expected)||!p.matches(authority, s.now().UTC()) { return nil, nil }
		return &freshOwnerBoundAction{issued: p.issued, deadline: p.deadline, apply: func(ctx context.Context, tx pgx.Tx, now time.Time) error {
			// Check again at the actual credential/commit point; the outer
			// transaction owns account, session, revision and action row locks.
			if !p.matches(authority, now) { return errVoiceCanaryOwnerConflict }
			marked, e := tx.Exec(ctx, `UPDATE phara_draft_voice_canary_owner_actions SET state='approved',approved_at=$2 WHERE challenge_hash=$1 AND permit_id=$3::uuid AND state='prepared' AND intent_hash=$4 AND approved_at IS NULL`, challengeHash, now, p.id, p.digest)
			if e != nil { return e }
			if marked.RowsAffected() != 1 { return errVoiceCanaryOwnerConflict }
			return nil
		}}, nil
	})
}

// Internal typed preparation boundary. The future reviewed provider must
// independently establish the exact actual channel membership receipt,
// deployment manifest and maintenance/recovery receipt before calling this.
// This function never accepts an HTTP-selected actor or unverified intent;
// no provider/route is registered. It does not claim or activate voice.
type voiceOwnerPreparedReview struct { Handle string; PermitID string; Intent voiceCanaryOwnerIntent; ExpiresAt time.Time }
func(s *Service) prepareVoiceCanaryOwnerReview(parent context.Context,actor int64,sessionHash []byte,intent voiceCanaryOwnerIntent)(voiceOwnerPreparedReview,error){
 digest,ok:=voiceCanaryOwnerDigest(intent);if !ok{return voiceOwnerPreparedReview{},errFreshOwnerBinding}
 ctx,cancel:=context.WithTimeout(parent,freshOwnerWorkTimeout);defer cancel();var out voiceOwnerPreparedReview
 e:=pgx.BeginFunc(ctx,s.db,func(tx pgx.Tx)error{
  identity,e:=s.lockFreshOwnerIdentity(ctx,tx,actor,sessionHash,false);if e!=nil{return e};a:=identity.authority;now:=s.now().UTC();start:=time.Unix(intent.StartUnix,0).UTC()
  if intent.Scope!=a.scope||start.Before(now)||start.After(now.Add(time.Hour))||!a.expires.After(start){return errVoiceCanaryOwnerConflict}
  var count int;if e=tx.QueryRow(ctx,`SELECT count(*) FROM phara_draft_voice_canary_owner_actions WHERE actor_id=$1 AND issued_at>$2`,actor,now.Add(-10*time.Minute)).Scan(&count);e!=nil{return e};if count>=10{return errVoiceCanaryOwnerConflict}
  // Unique active-per-scope index remains authoritative across processes.
  // Never implicitly revoke/replace an existing prepared/approved/claimed row.
  handle,challenge:=newToken();id:=platform.RandomID();deadline:=now.Add(freshOwnerActionTTL);if a.expires.Before(deadline){deadline=a.expires}
  row,e:=tx.Exec(ctx,`INSERT INTO phara_draft_voice_canary_owner_actions(permit_id,challenge_hash,server_scope,actor_id,session_hash,session_epoch,authority_revision,purpose,intent_hash,channel_id,account_a,account_b,manifest_sha256,membership_sha256,maintenance_sha256,start_unix,end_unix,issued_at,expires_at,state) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,'prepared') ON CONFLICT DO NOTHING`,id,challenge,intent.Scope,actor,a.sessionDigest[:],a.epoch,a.revision,voiceCanaryOwnerPurpose,digest[:],intent.Channel,intent.Accounts[0],intent.Accounts[1],intent.ManifestSHA256,intent.MembershipSHA256,intent.MaintenanceSHA256,intent.StartUnix,intent.EndUnix,now,deadline);if e!=nil{return e};if row.RowsAffected()!=1{return errVoiceCanaryOwnerConflict};out=voiceOwnerPreparedReview{handle,id,intent,deadline};return nil
 });if e!=nil{return voiceOwnerPreparedReview{},e};return out,nil
}
