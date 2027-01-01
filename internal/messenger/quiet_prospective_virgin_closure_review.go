package messenger

// First-time writer closure: verify every legacy authority inventory empty,
// issue a distinct signed absence proof, then require a fresh authenticated
// owner approval before creating a genuine terminal closure + pending epoch.
// Nothing is described as previous dispatch, app ACK or old delivery.
import(
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
	"phara/internal/quietdelivery"
	"phara/internal/schema73"
)
const writerVirginLocks="LOCK TABLE public.messenger_draft_quiet_fence_context, public.messenger_draft_quiet_fence_expected, public.messenger_draft_quiet_fence_inbox, public.messenger_draft_quiet_fence_nonces, public.messenger_draft_quiet_fence_recipient, public.messenger_draft_quiet_receiver_leases, public.messenger_draft_quiet_writer_claims, public.messenger_quiet_prospective_attempts, public.messenger_quiet_prospective_epochs, public.messenger_quiet_prospective_fence_events, public.messenger_quiet_prospective_policy_fences IN SHARE ROW EXCLUSIVE MODE"
const writerVirginNoOtherAuthority="SELECT NOT EXISTS(SELECT 1 FROM public.messenger_draft_quiet_fence_expected) AND NOT EXISTS(SELECT 1 FROM public.messenger_draft_quiet_fence_nonces) AND NOT EXISTS(SELECT 1 FROM public.messenger_draft_quiet_fence_recipient) AND NOT EXISTS(SELECT 1 FROM public.messenger_draft_quiet_receiver_leases) AND NOT EXISTS(SELECT 1 FROM public.messenger_draft_quiet_writer_claims)"
const writerVirginEmpty="SELECT NOT EXISTS(SELECT 1 FROM public.messenger_draft_quiet_fence_context) AND NOT EXISTS(SELECT 1 FROM public.messenger_draft_quiet_fence_inbox) AND NOT EXISTS(SELECT 1 FROM public.messenger_quiet_prospective_epochs) AND NOT EXISTS(SELECT 1 FROM public.messenger_quiet_prospective_policy_fences) AND NOT EXISTS(SELECT 1 FROM public.messenger_quiet_prospective_fence_events) AND NOT EXISTS(SELECT 1 FROM public.messenger_quiet_prospective_attempts)"
func lockVirginWriterInventory(ctx context.Context,tx pgx.Tx,c prospectiveEpochWriterConfig)error{
	if e:=schema73.CheckMessengerTx(ctx,tx,c.Ring.Scope);e!=nil{return e}
	if _,e:=tx.Exec(ctx,"SELECT pg_advisory_xact_lock(hashtextextended('messenger:prospective-epoch:'||$1::text,0))",c.Ring.Scope);e!=nil{return e}
	if _,e:=tx.Exec(ctx,writerVirginLocks);e!=nil{return e}
	var clean bool
	if e:=tx.QueryRow(ctx,writerVirginNoOtherAuthority).Scan(&clean);e!=nil||!clean{return errProspectiveFenceDelivery}
	return nil
}
func(s Store) signProspectiveVirginWriterAbsenceReview(parent context.Context,c prospectiveEpochWriterConfig)(quietdelivery.ProspectiveVirginClosureProof,[]byte,error){
	deny:=func()(quietdelivery.ProspectiveVirginClosureProof,[]byte,error){return quietdelivery.ProspectiveVirginClosureProof{},nil,errProspectiveFenceDelivery}
	pub,e:=c.writerPublic();if e!=nil||s.DB==nil||s.Scope!=c.Ring.Scope{return deny()}
	ctx,cancel:=context.WithTimeout(parent,2*time.Second);defer cancel()
	var p quietdelivery.ProspectiveVirginClosureProof;var sig []byte
	e=pgx.BeginFunc(ctx,s.DB,func(tx pgx.Tx)error{
		if e:=lockVirginWriterInventory(ctx,tx,c);e!=nil{return e}
		var clean bool;if e:=tx.QueryRow(ctx,writerVirginEmpty).Scan(&clean);e!=nil||!clean{return errProspectiveFenceDelivery}
		var now time.Time;if e:=tx.QueryRow(ctx,"SELECT clock_timestamp()").Scan(&now);e!=nil{return e}
		p=quietdelivery.ProspectiveVirginClosureProof{Binding:c.binding(),ReleaseDigest:c.ReleaseDigest,ClosureIncarnation:platform.RandomID(),ClosureEvent:platform.RandomID(),ObservedAt:now,ExpiresAt:now.Add(quietdelivery.ProspectiveEpochTTL)}
		sig,e=quietdelivery.SignProspectiveVirginClosure(p,c.ReceiptKey,pub);return e
	})
	if e!=nil||ctx.Err()!=nil{return deny()}
	return p,sig,nil
}

