package auth

// Explicit first-time closure. No old delivery is invented: the actual new
// terminal global fence has zero expected/acknowledged parties, zero attempts,
// no lease/receipt, and is dead from birth so no legacy publisher can send it.
// The pending prospective row binds the signed writer absence proof and
// consumed fresh owner intent; no legacy authority is ever opened.
import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/quietdelivery"
	"phara/internal/schema75"
)
const ownerVirginLocks="LOCK TABLE public.phara_draft_quiet_durable_permits, public.phara_draft_quiet_fence_context, public.phara_draft_quiet_fence_outbox, public.phara_draft_quiet_fence_receipt_nonces, public.phara_draft_quiet_fence_recipient, public.phara_presence_review_app_presentations, public.phara_presence_review_effective_global, public.phara_presence_review_effective_permits, public.phara_presence_review_effective_recipient, public.phara_presence_review_fences, public.phara_presence_review_notification_permits, public.phara_presence_review_notification_policy, public.phara_presence_review_notification_pref_fences, public.phara_quiet_prospective_epochs, public.phara_quiet_prospective_fence_events, public.phara_quiet_prospective_permit_epochs, public.phara_quiet_prospective_policy_fences IN SHARE ROW EXCLUSIVE MODE"
const ownerVirginNoOtherAuthority="SELECT NOT EXISTS(SELECT 1 FROM public.phara_draft_quiet_durable_permits) AND NOT EXISTS(SELECT 1 FROM public.phara_draft_quiet_fence_receipt_nonces) AND NOT EXISTS(SELECT 1 FROM public.phara_draft_quiet_fence_recipient) AND NOT EXISTS(SELECT 1 FROM public.phara_presence_review_app_presentations) AND NOT EXISTS(SELECT 1 FROM public.phara_presence_review_effective_global) AND NOT EXISTS(SELECT 1 FROM public.phara_presence_review_effective_permits) AND NOT EXISTS(SELECT 1 FROM public.phara_presence_review_effective_recipient) AND NOT EXISTS(SELECT 1 FROM public.phara_presence_review_fences) AND NOT EXISTS(SELECT 1 FROM public.phara_presence_review_notification_permits) AND NOT EXISTS(SELECT 1 FROM public.phara_presence_review_notification_pref_fences) AND (SELECT count(*)=1 AND bool_and(singleton AND version=0 AND NOT initialized AND mandatory='{}'::jsonb) FROM public.phara_presence_review_notification_policy) AND NOT EXISTS(SELECT 1 FROM public.phara_quiet_prospective_policy_fences) AND NOT EXISTS(SELECT 1 FROM public.phara_quiet_prospective_fence_events) AND NOT EXISTS(SELECT 1 FROM public.phara_quiet_prospective_permit_epochs)"

