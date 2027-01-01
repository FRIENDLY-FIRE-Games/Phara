package messenger

// Review-only writer terminal closure, preparation and final commit.
// No route, auto repair, seed from unknown state or delivery activation.
import(
	"bytes"
	"context"
	"crypto/ed25519"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/quietdelivery"
	"phara/internal/schema73"
)
type prospectiveEpochWriterConfig struct{
	Ring prospectiveRingAttemptConfig
	OwnerKey [32]byte
	ReceiptKey ed25519.PrivateKey
	ReleaseDigest [32]byte
}
func(c prospectiveEpochWriterConfig) binding()quietdelivery.ProspectiveFenceBinding{return quietdelivery.ProspectiveFenceBinding{Scope:c.Ring.Scope,Incarnation:c.Ring.Incarnation,DeliveryEpoch:c.Ring.DeliveryEpoch,WriterInstance:c.Ring.WriterInstance}}
func(c prospectiveEpochWriterConfig) seedValid(seed quietdelivery.ProspectiveFenceSeed)bool{return seed.Binding==c.binding()&&seed.OwnerKey==c.OwnerKey&&c.ReleaseDigest!=([32]byte{})&&(prospectiveFenceWriterConfig{Ring:c.Ring,Seed:seed,ReceiptKey:c.ReceiptKey}).valid()}
func(c prospectiveEpochWriterConfig) writerPublic()([32]byte,error){
	var pub [32]byte
	if len(c.ReceiptKey)!=ed25519.PrivateKeySize||!bytes.Equal(c.ReceiptKey,ed25519.NewKeyFromSeed(c.ReceiptKey.Seed()))||c.OwnerKey==([32]byte{})||c.ReleaseDigest==([32]byte{})||c.Ring.Tickets.Scope!=c.Ring.Scope||c.Ring.Tickets.Audience!="messenger"{return pub,errProspectiveFenceDelivery}
	copy(pub[:],c.ReceiptKey.Public().(ed25519.PublicKey))
	if pub==c.OwnerKey{return pub,errProspectiveFenceDelivery}
	keys:=[]ed25519.PublicKey{c.Ring.WitnessKey,c.Ring.PermitKey}
	for _,k:=range c.Ring.Tickets.Keys{keys=append(keys,k)}
	for _,k:=range keys{if len(k)!=32||bytes.Equal(k,pub[:])||bytes.Equal(k,c.OwnerKey[:]){return pub,errProspectiveFenceDelivery}}
	return pub,nil
}

