package auth

// Review-only fresh authenticated opening of a pending owner epoch. No
// routes, auto initialization, transport, or live delivery capability.
import (
	"bytes"
	"context"
	"crypto/ed25519"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
	"phara/internal/quietdelivery"
	"phara/internal/schema74"
)
type prospectiveEpochOwnerConfig struct{
	Ring prospectiveRingReceiverOwnerConfig
	PermitKey ed25519.PublicKey
	OwnerKey ed25519.PrivateKey
	WriterKey [32]byte
	ReleaseDigest [32]byte
}
func(c prospectiveEpochOwnerConfig) seedSkeleton(b quietdelivery.ProspectiveFenceBinding)(quietdelivery.ProspectiveFenceSeed,error){
	var seed quietdelivery.ProspectiveFenceSeed
	if b.Scope!=c.Ring.Scope||b.Incarnation!=c.Ring.Incarnation||b.DeliveryEpoch!=c.Ring.DeliveryEpoch||c.Ring.Tickets.Scope!=b.Scope||c.Ring.Tickets.Audience!="messenger"||len(c.OwnerKey)!=ed25519.PrivateKeySize||!bytes.Equal(c.OwnerKey,ed25519.NewKeyFromSeed(c.OwnerKey.Seed()))||len(c.Ring.SigningKey)!=ed25519.PrivateKeySize||!bytes.Equal(c.Ring.SigningKey,ed25519.NewKeyFromSeed(c.Ring.SigningKey.Seed()))||c.ReleaseDigest==([32]byte{}){return seed,errProspectivePolicy}
	seed.Binding=b;copy(seed.OwnerKey[:],c.OwnerKey.Public().(ed25519.PublicKey));seed.WriterKey=c.WriterKey
	if seed.OwnerKey==([32]byte{})||seed.WriterKey==([32]byte{})||seed.OwnerKey==seed.WriterKey||len(c.PermitKey)!=32{return seed,errProspectivePolicy}
	for _,k:=range append([]ed25519.PublicKey{c.PermitKey,c.Ring.SigningKey.Public().(ed25519.PublicKey)},ownerEpochTicketKeys(c.Ring.Tickets)...){if len(k)!=32||bytes.Equal(k,seed.OwnerKey[:])||bytes.Equal(k,seed.WriterKey[:]){return seed,errProspectivePolicy}}
	return seed,nil
}
func ownerEpochTicketKeys(v platform.Verifier)[]ed25519.PublicKey{var keys []ed25519.PublicKey;for _,k:=range v.Keys{keys=append(keys,k)};return keys}

