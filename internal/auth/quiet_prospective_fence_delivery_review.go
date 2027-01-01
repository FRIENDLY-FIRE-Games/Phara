package auth

// Review-only owner signing and receipt attachment. No route, queue worker,
// transport, epoch open or activation. A real separate paired approval must
// have committed the exact initial seed and directional key identities.
import (
	"bytes"
	"context"
	"crypto/ed25519"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/quietdelivery"
)

type prospectiveFenceOwnerConfig struct{
	Ring prospectiveRingReceiverOwnerConfig
	PermitKey ed25519.PublicKey
	Seed quietdelivery.ProspectiveFenceSeed
	EventKey ed25519.PrivateKey
}
func(c prospectiveFenceOwnerConfig)valid()bool{
	b:=c.Seed.Binding
	if b.Scope!=c.Ring.Scope||b.Incarnation!=c.Ring.Incarnation||b.DeliveryEpoch!=c.Ring.DeliveryEpoch||c.Ring.Tickets.Scope!=b.Scope||c.Ring.Tickets.Audience!="messenger"||len(c.Ring.SigningKey)!=ed25519.PrivateKeySize||!bytes.Equal(c.Ring.SigningKey,ed25519.NewKeyFromSeed(c.Ring.SigningKey.Seed()))||len(c.EventKey)!=ed25519.PrivateKeySize||!bytes.Equal(c.EventKey,ed25519.NewKeyFromSeed(c.EventKey.Seed()))||!bytes.Equal(c.EventKey.Public().(ed25519.PublicKey),c.Seed.OwnerKey[:])||!c.Seed.KeyDistinct(c.Ring.SigningKey.Public().(ed25519.PublicKey),c.PermitKey)||bytes.Equal(c.Ring.SigningKey.Public().(ed25519.PublicKey),c.PermitKey){return false}
	for _,k:=range c.Ring.Tickets.Keys{if !c.Seed.KeyDistinct(k){return false}}
	return true
}
func lockProspectiveOwnerDeliveryMap(ctx context.Context,tx pgx.Tx,c prospectiveFenceOwnerConfig,recipient int64)(int64,error){
	b:=prospectiveMutationBinding{Scope:c.Seed.Binding.Scope,Incarnation:c.Seed.Binding.Incarnation,DeliveryEpoch:c.Seed.Binding.DeliveryEpoch}
	if _,ok:=c.Seed.Initial(recipient);!ok{return 0,errProspectivePolicy}
	if e:=admitProspectiveMutation(ctx,tx,b);e!=nil{return 0,e}
	h,e:=c.Seed.Digest();if e!=nil{return 0,e}
	var snapshot []byte
	if e=tx.QueryRow(ctx,"SELECT policy_snapshot_sha256 FROM public.phara_quiet_prospective_epochs WHERE delivery_epoch=$1::uuid FOR SHARE",b.DeliveryEpoch).Scan(&snapshot);e!=nil||!bytes.Equal(snapshot,h[:]){return 0,errProspectivePolicy}
	var generation int64;var digest [32]byte
	if recipient==0{
		// Global policy before global map; no account or recipient needed.
		g,e:=readProspectiveGlobalMutation(ctx,tx,b);if e!=nil{return 0,e}
		digest,e=prospectivePolicyDigest("phara-prospective-quiet-global-v1",g);if e!=nil{return 0,e}
		if e=tx.QueryRow(ctx,"SELECT generation FROM public.phara_quiet_prospective_policy_fences WHERE delivery_epoch=$1::uuid AND recipient_id=0 FOR SHARE",b.DeliveryEpoch).Scan(&generation);e!=nil{return 0,e}
	}else{
		p,e:=lockProspectivePolicyCurrent(ctx,tx,b.Scope,b.Incarnation,b.DeliveryEpoch,recipient);if e!=nil{return 0,e}
		if _,e=lockProspectiveMutationFence(ctx,tx,b,0,p.GlobalGeneration,p.GlobalDigest,false);e!=nil{return 0,e}
		generation,digest=p.RecipientGeneration,p.RecipientDigest
	}
	if _,e=lockProspectiveMutationFence(ctx,tx,b,recipient,generation,digest,false);e!=nil{return 0,e}
	return generation,nil
}
type prospectiveOwnerEventRow struct{
	Event quietdelivery.ProspectivePolicyFenceEvent
	Digest [32]byte
	Receipt []byte
	Received *time.Time
}
func readProspectiveOwnerEvent(ctx context.Context,tx pgx.Tx,b quietdelivery.ProspectiveFenceBinding,recipient,generation int64,exclusive bool)(prospectiveOwnerEventRow,error){
	r:=prospectiveOwnerEventRow{Event:quietdelivery.ProspectivePolicyFenceEvent{Scope:b.Scope,Incarnation:b.Incarnation,DeliveryEpoch:b.DeliveryEpoch,Recipient:recipient,Generation:generation}}
	var policy,digest []byte
	q:="SELECT event_id::text,policy_binding_sha256,event_sha256,occurred_at,writer_receipt_sha256,received_at FROM public.phara_quiet_prospective_fence_events WHERE delivery_epoch=$1::uuid AND recipient_id=$2 AND generation=$3 FOR SHARE"
	if exclusive{q="SELECT event_id::text,policy_binding_sha256,event_sha256,occurred_at,writer_receipt_sha256,received_at FROM public.phara_quiet_prospective_fence_events WHERE delivery_epoch=$1::uuid AND recipient_id=$2 AND generation=$3 FOR UPDATE"}
	if e:=tx.QueryRow(ctx,q,b.DeliveryEpoch,recipient,generation).Scan(&r.Event.EventID,&policy,&digest,&r.Event.OccurredAt,&r.Receipt,&r.Received);e!=nil||len(policy)!=32||len(digest)!=32{return r,errProspectivePolicy}
	copy(r.Event.PolicyDigest[:],policy);copy(r.Digest[:],digest)
	want,e:=quietdelivery.ProspectivePolicyFenceDigest(r.Event)
	if e!=nil||want!=r.Digest||(r.Receipt==nil)!=(r.Received==nil)||(r.Received!=nil&&(len(r.Receipt)!=32||r.Received.Before(r.Event.OccurredAt)||bytes.Equal(r.Receipt,make([]byte,32)))){return r,errProspectivePolicy}
	return r,nil
}