// Exact terminal old context and global inbox event, no pending old receipt,
// no live old writer lease, no implicit conversion of unknown to open.
func lockProspectiveWriterClosure(ctx context.Context,tx pgx.Tx,c prospectiveEpochWriterConfig,priorInc,event string,generation int64,allowExactEpoch bool)([32]byte,error){
	var hash [32]byte
	b:=c.binding()
	if e:=schema73.CheckMessengerTx(ctx,tx,b.Scope);e!=nil{return hash,e}
	if _,e:=tx.Exec(ctx,"SELECT pg_advisory_xact_lock(hashtextextended('messenger:prospective-epoch:'||$1::text,0))",b.Scope);e!=nil{return hash,e}
	var raw []byte
	if e:=tx.QueryRow(ctx,"SELECT p.body_hash FROM public.messenger_draft_quiet_fence_context c JOIN public.messenger_draft_quiet_fence_inbox p ON p.event_id=c.event_id AND p.server_scope=c.server_scope AND p.incarnation=c.incarnation AND p.generation=c.global_generation WHERE c.singleton AND c.server_scope=$1::uuid AND c.incarnation=$2::uuid AND c.global_generation=$3 AND c.phase='unknown' AND p.event_id=$4::uuid AND p.kind='global' AND p.recipient_id=0 AND p.drain_state='unconfirmed' AND p.terminal_at IS NOT NULL FOR SHARE OF c,p",b.Scope,priorInc,generation,event).Scan(&raw);e!=nil||len(raw)!=32{return hash,errProspectiveFenceDelivery}
	copy(hash[:],raw)
	var closed bool
	if e:=tx.QueryRow(ctx,"SELECT NOT EXISTS(SELECT 1 FROM public.messenger_draft_quiet_fence_recipient WHERE phase<>'unknown') AND NOT EXISTS(SELECT 1 FROM public.messenger_draft_quiet_fence_inbox WHERE server_scope=$1::uuid AND drain_state='pending') AND NOT EXISTS(SELECT 1 FROM public.messenger_draft_quiet_receiver_leases WHERE state<>'closed') AND NOT EXISTS(SELECT 1 FROM public.messenger_quiet_prospective_epochs WHERE server_scope=$1::uuid AND (retired_at IS NULL OR predecessor_event=$2::uuid) AND NOT ($3 AND delivery_epoch=$4::uuid AND retired_at IS NULL))",b.Scope,event,allowExactEpoch,b.DeliveryEpoch).Scan(&closed);e!=nil||!closed||hash==([32]byte{}){return hash,errProspectiveFenceDelivery}
	return hash,nil
}
func(s Store) signProspectiveEpochClosureReview(parent context.Context,c prospectiveEpochWriterConfig,priorInc,event string,generation int64)(quietdelivery.ProspectiveEpochClosure,[]byte,error){
	deny:=func()(quietdelivery.ProspectiveEpochClosure,[]byte,error){return quietdelivery.ProspectiveEpochClosure{},nil,errProspectiveFenceDelivery}
	pub,e:=c.writerPublic();if e!=nil||s.DB==nil||s.Scope!=c.Ring.Scope{return deny()}
	ctx,cancel:=context.WithTimeout(parent,2*time.Second);defer cancel()
	var closure quietdelivery.ProspectiveEpochClosure;var sig []byte
	e=pgx.BeginFunc(ctx,s.DB,func(tx pgx.Tx)error{
		h,e:=lockProspectiveWriterClosure(ctx,tx,c,priorInc,event,generation,false);if e!=nil{return e}
		var now time.Time;if e=tx.QueryRow(ctx,"SELECT clock_timestamp()").Scan(&now);e!=nil{return e}
		closure=quietdelivery.ProspectiveEpochClosure{Binding:c.binding(),ReleaseDigest:c.ReleaseDigest,PriorIncarnation:priorInc,PredecessorEvent:event,PriorGeneration:generation,PriorBodyDigest:h,ObservedAt:now,ExpiresAt:now.Add(quietdelivery.ProspectiveEpochTTL)}
		sig,e=quietdelivery.SignProspectiveEpochClosure(closure,c.ReceiptKey,pub);return e
	})
	if e!=nil||ctx.Err()!=nil{return deny()}
	return closure,sig,nil
}

