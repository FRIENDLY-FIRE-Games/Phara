package auth

// Review-only owner transactions. No route, publisher, epoch creator, receipt
// signer or normal-runtime caller. An existing committed epoch and exact map
// must already exist. Never infer approval from a generation or a receipt hash.
import (
	"bytes"
	"context"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
	"phara/internal/presence"
	"phara/internal/schema73"
)

type prospectiveMutationBinding struct {
	Scope, Incarnation, DeliveryEpoch string
}

type prospectiveRecipientExpectation struct {
	GlobalGeneration, RecipientGeneration int64
	GlobalVersion, PersonalVersion, AvailabilityRevision int64
}

type prospectiveGlobalExpectation struct {
	Generation, Version int64
}

// Immutable outbox body, distinct from the policy digest and from any future
// signed transport envelope/receipt. DB time is normalized to UTC microseconds.
type prospectivePolicyFenceEvent struct {
	Scope, Incarnation, DeliveryEpoch, EventID string
	Recipient, Generation int64
	PolicyDigest [32]byte
	OccurredAt time.Time
}

func prospectiveFenceEventDigest(e prospectivePolicyFenceEvent) ([32]byte, error) {
	if !platform.ValidID(e.Scope) || !platform.ValidID(e.Incarnation) || !platform.ValidID(e.DeliveryEpoch) || !platform.ValidID(e.EventID) || e.DeliveryEpoch == e.Incarnation || e.EventID == e.DeliveryEpoch || e.Recipient < 0 || e.Generation <= 1 || e.PolicyDigest == ([32]byte{}) || e.OccurredAt.IsZero() {
		return [32]byte{}, errProspectivePolicy
	}
	e.OccurredAt = e.OccurredAt.UTC().Truncate(time.Microsecond)
	return prospectivePolicyDigest("phara-prospective-quiet-fence-event-v1", e)
}

// Verify the current target, including its latest immutable event when the
// map has already advanced. A separately approved initial mapping starts at
// generation 1 and has no event. No map is created here. Caller holds the
// epoch lock and actual policy locks; map order is global then recipient.
func lockProspectiveMutationFence(ctx context.Context, tx pgx.Tx, b prospectiveMutationBinding, recipient, generation int64, digest [32]byte, exclusive bool) (time.Time, error) {
	var zero time.Time
	if generation <= 0 || recipient < 0 || digest == ([32]byte{}) {
		return zero, errProspectivePolicy
	}
	q := "SELECT generation,policy_binding_sha256,projected_at FROM public.phara_quiet_prospective_policy_fences WHERE delivery_epoch=$1::uuid AND recipient_id=$2 FOR SHARE"
	if exclusive {
		q = "SELECT generation,policy_binding_sha256,projected_at FROM public.phara_quiet_prospective_policy_fences WHERE delivery_epoch=$1::uuid AND recipient_id=$2 FOR UPDATE"
	}
	var actual int64
	var raw []byte
	var at time.Time
	if e := tx.QueryRow(ctx, q, b.DeliveryEpoch, recipient).Scan(&actual, &raw, &at); e != nil || actual != generation || !bytes.Equal(raw, digest[:]) || at.IsZero() {
		return zero, errProspectivePolicy
	}
	var count, oldest, newest int64
	if e := tx.QueryRow(ctx, "SELECT count(*),COALESCE(min(generation),0),COALESCE(max(generation),0) FROM public.phara_quiet_prospective_fence_events WHERE delivery_epoch=$1::uuid AND recipient_id=$2", b.DeliveryEpoch, recipient).Scan(&count,&oldest,&newest); e != nil {
		return zero, errProspectivePolicy
	}
	if generation == 1 {
		if count != 0 || oldest != 0 || newest != 0 { return zero, errProspectivePolicy }
		return at, nil
	}
	if count != generation-1 || oldest != 2 || newest != generation {
		return zero, errProspectivePolicy
	}
	event := prospectivePolicyFenceEvent{Scope:b.Scope, Incarnation:b.Incarnation, DeliveryEpoch:b.DeliveryEpoch, Recipient:recipient, Generation:generation, PolicyDigest:digest}
	var storedPolicy, storedEvent []byte
	if e := tx.QueryRow(ctx, "SELECT event_id::text,policy_binding_sha256,event_sha256,occurred_at FROM public.phara_quiet_prospective_fence_events WHERE delivery_epoch=$1::uuid AND recipient_id=$2 AND generation=$3 FOR SHARE", b.DeliveryEpoch, recipient, generation).Scan(&event.EventID,&storedPolicy,&storedEvent,&event.OccurredAt); e != nil || !bytes.Equal(storedPolicy,digest[:]) || !event.OccurredAt.Equal(at) {
		return zero, errProspectivePolicy
	}
	want,e := prospectiveFenceEventDigest(event)
	if e != nil || !bytes.Equal(storedEvent,want[:]) {
		return zero, errProspectivePolicy
	}
	return at,nil
}