func lockProspectiveVirginWriter(ctx context.Context,tx pgx.Tx,c prospectiveEpochWriterConfig,p quietdelivery.ProspectiveVirginClosureProof,psig []byte,seed quietdelivery.ProspectiveFenceSeed,a quietdelivery.ProspectiveEpochApproval,asig []byte)([32]byte,error){
	var zero [32]byte
	if !c.seedValid(seed)||p.Binding!=seed.Binding||a.Binding!=p.Binding||a.PredecessorEvent!=p.ClosureEvent||p.ReleaseDigest!=c.ReleaseDigest||a.ReleaseDigest!=c.ReleaseDigest{return zero,errProspectiveFenceDelivery}
	if e:=lockVirginWriterInventory(ctx,tx,c);e!=nil{return zero,e}
	var now time.Time;if e:=tx.QueryRow(ctx,"SELECT clock_timestamp()").Scan(&now);e!=nil{return zero,e}
	h,e:=quietdelivery.VerifyProspectiveVirginClosure(p,psig,seed.WriterKey,now);if e!=nil||h!=a.ClosureDigest{return zero,errProspectiveFenceDelivery}
	ah,e:=quietdelivery.VerifyProspectiveEpochApproval(seed,a,asig,now);if e!=nil{return zero,e}
	body,e:=quietdelivery.ProspectiveVirginClosureBodyDigest(h,ah);if e!=nil{return zero,e}
	var count int64
	if e=tx.QueryRow(ctx,"SELECT count(*) FROM public.messenger_quiet_prospective_epochs").Scan(&count);e!=nil{return zero,e}
	var clean bool
	switch count{
	case 0:
		if e=tx.QueryRow(ctx,writerVirginEmpty).Scan(&clean);e!=nil||!clean{return zero,errProspectiveFenceDelivery}
	case 1:
		// Exact single genuine closure acceptance, associated with exactly
		// this prepared/committed epoch. Never re-associate a restored or
		// historical row or silently replace a closure.
		if e=tx.QueryRow(ctx,"SELECT (SELECT count(*)=1 AND bool_and(singleton AND server_scope=$1::uuid AND incarnation=$2::uuid AND global_generation=1 AND phase='unknown' AND event_id=$3::uuid) FROM public.messenger_draft_quiet_fence_context) AND (SELECT count(*)=1 AND bool_and(event_id=$3::uuid AND server_scope=$1::uuid AND incarnation=$2::uuid AND kind='global' AND recipient_id=0 AND generation=1 AND body_hash=$4 AND deadline=received_at AND terminal_at=received_at AND drain_state='unconfirmed' AND required=0 AND acknowledged=0) FROM public.messenger_draft_quiet_fence_inbox) AND (SELECT count(*)=1 AND bool_and(delivery_epoch=$5::uuid AND server_scope=$1::uuid AND presence_incarnation=$6::uuid AND predecessor_event=$3::uuid AND predecessor_disposition='unconfirmed' AND owner_approval_sha256=$7 AND prior_writer_closure_sha256=$8 AND release_manifest_sha256=$9 AND writer_instance=$10::uuid AND retired_at IS NULL) FROM public.messenger_quiet_prospective_epochs)",p.Binding.Scope,p.ClosureIncarnation,p.ClosureEvent,body[:],p.Binding.DeliveryEpoch,p.Binding.Incarnation,ah[:],h[:],c.ReleaseDigest[:],p.Binding.WriterInstance).Scan(&clean);e!=nil||!clean{return zero,errProspectiveFenceDelivery}
	default:return zero,errProspectiveFenceDelivery
	}
	return h,nil
}
func virginWriterEpochPlan(c prospectiveEpochWriterConfig,p quietdelivery.ProspectiveVirginClosureProof,psig []byte)prospectiveWriterEpochPlan{
	return prospectiveWriterEpochPlan{Binding:p.Binding,Predecessor:p.ClosureEvent,ReleaseDigest:p.ReleaseDigest,
		Check:func(ctx context.Context,tx pgx.Tx,seed quietdelivery.ProspectiveFenceSeed,a quietdelivery.ProspectiveEpochApproval,asig []byte)([32]byte,error){return lockProspectiveVirginWriter(ctx,tx,c,p,psig,seed,a,asig)},
		BeforePrepare:func(ctx context.Context,tx pgx.Tx,a quietdelivery.ProspectiveEpochApproval,ah [32]byte,at time.Time)error{
			body,e:=quietdelivery.ProspectiveVirginClosureBodyDigest(a.ClosureDigest,ah);if e!=nil{return e}
			tag,e:=tx.Exec(ctx,"INSERT INTO public.messenger_draft_quiet_fence_inbox(event_id,server_scope,incarnation,kind,recipient_id,generation,body_hash,received_at,deadline,drain_state,required,acknowledged,terminal_at) VALUES($1::uuid,$2::uuid,$3::uuid,'global',0,1,$4,$5,$5,'unconfirmed',0,0,$5)",p.ClosureEvent,p.Binding.Scope,p.ClosureIncarnation,body[:],at)
			if e!=nil||tag.RowsAffected()!=1{return errProspectiveFenceDelivery}
			tag,e=tx.Exec(ctx,"INSERT INTO public.messenger_draft_quiet_fence_context(singleton,server_scope,incarnation,global_generation,phase,event_id) VALUES(true,$1::uuid,$2::uuid,1,'unknown',$3::uuid)",p.Binding.Scope,p.ClosureIncarnation,p.ClosureEvent)
			if e!=nil||tag.RowsAffected()!=1{return errProspectiveFenceDelivery};return nil
		},
	}
}
func(s Store) prepareProspectiveVirginWriterEpochReview(ctx context.Context,c prospectiveEpochWriterConfig,seed quietdelivery.ProspectiveFenceSeed,p quietdelivery.ProspectiveVirginClosureProof,psig []byte,a quietdelivery.ProspectiveEpochApproval,asig []byte)(quietdelivery.ProspectiveEpochReceipt,[]byte,error){
	return s.prepareProspectiveWriterEpochPlan(ctx,c,seed,virginWriterEpochPlan(c,p,psig),a,asig)
}
func(s Store) commitProspectiveVirginWriterEpochReview(ctx context.Context,c prospectiveEpochWriterConfig,seed quietdelivery.ProspectiveFenceSeed,p quietdelivery.ProspectiveVirginClosureProof,psig []byte,a quietdelivery.ProspectiveEpochApproval,asig []byte,r quietdelivery.ProspectiveEpochReceipt,rsig []byte,commit quietdelivery.ProspectiveEpochCommit,commitSig []byte)error{
	return s.commitProspectiveWriterEpochPlan(ctx,c,seed,virginWriterEpochPlan(c,p,psig),a,asig,r,rsig,commit,commitSig)
}
