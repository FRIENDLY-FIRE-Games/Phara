package messenger

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/quietdelivery"
	"phara/internal/schema73"
)

var errProspectiveFenceDelivery=errors.New("prospective writer fence unavailable")

// No route or publisher. All values come from pinned internal configuration,
// and the entire seed is rechecked against the committed epoch at admission.
type prospectiveFenceWriterConfig struct{
	Ring prospectiveRingAttemptConfig
	Seed quietdelivery.ProspectiveFenceSeed
	ReceiptKey ed25519.PrivateKey
}
func(c prospectiveFenceWriterConfig) valid()bool{
	b:=c.Seed.Binding
	if b.Scope!=c.Ring.Scope||b.Incarnation!=c.Ring.Incarnation||b.DeliveryEpoch!=c.Ring.DeliveryEpoch||b.WriterInstance!=c.Ring.WriterInstance||c.Ring.Tickets.Scope!=b.Scope||c.Ring.Tickets.Audience!="messenger"||len(c.ReceiptKey)!=ed25519.PrivateKeySize||!bytes.Equal(c.ReceiptKey,ed25519.NewKeyFromSeed(c.ReceiptKey.Seed()))||!bytes.Equal(c.ReceiptKey.Public().(ed25519.PublicKey),c.Seed.WriterKey[:])||!c.Seed.KeyDistinct(c.Ring.WitnessKey,c.Ring.PermitKey)||bytes.Equal(c.Ring.WitnessKey,c.Ring.PermitKey){return false}
	for _,k:=range c.Ring.Tickets.Keys{if !c.Seed.KeyDistinct(k){return false}}
	return true
}
func lockProspectiveFenceWriterEpoch(ctx context.Context,tx pgx.Tx,c prospectiveFenceWriterConfig)error{
	b:=c.Seed.Binding
	if e:=schema73.CheckMessengerTx(ctx,tx,b.Scope);e!=nil{return errProspectiveFenceDelivery}
	h,e:=c.Seed.Digest();if e!=nil{return e}
	var snapshot []byte
	if e=tx.QueryRow(ctx,"SELECT e.policy_snapshot_sha256 FROM public.messenger_quiet_prospective_epochs e JOIN public.messenger_draft_quiet_fence_inbox p ON p.event_id=e.predecessor_event WHERE e.server_scope=$1::uuid AND e.presence_incarnation=$2::uuid AND e.delivery_epoch=$3::uuid AND e.writer_instance=$4::uuid AND e.retired_at IS NULL AND e.committed_at IS NOT NULL AND e.owner_commit_sha256<>decode(repeat('00',32),'hex') AND e.predecessor_disposition='unconfirmed' AND p.server_scope=e.server_scope AND p.drain_state='unconfirmed' AND p.terminal_at IS NOT NULL FOR SHARE OF e,p",b.Scope,b.Incarnation,b.DeliveryEpoch,b.WriterInstance).Scan(&snapshot);e!=nil||!bytes.Equal(snapshot,h[:]){return errProspectiveFenceDelivery}
	return nil
}

type prospectiveWriterMap struct{Generation int64;Policy [32]byte;Phase string;At time.Time}
func readProspectiveWriterMap(ctx context.Context,tx pgx.Tx,epoch string,recipient int64,exclusive bool)(prospectiveWriterMap,error){
	var m prospectiveWriterMap;var p []byte
	q:="SELECT generation,policy_binding_sha256,phase,projected_at FROM public.messenger_quiet_prospective_policy_fences WHERE delivery_epoch=$1::uuid AND recipient_id=$2 FOR SHARE"
	if exclusive{q="SELECT generation,policy_binding_sha256,phase,projected_at FROM public.messenger_quiet_prospective_policy_fences WHERE delivery_epoch=$1::uuid AND recipient_id=$2 FOR UPDATE"}
	if e:=tx.QueryRow(ctx,q,epoch,recipient).Scan(&m.Generation,&p,&m.Phase,&m.At);e!=nil||m.Generation<=0||len(p)!=32||m.At.IsZero()||m.Phase!="current"{return m,errProspectiveFenceDelivery}
	copy(m.Policy[:],p);if m.Policy==([32]byte{}){return m,errProspectiveFenceDelivery};return m,nil
}
type prospectiveWriterEventRow struct{EventID string;Policy,Event,Receipt [32]byte;Received time.Time}
func readProspectiveWriterEvent(ctx context.Context,tx pgx.Tx,epoch string,recipient,generation int64)(prospectiveWriterEventRow,error){
	var r prospectiveWriterEventRow;var p,e,h []byte
	err:=tx.QueryRow(ctx,"SELECT event_id::text,policy_binding_sha256,event_sha256,receipt_sha256,received_at FROM public.messenger_quiet_prospective_fence_events WHERE delivery_epoch=$1::uuid AND recipient_id=$2 AND generation=$3 FOR SHARE",epoch,recipient,generation).Scan(&r.EventID,&p,&e,&h,&r.Received)
	if err!=nil||len(p)!=32||len(e)!=32||len(h)!=32||r.Received.IsZero(){return r,errProspectiveFenceDelivery}
	copy(r.Policy[:],p);copy(r.Event[:],e);copy(r.Receipt[:],h)
	if r.Policy==([32]byte{})||r.Event==([32]byte{})||r.Receipt==([32]byte{}){return r,errProspectiveFenceDelivery}
	return r,nil
}