func advanceProspectiveMutationFence(ctx context.Context, tx pgx.Tx, b prospectiveMutationBinding, recipient, generation int64, prior, next [32]byte, priorAt time.Time) error {
	if generation <= 0 || generation == math.MaxInt64 || prior == next || next == ([32]byte{}) {
		return errProspectivePolicy
	}
	event := prospectivePolicyFenceEvent{Scope:b.Scope,Incarnation:b.Incarnation,DeliveryEpoch:b.DeliveryEpoch,EventID:platform.RandomID(),Recipient:recipient,Generation:generation+1,PolicyDigest:next}
	if e := tx.QueryRow(ctx,"SELECT clock_timestamp()").Scan(&event.OccurredAt); e != nil || event.OccurredAt.Before(priorAt) {
		return errProspectivePolicy
	}
	digest,e := prospectiveFenceEventDigest(event)
	if e != nil { return e }
	tag,e := tx.Exec(ctx, "UPDATE public.phara_quiet_prospective_policy_fences SET generation=$4,policy_binding_sha256=$5,projected_at=$6 WHERE delivery_epoch=$1::uuid AND recipient_id=$2 AND generation=$3 AND policy_binding_sha256=$7 AND projected_at=$8", b.DeliveryEpoch,recipient,generation,event.Generation,next[:],event.OccurredAt,prior[:],priorAt)
	if e != nil || tag.RowsAffected()!=1 {return errProspectivePolicy}
	// Deliberately omit received_at and writer_receipt_sha256. An immutable
	// effect is recorded but not transmitted and never claims writer ACK.
	tag,e=tx.Exec(ctx,"INSERT INTO public.phara_quiet_prospective_fence_events(event_id,delivery_epoch,recipient_id,generation,policy_binding_sha256,event_sha256,occurred_at) VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,$7)",event.EventID,b.DeliveryEpoch,recipient,event.Generation,next[:],digest[:],event.OccurredAt)
	if e!=nil || tag.RowsAffected()!=1 {return errProspectivePolicy}
	return nil
}

// Admit the exact measured catalogue and existing committed epoch. Do not
// derive or create epoch approval here; its receipt must have been verified
// separately when committed. Refuse an all-zero receipt and unknown epoch.
func admitProspectiveMutation(ctx context.Context,tx pgx.Tx,b prospectiveMutationBinding)error {
	if e:=schema73.CheckOwnerTx(ctx,tx);e!=nil{return errProspectivePolicy}
	if e:=lockProspectiveEpochActual(ctx,tx,b.Scope,b.Incarnation,b.DeliveryEpoch);e!=nil{return e}
	var current bool
	if e:=tx.QueryRow(ctx,"SELECT true FROM public.phara_quiet_prospective_epochs e JOIN public.phara_draft_quiet_fence_outbox p ON p.event_id=e.predecessor_event WHERE e.delivery_epoch=$1::uuid AND e.server_scope=$2::uuid AND e.presence_incarnation=$3::uuid AND e.retired_at IS NULL AND e.committed_at IS NOT NULL AND e.writer_receipt_sha256<>decode(repeat('00',32),'hex') AND e.predecessor_disposition='unconfirmed' AND p.server_scope=e.server_scope AND p.drain_state='unconfirmed' AND p.drain_terminal_at IS NOT NULL FOR SHARE OF p",b.DeliveryEpoch,b.Scope,b.Incarnation).Scan(&current);e!=nil||!current{return errProspectivePolicy}
	return nil
}