// Reconstruct the exact signed envelope from durable history. Generation 2
// uses the approved seed; later events may only follow a recorded, verified
// writer receipt. Do not send a later event just because current map advanced.
func lockProspectiveOwnerEnvelope(ctx context.Context,tx pgx.Tx,c prospectiveFenceOwnerConfig,recipient,generation int64,exclusive bool)(quietdelivery.ProspectiveFenceEnvelope,prospectiveOwnerEventRow,error){
	var env quietdelivery.ProspectiveFenceEnvelope;var r prospectiveOwnerEventRow
	current,e:=lockProspectiveOwnerDeliveryMap(ctx,tx,c,recipient)
	if e!=nil||generation<2||generation>current{return env,r,errProspectivePolicy}
	var missingEarlier,laterAttached bool
	if e=tx.QueryRow(ctx,"SELECT EXISTS(SELECT 1 FROM public.phara_quiet_prospective_fence_events WHERE delivery_epoch=$1::uuid AND recipient_id=$2 AND generation<$3 AND writer_receipt_sha256 IS NULL),EXISTS(SELECT 1 FROM public.phara_quiet_prospective_fence_events WHERE delivery_epoch=$1::uuid AND recipient_id=$2 AND generation>$3 AND writer_receipt_sha256 IS NOT NULL)",c.Seed.Binding.DeliveryEpoch,recipient,generation).Scan(&missingEarlier,&laterAttached);e!=nil||missingEarlier||laterAttached{return env,r,errProspectivePolicy}
	h,e:=c.Seed.Digest();if e!=nil{return env,r,e}
	env.Binding,env.SeedDigest=c.Seed.Binding,h
	if generation==2{
		initial,ok:=c.Seed.Initial(recipient);if !ok{return env,r,errProspectivePolicy};env.PreviousPolicyDigest=initial
	}else{
		prior,e:=readProspectiveOwnerEvent(ctx,tx,c.Seed.Binding,recipient,generation-1,false)
		if e!=nil||prior.Received==nil{return env,r,errProspectivePolicy}
		env.PreviousPolicyDigest,env.PreviousEventDigest=prior.Event.PolicyDigest,prior.Digest
		copy(env.PreviousReceiptDigest[:],prior.Receipt)
	}
	r,e=readProspectiveOwnerEvent(ctx,tx,c.Seed.Binding,recipient,generation,exclusive)
	if e!=nil{return env,r,e}
	env.Event,env.EventDigest=r.Event,r.Digest
	if _,e=quietdelivery.ProspectiveFenceEnvelopeDigest(c.Seed,env);e!=nil{return env,r,e}
	return env,r,nil
}