// Verify continuous immutable receipt history against the current map. At
// generation 1 compare the independently approved seed, never a request or
// zero history guess. Later generations must match the last durable event.
func verifyProspectiveWriterMap(ctx context.Context,tx pgx.Tx,seed quietdelivery.ProspectiveFenceSeed,recipient int64,m prospectiveWriterMap)(prospectiveWriterEventRow,error){
	var r prospectiveWriterEventRow
	initial,ok:=seed.Initial(recipient);if !ok{return r,errProspectiveFenceDelivery}
	var count,min,max int64
	if e:=tx.QueryRow(ctx,"SELECT count(*),COALESCE(min(generation),0),COALESCE(max(generation),0) FROM public.messenger_quiet_prospective_fence_events WHERE delivery_epoch=$1::uuid AND recipient_id=$2",seed.Binding.DeliveryEpoch,recipient).Scan(&count,&min,&max);e!=nil{return r,errProspectiveFenceDelivery}
	if m.Generation==1{if count!=0||min!=0||max!=0||m.Policy!=initial{return r,errProspectiveFenceDelivery};return r,nil}
	if count!=m.Generation-1||min!=2||max!=m.Generation{return r,errProspectiveFenceDelivery}
	r,e:=readProspectiveWriterEvent(ctx,tx,seed.Binding.DeliveryEpoch,recipient,m.Generation)
	if e!=nil||r.Policy!=m.Policy||!r.Received.Equal(m.At){return r,errProspectiveFenceDelivery}
	return r,nil
}

// Authenticated gap/conflict makes only that projection sticky unknown.
// Never acknowledge a rejected event or perform an automatic repair/reopen.
func markProspectiveWriterMapUnknown(ctx context.Context,tx pgx.Tx,epoch string,recipient int64,m prospectiveWriterMap)error{
	tag,e:=tx.Exec(ctx,"UPDATE public.messenger_quiet_prospective_policy_fences SET phase='unknown' WHERE delivery_epoch=$1::uuid AND recipient_id=$2 AND generation=$3 AND policy_binding_sha256=$4 AND phase='current'",epoch,recipient,m.Generation,m.Policy[:])
	if e!=nil||tag.RowsAffected()!=1{return errProspectiveFenceDelivery};return nil
}