// Both previous authorities must be closed, not merely expired or absent.
// Prior owner generation and actual terminal event must agree with the signed
// writer closure. All existing unretired epochs (including pending/expired)
// block opening; a previously used predecessor is never reopened.
func lockProspectiveOwnerOpening(ctx context.Context,tx pgx.Tx,c prospectiveEpochOwnerConfig,closure quietdelivery.ProspectiveEpochClosure,csig []byte)(quietdelivery.ProspectiveFenceSeed,[32]byte,error){
	return lockProspectiveOwnerOpeningState(ctx,tx,c,closure,csig,false)
}
func lockProspectiveOwnerOpeningState(ctx context.Context,tx pgx.Tx,c prospectiveEpochOwnerConfig,closure quietdelivery.ProspectiveEpochClosure,csig []byte,allowExactPending bool)(quietdelivery.ProspectiveFenceSeed,[32]byte,error){
	var empty quietdelivery.ProspectiveFenceSeed;var zero [32]byte
	seed,e:=c.seedSkeleton(closure.Binding);if e!=nil||closure.ReleaseDigest!=c.ReleaseDigest{return empty,zero,errProspectivePolicy}
	if e=schema74.CheckOwnerTx(ctx,tx);e!=nil{return empty,zero,e}
	b:=closure.Binding
	if _,e=tx.Exec(ctx,"SELECT pg_advisory_xact_lock(hashtextextended('phara:prospective-epoch:'||$1::text,0))",b.Scope);e!=nil{return empty,zero,e}
	var scope,inc string
	if e=tx.QueryRow(ctx,"SELECT p.server_scope::text,e.incarnation::text FROM public.phara_platform_config p CROSS JOIN public.phara_presence_review_epoch e WHERE p.singleton AND e.singleton AND e.phase='open' FOR SHARE OF p,e").Scan(&scope,&inc);e!=nil||scope!=b.Scope||inc!=b.Incarnation{return empty,zero,errProspectivePolicy}
	var closed bool
	if e=tx.QueryRow(ctx,"SELECT true FROM public.phara_draft_quiet_fence_context c JOIN public.phara_draft_quiet_fence_outbox p ON p.server_scope=c.server_scope AND p.incarnation=c.incarnation AND p.generation=c.global_generation WHERE c.singleton AND c.server_scope=$1::uuid AND c.incarnation=$2::uuid AND c.phase='unknown' AND c.global_generation=$3 AND p.event_id=$4::uuid AND p.kind='global' AND p.recipient_id=0 AND p.drain_state='unconfirmed' AND p.drain_terminal_at IS NOT NULL AND p.lease_id IS NULL FOR SHARE OF c,p",b.Scope,closure.PriorIncarnation,closure.PriorGeneration,closure.PredecessorEvent).Scan(&closed);e!=nil||!closed{return empty,zero,errProspectivePolicy}
	if e=tx.QueryRow(ctx,"SELECT NOT EXISTS(SELECT 1 FROM public.phara_draft_quiet_fence_outbox WHERE server_scope=$1::uuid AND (drain_state='pending' OR lease_id IS NOT NULL)) AND NOT EXISTS(SELECT 1 FROM public.phara_draft_quiet_durable_permits WHERE server_scope=$1::uuid AND state='reserved') AND NOT EXISTS(SELECT 1 FROM public.phara_quiet_prospective_epochs WHERE server_scope=$1::uuid AND (retired_at IS NULL OR predecessor_event=$2::uuid) AND NOT ($3 AND delivery_epoch=$4::uuid AND retired_at IS NULL AND committed_at IS NULL))",b.Scope,closure.PredecessorEvent,allowExactPending,b.DeliveryEpoch).Scan(&closed);e!=nil||!closed{return empty,zero,errProspectivePolicy}
	seed,e=lockProspectiveInitialSeed(ctx,tx,seed);if e!=nil{return empty,zero,e}
	var now time.Time;if e=tx.QueryRow(ctx,"SELECT clock_timestamp()").Scan(&now);e!=nil{return empty,zero,e}
	h,e:=quietdelivery.VerifyProspectiveEpochClosure(closure,csig,c.WriterKey,now);if e!=nil{return empty,zero,e}
	return seed,h,nil
}

