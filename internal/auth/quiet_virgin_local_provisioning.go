package auth

// Local-only protected provisioning helper. No HTTP, CLI output, file write
// or network transfer. Reconstruct only the exact independently pinned
// already-committed initial seed, never a new one or successor policy.
import (
 "bytes"
 "context"
 "time"

 "github.com/jackc/pgx/v5"
 "phara/internal/quietdelivery"
)
func(s *Service) ReadCommittedVirginOwnerSeed(parent context.Context,pin quietdelivery.VirginEpochPin,expected [32]byte)(quietdelivery.ProspectiveFenceSeed,error){
 var out quietdelivery.ProspectiveFenceSeed
 if s==nil||s.db==nil||!pin.Valid()||expected==([32]byte{}){return out,errProspectivePolicy}
 ctx,cancel:=context.WithTimeout(parent,2*time.Second);defer cancel()
 b:=pin.Binding
 e:=pgx.BeginFunc(ctx,s.db,func(tx pgx.Tx)error{
  if _,e:=tx.Exec(ctx,"SELECT pg_advisory_xact_lock(hashtextextended('phara:prospective-epoch:'||$1::text,0))",b.Scope);e!=nil{return e}
  if _,e:=tx.Exec(ctx,ownerVirginLocks);e!=nil{return e}
  if e:=admitProspectiveMutation(ctx,tx,prospectiveMutationBinding{Scope:b.Scope,Incarnation:b.Incarnation,DeliveryEpoch:b.DeliveryEpoch});e!=nil{return e}
  var ready bool
  if e:=tx.QueryRow(ctx,`SELECT true FROM public.phara_quiet_prospective_epochs e JOIN public.phara_draft_quiet_fence_outbox f ON f.event_id=e.predecessor_event JOIN public.phara_draft_quiet_fence_context c ON c.server_scope=f.server_scope AND c.incarnation=f.incarnation
    WHERE e.delivery_epoch=$1::uuid AND e.server_scope=$2::uuid AND e.presence_incarnation=$3::uuid AND e.release_manifest_sha256=$4 AND e.policy_snapshot_sha256=$5
    AND e.committed_at IS NOT NULL AND e.retired_at IS NULL AND e.writer_receipt_sha256 IS NOT NULL AND e.writer_receipt_sha256<>decode(repeat('00',32),'hex')
    AND e.predecessor_disposition='unconfirmed' AND f.server_scope=e.server_scope AND f.kind='global' AND f.recipient_id=0 AND f.generation=1 AND f.attempts=0
    AND f.lease_id IS NULL AND f.lease_until IS NULL AND f.inbox_received_at IS NULL AND f.dead_at=f.occurred_at AND f.drain_state='unconfirmed' AND f.drain_required=0 AND f.drain_acknowledged=0 AND f.drain_terminal_at=f.occurred_at AND f.next_attempt_at=f.occurred_at AND c.singleton AND c.phase='unknown' AND c.global_generation=1 AND (SELECT count(*) FROM public.phara_quiet_prospective_epochs)=1 AND (SELECT count(*) FROM public.phara_draft_quiet_fence_context)=1 AND (SELECT count(*) FROM public.phara_draft_quiet_fence_outbox)=1 FOR SHARE OF e,f,c`,b.DeliveryEpoch,b.Scope,b.Incarnation,pin.ReleaseDigest[:],expected[:]).Scan(&ready);e!=nil||!ready{return errProspectivePolicy}
  seed,e:=lockProspectiveInitialSeed(ctx,tx,quietdelivery.ProspectiveFenceSeed{Binding:b,OwnerKey:pin.OwnerKey,WriterKey:pin.WriterKey});if e!=nil{return e}
  d,e:=seed.Digest();if e!=nil||d!=expected{return errProspectivePolicy}
  rows,e:=tx.Query(ctx,"SELECT recipient_id,generation,policy_binding_sha256 FROM public.phara_quiet_prospective_policy_fences WHERE delivery_epoch=$1::uuid ORDER BY recipient_id FOR SHARE",b.DeliveryEpoch);if e!=nil{return e}
  defer rows.Close();i:=0
  for rows.Next(){var id,g int64;var h []byte;if e=rows.Scan(&id,&g,&h);e!=nil||i>=len(seed.Targets)||id!=seed.Targets[i].Recipient||g!=1||!bytes.Equal(h,seed.Targets[i].PolicyDigest[:]){return errProspectivePolicy};i++}
  if e=rows.Err();e!=nil||i!=len(seed.Targets){return errProspectivePolicy};rows.Close()
  if e=tx.QueryRow(ctx,"SELECT NOT EXISTS(SELECT 1 FROM public.phara_quiet_prospective_fence_events WHERE delivery_epoch=$1::uuid) AND NOT EXISTS(SELECT 1 FROM public.phara_quiet_prospective_permit_epochs WHERE delivery_epoch=$1::uuid)",b.DeliveryEpoch).Scan(&ready);e!=nil||!ready{return errProspectivePolicy}
  out=seed;return nil
 })
 if e!=nil||ctx.Err()!=nil{return quietdelivery.ProspectiveFenceSeed{},errProspectivePolicy};return out,nil
}