// Lock the same epoch and map rows as existing attempt burn; for recipient
// changes global SHARE precedes recipient UPDATE. New generation invalidates
// old permit comparisons atomically with the durable receipt.
func(s Store) applyProspectiveFenceDeliveryReview(parent context.Context,c prospectiveFenceWriterConfig,env quietdelivery.ProspectiveFenceEnvelope,ownerSig []byte)(quietdelivery.ProspectiveFenceReceipt,[]byte,error){
	deny:=func()(quietdelivery.ProspectiveFenceReceipt,[]byte,error){return quietdelivery.ProspectiveFenceReceipt{},nil,errProspectiveFenceDelivery}
	if s.DB==nil||s.Scope!=c.Seed.Binding.Scope||!c.valid()||!quietdelivery.VerifyProspectiveFence(c.Seed,env,ownerSig){return deny()}
	ctx,cancel:=context.WithTimeout(parent,2*time.Second);defer cancel()
	var receipt quietdelivery.ProspectiveFenceReceipt;var sig []byte;var rejected bool
	err:=pgx.BeginFunc(ctx,s.DB,func(tx pgx.Tx)error{
		if e:=lockProspectiveFenceWriterEpoch(ctx,tx,c);e!=nil{return e}
		epoch,recipient:=env.Binding.DeliveryEpoch,env.Event.Recipient
		if recipient!=0{
			g,e:=readProspectiveWriterMap(ctx,tx,epoch,0,false);if e!=nil{return e}
			if _,e=verifyProspectiveWriterMap(ctx,tx,c.Seed,0,g);e!=nil{return e}
		}
		m,e:=readProspectiveWriterMap(ctx,tx,epoch,recipient,true);if e!=nil{return e}
		prev,e:=verifyProspectiveWriterMap(ctx,tx,c.Seed,recipient,m);if e!=nil{return e}
		if env.Event.Generation<m.Generation{return errProspectiveFenceDelivery}
		makeReceipt:=func(at time.Time)error{
			var e error
			receipt,e=quietdelivery.NewProspectiveFenceReceipt(c.Seed,env,at);if e!=nil{return e}
			sig,e=quietdelivery.SignProspectiveFenceReceipt(c.Seed,env,receipt,c.ReceiptKey);return e
		}
		if env.Event.Generation==m.Generation{
			if m.Generation>1&&prev.EventID==env.Event.EventID&&prev.Event==env.EventDigest&&prev.Policy==env.Event.PolicyDigest{
				if e:=makeReceipt(prev.Received);e!=nil{return e}
				d,e:=quietdelivery.ProspectiveFenceReceiptDigest(c.Seed,env,receipt,sig)
				if e==nil&&d==prev.Receipt{return nil} // exact body replay only
			}
			rejected=true;return markProspectiveWriterMapUnknown(ctx,tx,epoch,recipient,m)
		}
		if env.Event.Generation-m.Generation!=1||env.PreviousPolicyDigest!=m.Policy||env.PreviousEventDigest!=prev.Event||env.PreviousReceiptDigest!=prev.Receipt{
			rejected=true;return markProspectiveWriterMapUnknown(ctx,tx,epoch,recipient,m)
		}
		var used bool
		if e=tx.QueryRow(ctx,"SELECT EXISTS(SELECT 1 FROM public.messenger_quiet_prospective_fence_events WHERE event_id=$1::uuid OR event_sha256=$2)",env.Event.EventID,env.EventDigest[:]).Scan(&used);e!=nil{return e}
		if used{rejected=true;return markProspectiveWriterMapUnknown(ctx,tx,epoch,recipient,m)}
		var now time.Time
		if e=tx.QueryRow(ctx,"SELECT clock_timestamp()").Scan(&now);e!=nil||now.Before(m.At){return errProspectiveFenceDelivery}
		if e=makeReceipt(now);e!=nil{return e}
		d,e:=quietdelivery.ProspectiveFenceReceiptDigest(c.Seed,env,receipt,sig);if e!=nil{return e}
		tag,e:=tx.Exec(ctx,"UPDATE public.messenger_quiet_prospective_policy_fences SET generation=$4,policy_binding_sha256=$5,projected_at=$6 WHERE delivery_epoch=$1::uuid AND recipient_id=$2 AND generation=$3 AND phase='current' AND policy_binding_sha256=$7 AND projected_at=$8",epoch,recipient,m.Generation,env.Event.Generation,env.Event.PolicyDigest[:],receipt.ReceivedAt,m.Policy[:],m.At)
		if e!=nil||tag.RowsAffected()!=1{return errProspectiveFenceDelivery}
		tag,e=tx.Exec(ctx,"INSERT INTO public.messenger_quiet_prospective_fence_events(event_id,delivery_epoch,recipient_id,generation,policy_binding_sha256,event_sha256,receipt_sha256,received_at) VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,$7,$8)",env.Event.EventID,epoch,recipient,env.Event.Generation,env.Event.PolicyDigest[:],env.EventDigest[:],d[:],receipt.ReceivedAt)
		if e!=nil||tag.RowsAffected()!=1{return errProspectiveFenceDelivery}
		return nil
	})
	if err!=nil||ctx.Err()!=nil||rejected{return deny()}
	return receipt,sig,nil
}