func lockProspectiveRecipientMutation(ctx context.Context,tx pgx.Tx,b prospectiveMutationBinding,account int64,sessionHash []byte,w prospectiveRecipientExpectation)(prospectivePolicySnapshot,presenceOwnerIdentity,time.Time,error){
	var p prospectivePolicySnapshot
	var f presenceOwnerIdentity
	var at time.Time
	if e:=admitProspectiveMutation(ctx,tx,b);e!=nil{return p,f,at,e}
	var e error
	p,e=lockProspectivePolicyCurrent(ctx,tx,b.Scope,b.Incarnation,b.DeliveryEpoch,account)
	if e!=nil{return p,f,at,e}
	if p.GlobalGeneration!=w.GlobalGeneration||p.RecipientGeneration!=w.RecipientGeneration||p.Global.Version!=w.GlobalVersion||p.Recipient.PersonalVersion!=w.PersonalVersion||p.Recipient.AvailabilityRevision!=w.AvailabilityRevision{return p,f,at,errProspectivePolicy}
	// Current read already locked the exclusive account, global and actual
	// personal/choice rows. Validate global map then upgrade recipient map;
	// same-recipient mutators are serialized by the account lock.
	if _,e=lockProspectiveMutationFence(ctx,tx,b,0,p.GlobalGeneration,p.GlobalDigest,false);e!=nil{return p,f,at,e}
	at,e=lockProspectiveMutationFence(ctx,tx,b,account,p.RecipientGeneration,p.RecipientDigest,true)
	if e!=nil{return p,f,at,e}
	f,e=lockPresenceReviewIdentity(ctx,tx,account,sessionHash)
	if e!=nil||f.proof.Binding.Scope!=b.Scope||f.proof.Binding.Incarnation!=b.Incarnation{return p,f,at,errProspectivePolicy}
	return p,f,at,nil
}

func mutateProspectiveRecipientPolicyTx(ctx context.Context,tx pgx.Tx,b prospectiveMutationBinding,account int64,sessionHash []byte,w prospectiveRecipientExpectation,overridden bool,schedule prospectiveSchedule)error{
	if !schedule.valid()||(!overridden&&schedule.Enabled){return errProspectivePolicy}
	p,f,at,e:=lockProspectiveRecipientMutation(ctx,tx,b,account,sessionHash,w)
	if e!=nil{return e}
	if p.Global.Mandatory{return errProspectivePolicy}
	r:=p.Recipient
	if r.Overridden==overridden&&r.Schedule==schedule{return presenceReviewIdentityStillCurrent(ctx,tx,f)}
	if r.PersonalVersion==math.MaxInt64{return errProspectivePolicy}
	r.PersonalVersion++
	r.Overridden,r.Schedule=overridden,schedule
	if p.Recipient.PersonalVersion==0{
		tag,e:=tx.Exec(ctx,"INSERT INTO public.phara_draft_notification_quiet_preferences(account_id,version,overridden,enabled,zone,start_minute,end_minute) VALUES($1,$2,$3,$4,$5,$6,$7)",account,r.PersonalVersion,overridden,schedule.Enabled,schedule.Zone,schedule.Start,schedule.End)
		if e!=nil||tag.RowsAffected()!=1{return errProspectivePolicy}
	}else{
		tag,e:=tx.Exec(ctx,"UPDATE public.phara_draft_notification_quiet_preferences SET version=$2,overridden=$3,enabled=$4,zone=$5,start_minute=$6,end_minute=$7 WHERE account_id=$1 AND version=$8",account,r.PersonalVersion,overridden,schedule.Enabled,schedule.Zone,schedule.Start,schedule.End,p.Recipient.PersonalVersion)
		if e!=nil||tag.RowsAffected()!=1{return errProspectivePolicy}
	}
	// Re-read actual DB values rather than trusting inputs or forging a map.
	actual,e:=lockProspectivePolicyActual(ctx,tx,b.Scope,b.Incarnation,b.DeliveryEpoch,account)
	if e!=nil||actual.Global!=p.Global||actual.Recipient!=r{return errProspectivePolicy}
	if e=advanceProspectiveMutationFence(ctx,tx,b,account,p.RecipientGeneration,p.RecipientDigest,actual.RecipientDigest,at);e!=nil{return e}
	return presenceReviewIdentityStillCurrent(ctx,tx,f)
}