func lockProspectiveVirginOwner(ctx context.Context,tx pgx.Tx,c prospectiveEpochOwnerConfig,p quietdelivery.ProspectiveVirginClosureProof,psig []byte,pending bool)(quietdelivery.ProspectiveFenceSeed,[32]byte,error){
	var empty quietdelivery.ProspectiveFenceSeed;var zero [32]byte
	seed,e:=c.seedSkeleton(p.Binding);if e!=nil||p.ReleaseDigest!=c.ReleaseDigest{return empty,zero,errProspectivePolicy}
	if e=schema75.CheckOwnerTx(ctx,tx);e!=nil{return empty,zero,e}
	b:=p.Binding
	if _,e=tx.Exec(ctx,"SELECT pg_advisory_xact_lock(hashtextextended('phara:prospective-epoch:'||$1::text,0))",b.Scope);e!=nil{return empty,zero,e}
	if _,e=tx.Exec(ctx,ownerVirginLocks);e!=nil{return empty,zero,e}
	var scope,inc string
	if e=tx.QueryRow(ctx,"SELECT p.server_scope::text,e.incarnation::text FROM public.phara_platform_config p CROSS JOIN public.phara_presence_review_epoch e WHERE p.singleton AND e.singleton AND e.phase='open' FOR SHARE OF p,e").Scan(&scope,&inc);e!=nil||scope!=b.Scope||inc!=b.Incarnation{return empty,zero,errProspectivePolicy}
	var clean bool
	if e=tx.QueryRow(ctx,ownerVirginNoOtherAuthority).Scan(&clean);e!=nil||!clean{return empty,zero,errProspectivePolicy}
	var now time.Time;if e=tx.QueryRow(ctx,"SELECT clock_timestamp()").Scan(&now);e!=nil{return empty,zero,e}
	h,e:=quietdelivery.VerifyProspectiveVirginClosure(p,psig,c.WriterKey,now);if e!=nil{return empty,zero,e}
	if !pending{
		if e=tx.QueryRow(ctx,"SELECT NOT EXISTS(SELECT 1 FROM public.phara_draft_quiet_fence_context) AND NOT EXISTS(SELECT 1 FROM public.phara_draft_quiet_fence_outbox) AND NOT EXISTS(SELECT 1 FROM public.phara_quiet_prospective_epochs)").Scan(&clean);e!=nil||!clean{return empty,zero,errProspectivePolicy}
	}else{
		// Exactly the new bootstrap closure and its immutable pending approval,
		// not a retired/rotated context, other history, or arbitrary unknown.
		if e=tx.QueryRow(ctx,"SELECT (SELECT count(*)=1 AND bool_and(singleton AND server_scope=$1::uuid AND incarnation=$2::uuid AND global_generation=1 AND phase='unknown') FROM public.phara_draft_quiet_fence_context) AND (SELECT count(*)=1 AND bool_and(event_id=$3::uuid AND server_scope=$1::uuid AND incarnation=$2::uuid AND kind='global' AND recipient_id=0 AND generation=1 AND attempts=0 AND lease_id IS NULL AND lease_until IS NULL AND inbox_received_at IS NULL AND dead_at=occurred_at AND drain_terminal_at=occurred_at AND next_attempt_at=occurred_at AND drain_state='unconfirmed' AND drain_required=0 AND drain_acknowledged=0) FROM public.phara_draft_quiet_fence_outbox) AND (SELECT count(*)=1 AND bool_and(delivery_epoch=$4::uuid AND server_scope=$1::uuid AND presence_incarnation=$5::uuid AND predecessor_event=$3::uuid AND predecessor_disposition='unconfirmed' AND prior_writer_closure_sha256=$6 AND release_manifest_sha256=$7 AND committed_at IS NULL AND writer_receipt_sha256 IS NULL AND retired_at IS NULL) FROM public.phara_quiet_prospective_epochs)",b.Scope,p.ClosureIncarnation,p.ClosureEvent,b.DeliveryEpoch,b.Incarnation,h[:],c.ReleaseDigest[:]).Scan(&clean);e!=nil||!clean{return empty,zero,errProspectivePolicy}
	}
	seed,e=lockProspectiveInitialSeed(ctx,tx,seed);if e!=nil{return empty,zero,e}
	return seed,h,nil
}
func virginOwnerEpochPlan(c prospectiveEpochOwnerConfig,p quietdelivery.ProspectiveVirginClosureProof,psig []byte)prospectiveOwnerEpochPlan{
	return prospectiveOwnerEpochPlan{Binding:p.Binding,Predecessor:p.ClosureEvent,ExpiresAt:p.ExpiresAt,Purpose:freshOwnerVirginQuietEpoch,
		Check:func(ctx context.Context,tx pgx.Tx,pending bool)(quietdelivery.ProspectiveFenceSeed,[32]byte,error){return lockProspectiveVirginOwner(ctx,tx,c,p,psig,pending)},
		Verify:func(now time.Time)([32]byte,error){return quietdelivery.VerifyProspectiveVirginClosure(p,psig,c.WriterKey,now)},
		BeforePending:func(ctx context.Context,tx pgx.Tx,at time.Time)error{
			tag,e:=tx.Exec(ctx,"INSERT INTO public.phara_draft_quiet_fence_context(singleton,server_scope,incarnation,global_generation,phase) VALUES(true,$1::uuid,$2::uuid,1,'unknown')",p.Binding.Scope,p.ClosureIncarnation)
			if e!=nil||tag.RowsAffected()!=1{return errProspectivePolicy}
			tag,e=tx.Exec(ctx,"INSERT INTO public.phara_draft_quiet_fence_outbox(event_id,server_scope,incarnation,kind,recipient_id,generation,occurred_at,next_attempt_at,dead_at,drain_state,drain_required,drain_acknowledged,drain_terminal_at) VALUES($1::uuid,$2::uuid,$3::uuid,'global',0,1,$4,$4,$4,'unconfirmed',0,0,$4)",p.ClosureEvent,p.Binding.Scope,p.ClosureIncarnation,at)
			if e!=nil||tag.RowsAffected()!=1{return errProspectivePolicy}
			return nil
		},
	}
}
func(s *Service) prepareProspectiveVirginEpochReview(ctx context.Context,c prospectiveEpochOwnerConfig,p quietdelivery.ProspectiveVirginClosureProof,psig []byte,actor int64,sessionHash []byte)(prospectiveEpochPrepared,error){
	return s.prepareProspectiveEpochPlan(ctx,c,virginOwnerEpochPlan(c,p,psig),actor,sessionHash)
}
func(s *Service) approveProspectiveVirginEpochReview(ctx context.Context,c prospectiveEpochOwnerConfig,p quietdelivery.ProspectiveVirginClosureProof,psig []byte,prepared prospectiveEpochPrepared,actor int64,sessionHash []byte,password,code string)(quietdelivery.ProspectiveEpochApproval,[]byte,error){
	return s.approveProspectiveEpochPlan(ctx,c,virginOwnerEpochPlan(c,p,psig),prepared,actor,sessionHash,password,code)
}
func(s *Service) commitProspectiveVirginEpochReview(ctx context.Context,c prospectiveEpochOwnerConfig,p quietdelivery.ProspectiveVirginClosureProof,psig []byte,seed quietdelivery.ProspectiveFenceSeed,a quietdelivery.ProspectiveEpochApproval,asig []byte,r quietdelivery.ProspectiveEpochReceipt,rsig []byte)(quietdelivery.ProspectiveEpochCommit,[]byte,error){
	return s.commitProspectiveEpochPlan(ctx,c,virginOwnerEpochPlan(c,p,psig),seed,a,asig,r,rsig)
}