type prospectiveWriterEpochRow struct{
	Prepared,Expires time.Time
	Commit []byte
	Committed *time.Time
}
func readProspectiveWriterEpoch(ctx context.Context,tx pgx.Tx,a quietdelivery.ProspectiveEpochApproval,approvalHash [32]byte)(prospectiveWriterEpochRow,error){
	var r prospectiveWriterEpochRow
	e:=tx.QueryRow(ctx,"SELECT prepared_at,expires_at,owner_commit_sha256,committed_at FROM public.messenger_quiet_prospective_epochs WHERE delivery_epoch=$1::uuid AND server_scope=$2::uuid AND presence_incarnation=$3::uuid AND predecessor_event=$4::uuid AND predecessor_disposition='unconfirmed' AND approval_nonce=$5::uuid AND owner_approval_sha256=$6 AND release_manifest_sha256=$7 AND prior_writer_closure_sha256=$8 AND policy_snapshot_sha256=$9 AND writer_instance=$10::uuid AND expires_at=$11 AND retired_at IS NULL FOR UPDATE",a.Binding.DeliveryEpoch,a.Binding.Scope,a.Binding.Incarnation,a.PredecessorEvent,a.ApprovalNonce,approvalHash[:],a.ReleaseDigest[:],a.ClosureDigest[:],a.SeedDigest[:],a.Binding.WriterInstance,a.ExpiresAt).Scan(&r.Prepared,&r.Expires,&r.Commit,&r.Committed)
	return r,e
}
func verifyProspectivePreparedSeed(ctx context.Context,tx pgx.Tx,seed quietdelivery.ProspectiveFenceSeed)error{
	rows,e:=tx.Query(ctx,"SELECT recipient_id,generation,policy_binding_sha256,phase FROM public.messenger_quiet_prospective_policy_fences WHERE delivery_epoch=$1::uuid ORDER BY recipient_id FOR SHARE",seed.Binding.DeliveryEpoch)
	if e!=nil{return e}
	i:=0
	for rows.Next(){var id,g int64;var h []byte;var phase string;if e=rows.Scan(&id,&g,&h,&phase);e!=nil||i>=len(seed.Targets)||seed.Targets[i].Recipient!=id||g!=1||phase!="current"||!bytes.Equal(h,seed.Targets[i].PolicyDigest[:]){rows.Close();return errProspectiveFenceDelivery};i++}
	e=rows.Err();rows.Close();if e!=nil||i!=len(seed.Targets){return errProspectiveFenceDelivery}
	var empty bool
	if e=tx.QueryRow(ctx,"SELECT NOT EXISTS(SELECT 1 FROM public.messenger_quiet_prospective_fence_events WHERE delivery_epoch=$1::uuid) AND NOT EXISTS(SELECT 1 FROM public.messenger_quiet_prospective_attempts WHERE delivery_epoch=$1::uuid)",seed.Binding.DeliveryEpoch).Scan(&empty);e!=nil||!empty{return errProspectiveFenceDelivery}
	return nil
}