// Recompute exact seed from actual locked policy and choice rows. The
// prospective epoch is not yet committed. Missing choice, invalid policy,
// service account or excessive target inventory cannot be silently seeded.
// New accounts after this snapshot are not implicitly added or allowed.
func lockProspectiveInitialSeed(ctx context.Context,tx pgx.Tx,seed quietdelivery.ProspectiveFenceSeed)(quietdelivery.ProspectiveFenceSeed,error){
	b:=seed.Binding
	rows,e:=tx.Query(ctx,"SELECT a.id FROM public.phara_accounts a WHERE a.activated_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM public.phara_service_accounts sa WHERE sa.account_id=a.id) ORDER BY a.id LIMIT 4096 FOR UPDATE OF a")
	if e!=nil{return seed,e}
	var ids []int64
	for rows.Next(){var id int64;if e=rows.Scan(&id);e!=nil{rows.Close();return seed,e};ids=append(ids,id)}
	e=rows.Err();rows.Close();if e!=nil||len(ids)>4095{return seed,errProspectivePolicy}
	g:=prospectiveGlobalPolicy{Scope:b.Scope,Incarnation:b.Incarnation,DeliveryEpoch:b.DeliveryEpoch}
	if e=tx.QueryRow(ctx,"SELECT version,mandatory,enabled,zone,start_minute,end_minute FROM public.phara_draft_notification_quiet_policy WHERE singleton FOR SHARE").Scan(&g.Version,&g.Mandatory,&g.Schedule.Enabled,&g.Schedule.Zone,&g.Schedule.Start,&g.Schedule.End);e!=nil||g.Version<=0||!g.Schedule.valid(){return seed,errProspectivePolicy}
	gd,e:=prospectivePolicyDigest("phara-prospective-quiet-global-v1",g);if e!=nil{return seed,e}
	seed.Targets=[]quietdelivery.ProspectiveFenceSeedTarget{{Recipient:0,PolicyDigest:gd}}
	for _,id:=range ids{
		r:=prospectiveRecipientPolicy{Scope:b.Scope,Incarnation:b.Incarnation,DeliveryEpoch:b.DeliveryEpoch,Recipient:id,Schedule:prospectiveSchedule{Zone:"UTC"}}
		e=tx.QueryRow(ctx,"SELECT version,overridden,enabled,zone,start_minute,end_minute FROM public.phara_draft_notification_quiet_preferences WHERE account_id=$1 FOR SHARE",id).Scan(&r.PersonalVersion,&r.Overridden,&r.Schedule.Enabled,&r.Schedule.Zone,&r.Schedule.Start,&r.Schedule.End)
		if e!=nil&&!errors.Is(e,pgx.ErrNoRows)||e==nil&&r.PersonalVersion<=0||!r.Schedule.valid()||!r.Overridden&&r.Schedule.Enabled{return seed,errProspectivePolicy}
		if e=tx.QueryRow(ctx,"SELECT mode,availability_revision FROM public.phara_presence_review_choices WHERE account_id=$1 FOR SHARE",id).Scan(&r.Mode,&r.AvailabilityRevision);e!=nil||r.AvailabilityRevision<=0||(r.Mode!="available"&&r.Mode!="away"&&r.Mode!="dnd"){return seed,errProspectivePolicy}
		d,e:=prospectivePolicyDigest("phara-prospective-quiet-recipient-v1",r);if e!=nil{return seed,e}
		seed.Targets=append(seed.Targets,quietdelivery.ProspectiveFenceSeedTarget{Recipient:id,PolicyDigest:d})
	}
	if _,e=seed.Digest();e!=nil{return seed,e}
	return seed,nil
}