func mutateProspectiveModeTx(ctx context.Context,tx pgx.Tx,b prospectiveMutationBinding,account int64,sessionHash []byte,w prospectiveRecipientExpectation,expectedChoice int64,mode presence.Mode)error{
	p,f,at,e:=lockProspectiveRecipientMutation(ctx,tx,b,account,sessionHash,w)
	if e!=nil{return e}
	var old presence.Settings
	if e=tx.QueryRow(ctx,"SELECT mode,COALESCE(label_id::text,''),version,availability_revision FROM public.phara_presence_review_choices WHERE account_id=$1 FOR UPDATE",account).Scan(&old.Mode,&old.LabelID,&old.Version,&old.AvailabilityRevision);e!=nil||old.Version!=expectedChoice||old.AvailabilityRevision!=p.Recipient.AvailabilityRevision||string(old.Mode)!=p.Recipient.Mode{return errProspectivePolicy}
	if old.AvailabilityRevision==math.MaxInt64&&((old.Mode==presence.DoNotDisturb)!=(mode==presence.DoNotDisturb)){return errProspectivePolicy}
	state,e:=presence.New(f.proof.Binding,old,time.Time{});if e!=nil{return e}
	next,e:=state.SelectMode(f.proof.CheckedAt,f.proof,expectedChoice,mode);if e!=nil{return e}
	if next!=old{
		tag,e:=tx.Exec(ctx,"UPDATE public.phara_presence_review_choices SET mode=$2,version=$3,availability_revision=$4 WHERE account_id=$1 AND version=$5 AND availability_revision=$6",account,next.Mode,next.Version,next.AvailabilityRevision,old.Version,old.AvailabilityRevision)
		if e!=nil||tag.RowsAffected()!=1{return errProspectivePolicy}
		r:=p.Recipient
		r.Mode,r.AvailabilityRevision=string(next.Mode),next.AvailabilityRevision
		actual,e:=lockProspectivePolicyActual(ctx,tx,b.Scope,b.Incarnation,b.DeliveryEpoch,account)
		if e!=nil||actual.Global!=p.Global||actual.Recipient!=r{return errProspectivePolicy}
		// All actual mode changes have a new binding, even Available/Away
		// where the presence-specific availability revision stays stable.
		if e=advanceProspectiveMutationFence(ctx,tx,b,account,p.RecipientGeneration,p.RecipientDigest,actual.RecipientDigest,at);e!=nil{return e}
	}
	if e=setPresenceReviewActivity(ctx,tx,f,true,false);e!=nil{return e}
	return presenceReviewIdentityStillCurrent(ctx,tx,f)
}

func readProspectiveGlobalMutation(ctx context.Context,tx pgx.Tx,b prospectiveMutationBinding)(prospectiveGlobalPolicy,error) {
	g:=prospectiveGlobalPolicy{Scope:b.Scope,Incarnation:b.Incarnation,DeliveryEpoch:b.DeliveryEpoch}
	if e:=tx.QueryRow(ctx,"SELECT version,mandatory,enabled,zone,start_minute,end_minute FROM public.phara_draft_notification_quiet_policy WHERE singleton FOR UPDATE").Scan(&g.Version,&g.Mandatory,&g.Schedule.Enabled,&g.Schedule.Zone,&g.Schedule.Start,&g.Schedule.End);e!=nil||g.Version<=0||!g.Schedule.valid(){return prospectiveGlobalPolicy{},errProspectivePolicy}
	return g,nil
}