// Server-selected plan, not an external switch that can bypass legacy proof.
type prospectiveWriterEpochPlan struct{
	Binding quietdelivery.ProspectiveFenceBinding
	Predecessor string
	ReleaseDigest [32]byte
	Check func(context.Context,pgx.Tx,quietdelivery.ProspectiveFenceSeed,quietdelivery.ProspectiveEpochApproval,[]byte)([32]byte,error)
	BeforePrepare func(context.Context,pgx.Tx,quietdelivery.ProspectiveEpochApproval,[32]byte,time.Time)error
}
func terminalWriterEpochPlan(c prospectiveEpochWriterConfig,closure quietdelivery.ProspectiveEpochClosure,csig []byte)prospectiveWriterEpochPlan{
	return prospectiveWriterEpochPlan{Binding:closure.Binding,Predecessor:closure.PredecessorEvent,ReleaseDigest:closure.ReleaseDigest,
		Check:func(ctx context.Context,tx pgx.Tx,seed quietdelivery.ProspectiveFenceSeed,_ quietdelivery.ProspectiveEpochApproval,_ []byte)([32]byte,error){
			h,e:=lockProspectiveWriterClosure(ctx,tx,c,closure.PriorIncarnation,closure.PredecessorEvent,closure.PriorGeneration,true);if e!=nil||h!=closure.PriorBodyDigest{return [32]byte{},errProspectiveFenceDelivery}
			var now time.Time;if e=tx.QueryRow(ctx,"SELECT clock_timestamp()").Scan(&now);e!=nil{return [32]byte{},e}
			return quietdelivery.VerifyProspectiveEpochClosure(closure,csig,seed.WriterKey,now)
		},
	}
}
func(s Store) prepareProspectiveWriterEpochReview(parent context.Context,c prospectiveEpochWriterConfig,seed quietdelivery.ProspectiveFenceSeed,closure quietdelivery.ProspectiveEpochClosure,csig []byte,a quietdelivery.ProspectiveEpochApproval,asig []byte)(quietdelivery.ProspectiveEpochReceipt,[]byte,error){
	return s.prepareProspectiveWriterEpochPlan(parent,c,seed,terminalWriterEpochPlan(c,closure,csig),a,asig)
}
func(s Store) commitProspectiveWriterEpochReview(parent context.Context,c prospectiveEpochWriterConfig,seed quietdelivery.ProspectiveFenceSeed,closure quietdelivery.ProspectiveEpochClosure,csig []byte,a quietdelivery.ProspectiveEpochApproval,asig []byte,r quietdelivery.ProspectiveEpochReceipt,rsig []byte,commit quietdelivery.ProspectiveEpochCommit,commitSig []byte)error{
	return s.commitProspectiveWriterEpochPlan(parent,c,seed,terminalWriterEpochPlan(c,closure,csig),a,asig,r,rsig,commit,commitSig)
}
// Signed approval and exact current old closure can create a pending writer
// epoch. Exact duplicate reconstructs the same durable receipt; no row is
// assumed current until separately verified owner commit.
func(s Store) prepareProspectiveWriterEpochPlan(parent context.Context,c prospectiveEpochWriterConfig,seed quietdelivery.ProspectiveFenceSeed,plan prospectiveWriterEpochPlan,a quietdelivery.ProspectiveEpochApproval,asig []byte)(quietdelivery.ProspectiveEpochReceipt,[]byte,error){
	deny:=func()(quietdelivery.ProspectiveEpochReceipt,[]byte,error){return quietdelivery.ProspectiveEpochReceipt{},nil,errProspectiveFenceDelivery}
	if s.DB==nil||s.Scope!=c.Ring.Scope||!c.seedValid(seed)||plan.Binding!=seed.Binding||plan.Predecessor!=a.PredecessorEvent||plan.ReleaseDigest!=c.ReleaseDigest||a.ReleaseDigest!=c.ReleaseDigest{return deny()}
	ctx,cancel:=context.WithTimeout(parent,2*time.Second);defer cancel()
	var receipt quietdelivery.ProspectiveEpochReceipt;var sig []byte
	e:=pgx.BeginFunc(ctx,s.DB,func(tx pgx.Tx)error{
		ch,e:=plan.Check(ctx,tx,seed,a,asig);if e!=nil||ch!=a.ClosureDigest{return errProspectiveFenceDelivery}
		var now time.Time;if e=tx.QueryRow(ctx,"SELECT clock_timestamp()").Scan(&now);e!=nil{return e}
		ah,e:=quietdelivery.VerifyProspectiveEpochApproval(seed,a,asig,now);if e!=nil{return e}
		var exists bool
		if e=tx.QueryRow(ctx,"SELECT EXISTS(SELECT 1 FROM public.messenger_quiet_prospective_epochs WHERE delivery_epoch=$1::uuid)",a.Binding.DeliveryEpoch).Scan(&exists);e!=nil{return e}
		at:=now
		if exists{
			r,e:=readProspectiveWriterEpoch(ctx,tx,a,ah);if e!=nil||r.Committed!=nil||r.Commit!=nil{return errProspectiveFenceDelivery}
			at=r.Prepared
		}else{
			if plan.BeforePrepare!=nil{if e:=plan.BeforePrepare(ctx,tx,a,ah,at);e!=nil{return e}}
			tag,e:=tx.Exec(ctx,"INSERT INTO public.messenger_quiet_prospective_epochs(delivery_epoch,server_scope,presence_incarnation,predecessor_event,predecessor_disposition,approval_nonce,owner_approval_sha256,release_manifest_sha256,prior_writer_closure_sha256,policy_snapshot_sha256,writer_instance,prepared_at,expires_at) VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,'unconfirmed',$5::uuid,$6,$7,$8,$9,$10::uuid,$11,$12)",a.Binding.DeliveryEpoch,a.Binding.Scope,a.Binding.Incarnation,a.PredecessorEvent,a.ApprovalNonce,ah[:],a.ReleaseDigest[:],a.ClosureDigest[:],a.SeedDigest[:],a.Binding.WriterInstance,at,a.ExpiresAt)
			if e!=nil||tag.RowsAffected()!=1{return errProspectiveFenceDelivery}
			for _,p:=range seed.Targets{tag,e=tx.Exec(ctx,"INSERT INTO public.messenger_quiet_prospective_policy_fences(delivery_epoch,recipient_id,generation,policy_binding_sha256,phase,projected_at) VALUES($1::uuid,$2,1,$3,'current',$4)",a.Binding.DeliveryEpoch,p.Recipient,p.PolicyDigest[:],at);if e!=nil||tag.RowsAffected()!=1{return errProspectiveFenceDelivery}}
		}
		if e=verifyProspectivePreparedSeed(ctx,tx,seed);e!=nil{return e}
		receipt=quietdelivery.ProspectiveEpochReceipt{Binding:a.Binding,SeedDigest:a.SeedDigest,ApprovalDigest:ah,PreparedAt:at,ExpiresAt:a.ExpiresAt}
		sig,e=quietdelivery.SignProspectiveEpochReceipt(seed,a,asig,receipt,c.ReceiptKey);return e
	})
	if e!=nil||ctx.Err()!=nil{return deny()}
	return receipt,sig,nil
}