type prospectiveEpochPrepared struct{
	Seed quietdelivery.ProspectiveFenceSeed
	Intent quietdelivery.ProspectiveEpochIntent
	Signature []byte
}
// Server-selected plan only. The terminal and virgin branches are distinct
// proof domains. Never choose a plan from untrusted request fields.
type prospectiveOwnerEpochPlan struct{
	Binding quietdelivery.ProspectiveFenceBinding
	Predecessor string
	ExpiresAt time.Time
	Purpose freshOwnerPurpose
	Check func(context.Context,pgx.Tx,bool)(quietdelivery.ProspectiveFenceSeed,[32]byte,error)
	Verify func(time.Time)([32]byte,error)
	BeforePending func(context.Context,pgx.Tx,time.Time)error
}
func terminalOwnerEpochPlan(c prospectiveEpochOwnerConfig,closure quietdelivery.ProspectiveEpochClosure,csig []byte)prospectiveOwnerEpochPlan{
	return prospectiveOwnerEpochPlan{Binding:closure.Binding,Predecessor:closure.PredecessorEvent,ExpiresAt:closure.ExpiresAt,Purpose:freshOwnerProspectiveQuietEpoch,
		Check:func(ctx context.Context,tx pgx.Tx,pending bool)(quietdelivery.ProspectiveFenceSeed,[32]byte,error){return lockProspectiveOwnerOpeningState(ctx,tx,c,closure,csig,pending)},
		Verify:func(now time.Time)([32]byte,error){return quietdelivery.VerifyProspectiveEpochClosure(closure,csig,c.WriterKey,now)},
	}
}
func(s *Service) prepareProspectiveEpochReview(parent context.Context,c prospectiveEpochOwnerConfig,closure quietdelivery.ProspectiveEpochClosure,csig []byte,actor int64,sessionHash []byte)(prospectiveEpochPrepared,error){
	return s.prepareProspectiveEpochPlan(parent,c,terminalOwnerEpochPlan(c,closure,csig),actor,sessionHash)
}
func(s *Service) approveProspectiveEpochReview(parent context.Context,c prospectiveEpochOwnerConfig,closure quietdelivery.ProspectiveEpochClosure,csig []byte,prepared prospectiveEpochPrepared,actor int64,sessionHash []byte,password,code string)(quietdelivery.ProspectiveEpochApproval,[]byte,error){
	return s.approveProspectiveEpochPlan(parent,c,terminalOwnerEpochPlan(c,closure,csig),prepared,actor,sessionHash,password,code)
}
func(s *Service) commitProspectiveEpochReview(parent context.Context,c prospectiveEpochOwnerConfig,closure quietdelivery.ProspectiveEpochClosure,csig []byte,seed quietdelivery.ProspectiveFenceSeed,approval quietdelivery.ProspectiveEpochApproval,asig []byte,receipt quietdelivery.ProspectiveEpochReceipt,rsig []byte)(quietdelivery.ProspectiveEpochCommit,[]byte,error){
	return s.commitProspectiveEpochPlan(parent,c,terminalOwnerEpochPlan(c,closure,csig),seed,approval,asig,receipt,rsig)
}
func(s *Service) prepareProspectiveEpochPlan(parent context.Context,c prospectiveEpochOwnerConfig,plan prospectiveOwnerEpochPlan,actor int64,sessionHash []byte)(prospectiveEpochPrepared,error){
	var out prospectiveEpochPrepared
	if s==nil||s.db==nil{return out,errProspectivePolicy}
	ctx,cancel:=context.WithTimeout(parent,freshOwnerWorkTimeout);defer cancel()
	e:=pgx.BeginFunc(ctx,s.db,func(tx pgx.Tx)error{
		f,e:=s.lockFreshOwnerIdentityForPurpose(ctx,tx,actor,sessionHash,false,plan.Purpose)
		if e!=nil||f.authority.scope!=plan.Binding.Scope||f.authority.incarnation!=plan.Binding.Incarnation{return errProspectivePolicy}
		seed,closureHash,e:=plan.Check(ctx,tx,false);if e!=nil{return e}
		d,e:=seed.Digest();if e!=nil{return e}
		var now time.Time;if e=tx.QueryRow(ctx,"SELECT clock_timestamp()").Scan(&now);e!=nil{return e}
		deadline:=minTimeProspective(now.Add(freshOwnerActionTTL),f.authority.expires,plan.ExpiresAt)
		i:=quietdelivery.ProspectiveEpochIntent{Binding:seed.Binding,SeedDigest:d,ReleaseDigest:c.ReleaseDigest,ClosureDigest:closureHash,PredecessorEvent:plan.Predecessor,ApprovalNonce:platform.RandomID(),Challenge:platform.RandomID(),Actor:f.authority.id,SessionEpoch:f.authority.epoch,AuthorityRevision:f.authority.revision,SessionHash:f.authority.sessionDigest,IssuedAt:now,ExpiresAt:deadline}
		sig,e:=quietdelivery.SignProspectiveEpochIntent(i,c.OwnerKey,seed.OwnerKey);if e!=nil{return e}
		out=prospectiveEpochPrepared{Seed:seed,Intent:i,Signature:sig};return nil
	})
	if e!=nil||ctx.Err()!=nil{return prospectiveEpochPrepared{},errProspectivePolicy}
	return out,nil
}