// Read-only retry after approval COMMIT but lost response. No password/TOTP
// replay or new epoch; re-emit the exact durable proof only for the original
// signed challenge and live actor/session, before expiry and only while
// pending + unchanged. Expired/retired/orphan state needs separate review.
func(s *Service) resumeProspectiveVirginApprovalReview(parent context.Context,c prospectiveEpochOwnerConfig,p quietdelivery.ProspectiveVirginClosureProof,psig []byte,prepared prospectiveEpochPrepared,actor int64,sessionHash []byte)(quietdelivery.ProspectiveEpochApproval,[]byte,error){
	deny:=func()(quietdelivery.ProspectiveEpochApproval,[]byte,error){return quietdelivery.ProspectiveEpochApproval{},nil,errProspectivePolicy}
	if s==nil||s.db==nil{return deny()}
	ctx,cancel:=context.WithTimeout(parent,freshOwnerWorkTimeout);defer cancel()
	var a quietdelivery.ProspectiveEpochApproval;var seed quietdelivery.ProspectiveFenceSeed
	e:=pgx.BeginFunc(ctx,s.db,func(tx pgx.Tx)error{
		f,e:=s.lockFreshOwnerIdentityForPurpose(ctx,tx,actor,sessionHash,false,freshOwnerVirginQuietEpoch)
		i:=prepared.Intent
		if e!=nil||i.Actor!=f.authority.id||i.SessionHash!=f.authority.sessionDigest||i.SessionEpoch!=f.authority.epoch||i.AuthorityRevision!=f.authority.revision||i.Binding.Scope!=f.authority.scope||i.Binding.Incarnation!=f.authority.incarnation||i.Binding!=p.Binding||i.PredecessorEvent!=p.ClosureEvent||i.ReleaseDigest!=c.ReleaseDigest{return errProspectivePolicy}
		var h [32]byte
		seed,h,e=lockProspectiveVirginOwner(ctx,tx,c,p,psig,true);if e!=nil||i.ClosureDigest!=h{return errProspectivePolicy}
		d,e:=seed.Digest();if e!=nil||i.SeedDigest!=d{return errProspectivePolicy}
		offered,e:=prepared.Seed.Digest();if e!=nil||offered!=d{return errProspectivePolicy}
		var now,approvedAt time.Time
		if e=tx.QueryRow(ctx,"SELECT clock_timestamp()").Scan(&now);e!=nil{return e}
		ih,qh,e:=quietdelivery.VerifyProspectiveEpochIntent(i,prepared.Signature,seed.OwnerKey,now);if e!=nil{return e}
		if e=tx.QueryRow(ctx,"SELECT approved_at FROM public.phara_quiet_prospective_epochs WHERE delivery_epoch=$1::uuid AND server_scope=$2::uuid AND presence_incarnation=$3::uuid AND predecessor_event=$4::uuid AND approval_nonce=$5::uuid AND actor_id=$6 AND session_hash=$7 AND session_epoch=$8 AND authority_revision=$9 AND challenge_hash=$10 AND intent_hash=$11 AND release_manifest_sha256=$12 AND prior_writer_closure_sha256=$13 AND policy_snapshot_sha256=$14 AND expires_at=$15 AND committed_at IS NULL AND retired_at IS NULL AND writer_receipt_sha256 IS NULL FOR SHARE",i.Binding.DeliveryEpoch,i.Binding.Scope,i.Binding.Incarnation,i.PredecessorEvent,i.ApprovalNonce,i.Actor,i.SessionHash[:],i.SessionEpoch,i.AuthorityRevision,qh[:],ih[:],i.ReleaseDigest[:],h[:],d[:],i.ExpiresAt).Scan(&approvedAt);e!=nil||approvedAt.Before(i.IssuedAt)||!approvedAt.Before(i.ExpiresAt){return errProspectivePolicy}
		a=quietdelivery.ProspectiveEpochApproval{Binding:i.Binding,SeedDigest:d,ReleaseDigest:i.ReleaseDigest,ClosureDigest:h,IntentDigest:ih,ChallengeDigest:qh,PredecessorEvent:i.PredecessorEvent,ApprovalNonce:i.ApprovalNonce,Actor:i.Actor,SessionEpoch:i.SessionEpoch,AuthorityRevision:i.AuthorityRevision,ApprovedAt:approvedAt,ExpiresAt:i.ExpiresAt};return nil
	})
	if e!=nil||ctx.Err()!=nil{return deny()}
	sig,e:=quietdelivery.SignProspectiveEpochApproval(seed,a,c.OwnerKey);if e!=nil{return deny()};return a,sig,nil
}
