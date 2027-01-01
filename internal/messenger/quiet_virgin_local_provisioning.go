package messenger

// Local typed provisioning from exact actual writer ledger. No HTTP, CLI
// output, file write, key or seed export. Independent approved digest and
// current committed generation-one projection are mandatory.
import (
 "context"
 "time"

 "github.com/jackc/pgx/v5"
 "phara/internal/quietdelivery"
 "phara/internal/schema13"
)
func(s Store) ReadCommittedVirginWriterSeed(parent context.Context,pin quietdelivery.VirginEpochPin,expected [32]byte)(quietdelivery.ProspectiveFenceSeed,error){
 var out quietdelivery.ProspectiveFenceSeed
 if s.DB==nil||s.Scope!=pin.Binding.Scope||!pin.Valid()||expected==([32]byte{}){return out,errProspectiveFenceDelivery}
 ctx,cancel:=context.WithTimeout(parent,2*time.Second);defer cancel()
 b:=pin.Binding
 e:=pgx.BeginFunc(ctx,s.DB,func(tx pgx.Tx)error{
  if e:=schema13.CheckTx(ctx,tx,b.Scope);e!=nil{return e}
  if _,e:=tx.Exec(ctx,"SELECT pg_advisory_xact_lock(hashtextextended('messenger:prospective-epoch:'||$1::text,0))",b.Scope);e!=nil{return e}
  if _,e:=tx.Exec(ctx,writerVirginLocks);e!=nil{return e}
  var ready bool
  if e:=tx.QueryRow(ctx,writerVirginNoOtherAuthority).Scan(&ready);e!=nil||!ready{return errProspectiveFenceDelivery}
  if e:=tx.QueryRow(ctx,`SELECT true FROM public.messenger_quiet_prospective_epochs e
    JOIN public.messenger_draft_quiet_fence_inbox f ON f.event_id=e.predecessor_event
    JOIN public.messenger_draft_quiet_fence_context c ON c.event_id=f.event_id AND c.server_scope=f.server_scope AND c.incarnation=f.incarnation
    WHERE e.delivery_epoch=$1::uuid AND e.server_scope=$2::uuid AND e.presence_incarnation=$3::uuid AND e.writer_instance=$4::uuid AND e.release_manifest_sha256=$5 AND e.policy_snapshot_sha256=$6
    AND e.retired_at IS NULL AND e.committed_at IS NOT NULL AND e.owner_commit_sha256 IS NOT NULL AND e.owner_commit_sha256<>decode(repeat('00',32),'hex')
    AND e.predecessor_disposition='unconfirmed' AND f.server_scope=e.server_scope AND f.kind='global' AND f.recipient_id=0 AND f.generation=1 AND f.drain_state='unconfirmed'
    AND f.required=0 AND f.acknowledged=0 AND f.terminal_at=f.received_at AND f.deadline=f.received_at AND c.singleton AND c.phase='unknown' AND c.global_generation=1 AND (SELECT count(*) FROM public.messenger_quiet_prospective_epochs)=1 AND (SELECT count(*) FROM public.messenger_draft_quiet_fence_context)=1 AND (SELECT count(*) FROM public.messenger_draft_quiet_fence_inbox)=1 FOR SHARE OF e,f,c`,b.DeliveryEpoch,b.Scope,b.Incarnation,b.WriterInstance,pin.ReleaseDigest[:],expected[:]).Scan(&ready);e!=nil||!ready{return errProspectiveFenceDelivery}
  seed:=quietdelivery.ProspectiveFenceSeed{Binding:b,OwnerKey:pin.OwnerKey,WriterKey:pin.WriterKey}
  rows,e:=tx.Query(ctx,"SELECT recipient_id,generation,policy_binding_sha256,phase FROM public.messenger_quiet_prospective_policy_fences WHERE delivery_epoch=$1::uuid ORDER BY recipient_id LIMIT 4097 FOR SHARE",b.DeliveryEpoch);if e!=nil{return e}
  defer rows.Close()
  for rows.Next(){var t quietdelivery.ProspectiveFenceSeedTarget;var g int64;var h []byte;var phase string
   if e=rows.Scan(&t.Recipient,&g,&h,&phase);e!=nil||len(h)!=32||g!=1||phase!="current"||len(seed.Targets)>=4096{return errProspectiveFenceDelivery}
   copy(t.PolicyDigest[:],h);seed.Targets=append(seed.Targets,t)
  }
  if e=rows.Err();e!=nil{return e};rows.Close()
  d,e:=seed.Digest();if e!=nil||d!=expected{return errProspectiveFenceDelivery}
  if e=verifyProspectivePreparedSeed(ctx,tx,seed);e!=nil{return e}
  out=seed;return nil
 })
 if e!=nil||ctx.Err()!=nil{return quietdelivery.ProspectiveFenceSeed{},errProspectiveFenceDelivery};return out,nil
}