// Positive approval exists only after real fresh password+TOTP and successful
// outer transaction commit. Binder rederives every current policy digest and
// verifies stateless signed challenge against current exact actor/session.
// Unique challenge/nonce/epoch columns durably consume the approval.
func(s *Service) approveProspectiveEpochPlan(parent context.Context,c prospectiveEpochOwnerConfig,plan prospectiveOwnerEpochPlan,prepared prospectiveEpochPrepared,actor int64,sessionHash []byte,password,code string)(quietdelivery.ProspectiveEpochApproval,[]byte,error){
	deny:=func()(quietdelivery.ProspectiveEpochApproval,[]byte,error){return quietdelivery.ProspectiveEpochApproval{},nil,errProspectivePolicy}
	if s==nil||s.db==nil{return deny()}
	var approval quietdelivery.ProspectiveEpochApproval
	var seed quietdelivery.ProspectiveFenceSeed
	result,e:=s.runFreshOwnerAction(parent,actor,sessionHash,plan.Purpose,password,code,func(ctx context.Context,q freshOwnerQueryer,f freshOwnerAuthority)(*freshOwnerBoundAction,error){
		tx,ok:=q.(pgx.Tx);if !ok{return nil,errProspectivePolicy}
		i:=prepared.Intent
		if i.Actor!=f.id||i.SessionHash!=f.sessionDigest||i.SessionEpoch!=f.epoch||i.AuthorityRevision!=f.revision||i.Binding.Scope!=f.scope||i.Binding.Incarnation!=f.incarnation||i.Binding!=plan.Binding||i.ReleaseDigest!=c.ReleaseDigest||i.PredecessorEvent!=plan.Predecessor{return nil,errProspectivePolicy}
		var closureHash [32]byte;var e error
		seed,closureHash,e=plan.Check(ctx,tx,false);if e!=nil{return nil,e}
		d,e:=seed.Digest();if e!=nil{return nil,e};offered,e:=prepared.Seed.Digest();if e!=nil||offered!=d||d!=i.SeedDigest||closureHash!=i.ClosureDigest{return nil,errProspectivePolicy}
		var now time.Time;if e=tx.QueryRow(ctx,"SELECT clock_timestamp()").Scan(&now);e!=nil{return nil,e}
		intentHash,challengeHash,e:=quietdelivery.VerifyProspectiveEpochIntent(i,prepared.Signature,seed.OwnerKey,now);if e!=nil{return nil,e}
		return &freshOwnerBoundAction{issued:i.IssuedAt,deadline:i.ExpiresAt,apply:func(ctx context.Context,tx pgx.Tx,_ time.Time)error{
			var at time.Time;if e:=tx.QueryRow(ctx,"SELECT clock_timestamp()").Scan(&at);e!=nil{return e}
			if !at.Before(i.ExpiresAt)||at.Before(i.IssuedAt){return errProspectivePolicy}
			approval=quietdelivery.ProspectiveEpochApproval{Binding:i.Binding,SeedDigest:d,ReleaseDigest:i.ReleaseDigest,ClosureDigest:i.ClosureDigest,IntentDigest:intentHash,ChallengeDigest:challengeHash,PredecessorEvent:i.PredecessorEvent,ApprovalNonce:i.ApprovalNonce,Actor:i.Actor,SessionEpoch:i.SessionEpoch,AuthorityRevision:i.AuthorityRevision,ApprovedAt:at,ExpiresAt:i.ExpiresAt}
			if plan.BeforePending!=nil{if e:=plan.BeforePending(ctx,tx,at);e!=nil{return e}}
			tag,e:=tx.Exec(ctx,"INSERT INTO public.phara_quiet_prospective_epochs(delivery_epoch,server_scope,presence_incarnation,predecessor_event,predecessor_disposition,approval_nonce,actor_id,session_hash,session_epoch,authority_revision,challenge_hash,intent_hash,release_manifest_sha256,prior_writer_closure_sha256,policy_snapshot_sha256,approved_at,expires_at) VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,'unconfirmed',$5::uuid,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)",i.Binding.DeliveryEpoch,i.Binding.Scope,i.Binding.Incarnation,i.PredecessorEvent,i.ApprovalNonce,i.Actor,i.SessionHash[:],i.SessionEpoch,i.AuthorityRevision,challengeHash[:],intentHash[:],i.ReleaseDigest[:],i.ClosureDigest[:],d[:],at,i.ExpiresAt)
			if e!=nil||tag.RowsAffected()!=1{return errProspectivePolicy}
			// Still pending: no seed projection, fabricated receipt or commit.
			return nil
		}},nil
	})
	if e!=nil||result!=freshOwnerCommitted{return deny()}
	sig,e:=quietdelivery.SignProspectiveEpochApproval(seed,approval,c.OwnerKey);if e!=nil{return deny()}
	return approval,sig,nil
}