// Only nonmandatory global default changes are admitted by the current MFA
// admin session. Changing/relaxing a mandatory policy requires a future
// fresh-owner password+TOTP/intent binder with this same transaction boundary,
// never a boolean from the caller. Deliberately do not provide that bypass.
func mutateProspectiveGlobalDefaultTx(ctx context.Context,tx pgx.Tx,b prospectiveMutationBinding,actor int64,sessionHash []byte,w prospectiveGlobalExpectation,schedule prospectiveSchedule)error{
	if !schedule.valid(){return errProspectivePolicy}
	if e:=admitProspectiveMutation(ctx,tx,b);e!=nil{return e}
	f,e:=lockPresenceReviewIdentity(ctx,tx,actor,sessionHash)
	if e!=nil||!f.admin||f.proof.Binding.Scope!=b.Scope||f.proof.Binding.Incarnation!=b.Incarnation{return errProspectivePolicy}
	// Epoch -> account -> global policy -> global map, no recipient lock
	// or fan-out. A global generation invalidates every earlier permit.
	g,e:=readProspectiveGlobalMutation(ctx,tx,b)
	if e!=nil||g.Mandatory||g.Version!=w.Version{return errProspectivePolicy}
	digest,e:=prospectivePolicyDigest("phara-prospective-quiet-global-v1",g)
	if e!=nil{return e}
	at,e:=lockProspectiveMutationFence(ctx,tx,b,0,w.Generation,digest,true)
	if e!=nil{return e}
	if g.Schedule==schedule{return presenceReviewIdentityStillCurrent(ctx,tx,f)}
	if g.Version==math.MaxInt64{return errProspectivePolicy}
	tag,e:=tx.Exec(ctx,"UPDATE public.phara_draft_notification_quiet_policy SET version=version+1,enabled=$1,zone=$2,start_minute=$3,end_minute=$4 WHERE singleton AND version=$5 AND NOT mandatory",schedule.Enabled,schedule.Zone,schedule.Start,schedule.End,g.Version)
	if e!=nil||tag.RowsAffected()!=1{return errProspectivePolicy}
	actual,e:=readProspectiveGlobalMutation(ctx,tx,b)
	g.Version++;g.Schedule=schedule
	if e!=nil||actual!=g{return errProspectivePolicy}
	next,e:=prospectivePolicyDigest("phara-prospective-quiet-global-v1",actual)
	if e!=nil{return e}
	if e=advanceProspectiveMutationFence(ctx,tx,b,0,w.Generation,digest,next,at);e!=nil{return e}
	if e=recordAudit(ctx,tx,f.proof.CheckedAt,auditEvent{actor:actor,action:"settings.notification-quiet-hours-default",origin:"web"});e!=nil{return e}
	return presenceReviewIdentityStillCurrent(ctx,tx,f)
}

// Only these unregistered server-side wrappers own commit; no event or success
// escapes an uncertain commit. Internal tx helpers exist for exact fixture
// regressions and future typed mutation adapters.
func(s *Service) saveProspectiveRecipientPolicyReview(parent context.Context,b prospectiveMutationBinding,account int64,sessionHash []byte,w prospectiveRecipientExpectation,overridden bool,schedule prospectiveSchedule)error{
	if s==nil||s.db==nil{return errProspectivePolicy}
	ctx,cancel:=context.WithTimeout(parent,2*time.Second);defer cancel()
	return pgx.BeginFunc(ctx,s.db,func(tx pgx.Tx)error{return mutateProspectiveRecipientPolicyTx(ctx,tx,b,account,sessionHash,w,overridden,schedule)})
}
func(s *Service) selectProspectiveModeReview(parent context.Context,b prospectiveMutationBinding,account int64,sessionHash []byte,w prospectiveRecipientExpectation,expectedChoice int64,mode presence.Mode)error{
	if s==nil||s.db==nil{return errProspectivePolicy}
	ctx,cancel:=context.WithTimeout(parent,2*time.Second);defer cancel()
	return pgx.BeginFunc(ctx,s.db,func(tx pgx.Tx)error{return mutateProspectiveModeTx(ctx,tx,b,account,sessionHash,w,expectedChoice,mode)})
}
func(s *Service) saveProspectiveGlobalDefaultReview(parent context.Context,b prospectiveMutationBinding,actor int64,sessionHash []byte,w prospectiveGlobalExpectation,schedule prospectiveSchedule)error{
	if s==nil||s.db==nil{return errProspectivePolicy}
	ctx,cancel:=context.WithTimeout(parent,2*time.Second);defer cancel()
	return pgx.BeginFunc(ctx,s.db,func(tx pgx.Tx)error{return mutateProspectiveGlobalDefaultTx(ctx,tx,b,actor,sessionHash,w,schedule)})
}