func(s Store) commitProspectiveWriterEpochPlan(parent context.Context,c prospectiveEpochWriterConfig,seed quietdelivery.ProspectiveFenceSeed,plan prospectiveWriterEpochPlan,a quietdelivery.ProspectiveEpochApproval,asig []byte,r quietdelivery.ProspectiveEpochReceipt,rsig []byte,commit quietdelivery.ProspectiveEpochCommit,commitSig []byte)error{
	if s.DB==nil||s.Scope!=c.Ring.Scope||!c.seedValid(seed)||plan.Binding!=seed.Binding||plan.ReleaseDigest!=c.ReleaseDigest||plan.Predecessor!=a.PredecessorEvent||a.ReleaseDigest!=c.ReleaseDigest{return errProspectiveFenceDelivery}
	ctx,cancel:=context.WithTimeout(parent,2*time.Second);defer cancel()
	return pgx.BeginFunc(ctx,s.DB,func(tx pgx.Tx)error{
		ch,e:=plan.Check(ctx,tx,seed,a,asig);if e!=nil||ch!=a.ClosureDigest{return errProspectiveFenceDelivery}
		var now time.Time;if e=tx.QueryRow(ctx,"SELECT clock_timestamp()").Scan(&now);e!=nil{return e}
		ah,e:=quietdelivery.VerifyProspectiveEpochApproval(seed,a,asig,now);if e!=nil{return e}
		hash,e:=quietdelivery.VerifyProspectiveEpochCommit(seed,a,asig,r,rsig,commit,commitSig,now);if e!=nil{return e}
		row,e:=readProspectiveWriterEpoch(ctx,tx,a,ah);if e!=nil||!row.Prepared.Equal(r.PreparedAt)||!row.Expires.Equal(r.ExpiresAt){return errProspectiveFenceDelivery}
		if row.Committed!=nil{
			if bytes.Equal(row.Commit,hash[:]){return nil}
			return errProspectiveFenceDelivery
		}
		if row.Commit!=nil{return errProspectiveFenceDelivery}
		if e=verifyProspectivePreparedSeed(ctx,tx,seed);e!=nil{return e}
		tag,e:=tx.Exec(ctx,"UPDATE public.messenger_quiet_prospective_epochs SET owner_commit_sha256=$2,committed_at=$3 WHERE delivery_epoch=$1::uuid AND owner_commit_sha256 IS NULL AND committed_at IS NULL AND retired_at IS NULL AND expires_at>$3",a.Binding.DeliveryEpoch,hash[:],now)
		if e!=nil||tag.RowsAffected()!=1{return errProspectiveFenceDelivery}
		return nil
	})
}