// Attach only a signed durable writer-prepared receipt before expiry.
// Revalidate live actor/session, exact pending row, closure and actual seed;
// owner map creation and commit CAS are one transaction. This is not a
// cross-DB commit: writer must still verify the signed owner commit separately.
func(s *Service) commitProspectiveEpochPlan(parent context.Context,c prospectiveEpochOwnerConfig,plan prospectiveOwnerEpochPlan,seed quietdelivery.ProspectiveFenceSeed,approval quietdelivery.ProspectiveEpochApproval,asig []byte,receipt quietdelivery.ProspectiveEpochReceipt,rsig []byte)(quietdelivery.ProspectiveEpochCommit,[]byte,error){
	deny:=func()(quietdelivery.ProspectiveEpochCommit,[]byte,error){return quietdelivery.ProspectiveEpochCommit{},nil,errProspectivePolicy}
	if s==nil||s.db==nil||approval.Binding!=plan.Binding||approval.ReleaseDigest!=c.ReleaseDigest{return deny()}
	skeleton,e:=c.seedSkeleton(seed.Binding);if e!=nil||skeleton.OwnerKey!=seed.OwnerKey||skeleton.WriterKey!=seed.WriterKey{return deny()}
	ctx,cancel:=context.WithTimeout(parent,freshOwnerWorkTimeout);defer cancel()
	var commit quietdelivery.ProspectiveEpochCommit
	e=pgx.BeginFunc(ctx,s.db,func(tx pgx.Tx)error{
		var sessionHash []byte;var now time.Time
		if e:=tx.QueryRow(ctx,"SELECT session_hash FROM public.phara_quiet_prospective_epochs WHERE delivery_epoch=$1::uuid",approval.Binding.DeliveryEpoch).Scan(&sessionHash);e!=nil{return e}
		f,e:=s.lockFreshOwnerIdentityForPurpose(ctx,tx,approval.Actor,sessionHash,false,plan.Purpose)
		if e!=nil||f.authority.scope!=approval.Binding.Scope||f.authority.incarnation!=approval.Binding.Incarnation||f.authority.epoch!=approval.SessionEpoch||f.authority.revision!=approval.AuthorityRevision{return errProspectivePolicy}
		if e=schema74.CheckOwnerTx(ctx,tx);e!=nil{return e}
		if _,e=tx.Exec(ctx,"SELECT pg_advisory_xact_lock(hashtextextended('phara:prospective-epoch:'||$1::text,0))",approval.Binding.Scope);e!=nil{return e}
		if e=tx.QueryRow(ctx,"SELECT clock_timestamp()").Scan(&now);e!=nil{return e}
		ah,e:=quietdelivery.VerifyProspectiveEpochApproval(seed,approval,asig,now);if e!=nil{return e}
		rh,e:=quietdelivery.VerifyProspectiveEpochReceipt(seed,approval,asig,receipt,rsig,now);if e!=nil{return e}
		ch,e:=plan.Verify(now);if e!=nil||ch!=approval.ClosureDigest{return errProspectivePolicy}
		var oldReceipt []byte;var committed *time.Time
		if e=tx.QueryRow(ctx,"SELECT writer_receipt_sha256,committed_at FROM public.phara_quiet_prospective_epochs WHERE delivery_epoch=$1::uuid AND server_scope=$2::uuid AND presence_incarnation=$3::uuid AND predecessor_event=$4::uuid AND predecessor_disposition='unconfirmed' AND approval_nonce=$5::uuid AND actor_id=$6 AND session_hash=$7 AND session_epoch=$8 AND authority_revision=$9 AND challenge_hash=$10 AND intent_hash=$11 AND release_manifest_sha256=$12 AND prior_writer_closure_sha256=$13 AND policy_snapshot_sha256=$14 AND approved_at=$15 AND expires_at=$16 AND retired_at IS NULL FOR UPDATE",approval.Binding.DeliveryEpoch,approval.Binding.Scope,approval.Binding.Incarnation,approval.PredecessorEvent,approval.ApprovalNonce,approval.Actor,sessionHash,approval.SessionEpoch,approval.AuthorityRevision,approval.ChallengeDigest[:],approval.IntentDigest[:],approval.ReleaseDigest[:],approval.ClosureDigest[:],approval.SeedDigest[:],approval.ApprovedAt,approval.ExpiresAt).Scan(&oldReceipt,&committed);e!=nil{return errProspectivePolicy}
		commit=quietdelivery.ProspectiveEpochCommit{Binding:approval.Binding,SeedDigest:approval.SeedDigest,ApprovalDigest:ah,ReceiptDigest:rh,ExpiresAt:approval.ExpiresAt}
		if committed!=nil{
			if !bytes.Equal(oldReceipt,rh[:]){return errProspectivePolicy}
			commit.CommittedAt=*committed;return nil
		}
		if oldReceipt!=nil{return errProspectivePolicy}
		actual,hash,e:=plan.Check(ctx,tx,true);if e!=nil||hash!=approval.ClosureDigest{return errProspectivePolicy}
		d,e:=actual.Digest();if e!=nil||d!=approval.SeedDigest{return errProspectivePolicy}
		var empty bool
		if e=tx.QueryRow(ctx,"SELECT NOT EXISTS(SELECT 1 FROM public.phara_quiet_prospective_policy_fences WHERE delivery_epoch=$1::uuid) AND NOT EXISTS(SELECT 1 FROM public.phara_quiet_prospective_fence_events WHERE delivery_epoch=$1::uuid) AND NOT EXISTS(SELECT 1 FROM public.phara_quiet_prospective_permit_epochs WHERE delivery_epoch=$1::uuid)",approval.Binding.DeliveryEpoch).Scan(&empty);e!=nil||!empty{return errProspectivePolicy}
		if e=tx.QueryRow(ctx,"SELECT clock_timestamp()").Scan(&now);e!=nil||!now.Before(approval.ExpiresAt)||now.Before(receipt.PreparedAt)||!now.Before(f.authority.expires){return errProspectivePolicy}
		for _,p:=range actual.Targets{
			tag,e:=tx.Exec(ctx,"INSERT INTO public.phara_quiet_prospective_policy_fences(delivery_epoch,recipient_id,generation,policy_binding_sha256,projected_at) VALUES($1::uuid,$2,1,$3,$4)",approval.Binding.DeliveryEpoch,p.Recipient,p.PolicyDigest[:],now)
			if e!=nil||tag.RowsAffected()!=1{return errProspectivePolicy}
		}
		tag,e:=tx.Exec(ctx,"UPDATE public.phara_quiet_prospective_epochs SET writer_receipt_sha256=$2,committed_at=$3 WHERE delivery_epoch=$1::uuid AND committed_at IS NULL AND writer_receipt_sha256 IS NULL AND retired_at IS NULL AND expires_at>$3",approval.Binding.DeliveryEpoch,rh[:],now)
		if e!=nil||tag.RowsAffected()!=1{return errProspectivePolicy}
		commit.CommittedAt=now;return nil
	})
	if e!=nil||ctx.Err()!=nil{return deny()}
	sig,e:=quietdelivery.SignProspectiveEpochCommit(seed,approval,asig,receipt,rsig,commit,c.OwnerKey);if e!=nil{return deny()}
	return commit,sig,nil
}