func(s *Service) signProspectiveFenceDeliveryReview(parent context.Context,c prospectiveFenceOwnerConfig,recipient,generation int64)(quietdelivery.ProspectiveFenceEnvelope,[]byte,error){
	deny:=func()(quietdelivery.ProspectiveFenceEnvelope,[]byte,error){return quietdelivery.ProspectiveFenceEnvelope{},nil,errProspectivePolicy}
	if s==nil||s.db==nil||!c.valid(){return deny()}
	ctx,cancel:=context.WithTimeout(parent,2*time.Second);defer cancel()
	var env quietdelivery.ProspectiveFenceEnvelope;var sig []byte
	err:=pgx.BeginFunc(ctx,s.db,func(tx pgx.Tx)error{
		var r prospectiveOwnerEventRow;var e error
		env,r,e=lockProspectiveOwnerEnvelope(ctx,tx,c,recipient,generation,false)
		if e!=nil||r.Received!=nil{return errProspectivePolicy}
		sig,e=quietdelivery.SignProspectiveFence(c.Seed,env,c.EventKey);return e
	})
	if err!=nil||ctx.Err()!=nil{return deny()}
	return env,sig,nil
}

func(s *Service) attachProspectiveFenceReceiptReview(parent context.Context,c prospectiveFenceOwnerConfig,env quietdelivery.ProspectiveFenceEnvelope,ownerSig []byte,receipt quietdelivery.ProspectiveFenceReceipt,writerSig []byte)error{
	if s==nil||s.db==nil||!c.valid()||!quietdelivery.VerifyProspectiveFence(c.Seed,env,ownerSig){return errProspectivePolicy}
	d,e:=quietdelivery.ProspectiveFenceReceiptDigest(c.Seed,env,receipt,writerSig);if e!=nil{return errProspectivePolicy}
	ctx,cancel:=context.WithTimeout(parent,2*time.Second);defer cancel()
	return pgx.BeginFunc(ctx,s.db,func(tx pgx.Tx)error{
		actual,r,e:=lockProspectiveOwnerEnvelope(ctx,tx,c,env.Event.Recipient,env.Event.Generation,true)
		if e!=nil{return e}
		a,e:=quietdelivery.ProspectiveFenceEnvelopeDigest(c.Seed,actual);if e!=nil{return e}
		b,e:=quietdelivery.ProspectiveFenceEnvelopeDigest(c.Seed,env);if e!=nil||a!=b{return errProspectivePolicy}
		if r.Received!=nil{
			if bytes.Equal(r.Receipt,d[:])&&r.Received.Equal(receipt.ReceivedAt){return nil}
			return errProspectivePolicy
		}
		var now time.Time
		if e=tx.QueryRow(ctx,"SELECT clock_timestamp()").Scan(&now);e!=nil||receipt.ReceivedAt.After(now){return errProspectivePolicy}
		tag,e:=tx.Exec(ctx,"UPDATE public.phara_quiet_prospective_fence_events SET writer_receipt_sha256=$2,received_at=$3 WHERE event_id=$1::uuid AND event_sha256=$4 AND writer_receipt_sha256 IS NULL AND received_at IS NULL",actual.Event.EventID,d[:],receipt.ReceivedAt,actual.EventDigest[:])
		if e!=nil||tag.RowsAffected()!=1{return errProspectivePolicy}
		return nil
	})
}
