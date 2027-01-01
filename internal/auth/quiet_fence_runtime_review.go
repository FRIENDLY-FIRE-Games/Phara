package auth

import (
 "context"
 "errors"
 "time"

 "github.com/jackc/pgx/v5"
 "phara/internal/platform"
 "phara/internal/quietdelivery"
)

var errOrdinaryFenceRuntime=errors.New("ordinary signed quiet fence delivery unavailable")
type prospectiveFenceRuntimeDeliver func(context.Context,quietdelivery.ProspectiveFenceEnvelope,[]byte)(quietdelivery.ProspectiveFenceReceipt,[]byte,error)

// The sole publisher reads immutable, current, pending events. Never dispatch
// a later generation until a real prior receipt has been attached. A failed
// network response leaves the pending row intact; retry is exact replay only.
func(s *Service) drainProspectiveFenceRuntimeOnce(parent context.Context,c prospectiveFenceOwnerConfig,deliver prospectiveFenceRuntimeDeliver)(bool,error){
 if s==nil||s.db==nil||!c.valid()||deliver==nil{return false,errOrdinaryFenceRuntime}
 ctx,cancel:=context.WithTimeout(parent,2*time.Second);defer cancel()
 var recipient,generation int64
 e:=pgx.BeginFunc(ctx,s.db,func(tx pgx.Tx)error{
  if _,e:=lockProspectiveOwnerDeliveryMap(ctx,tx,c,0);e!=nil{return e}
  return tx.QueryRow(ctx,`SELECT recipient_id,generation FROM public.phara_quiet_prospective_fence_events WHERE delivery_epoch=$1::uuid AND writer_receipt_sha256 IS NULL AND received_at IS NULL ORDER BY recipient_id,generation LIMIT 1`,c.Seed.Binding.DeliveryEpoch).Scan(&recipient,&generation)
 })
 if errors.Is(e,pgx.ErrNoRows){return false,nil};if e!=nil||ctx.Err()!=nil{return false,errOrdinaryFenceRuntime}
 // No DB transaction/locks held while crossing the independent transport.
 env,sig,e:=s.signProspectiveFenceDeliveryReview(parent,c,recipient,generation);if e!=nil{return false,e}
 receipt,writerSig,e:=deliver(parent,env,sig);if e!=nil{return false,e}
 if e=s.attachProspectiveFenceReceiptReview(parent,c,env,sig,receipt,writerSig);e!=nil{return false,e}
 return true,nil
}

// Explicit startup only, off makes no DB/TLS/network access. Use the already
// independently pinned and committed Workspace alert configuration; no new
// epoch or projection authority is synthesized. Ordinary DND/quiet control
// remains disabled, as do calls and other delivery surfaces.
func(s *Service) StartOrdinaryQuietFenceDelivery(parent context.Context,flag string,tlsConfig platform.PrivateMTLSConfigReview)(func(),error){
 off:=func(){}
 if flag==""||flag=="0"{return off,nil}
 if flag!="1"||s==nil||s.workspaceAlertReviewConfig==nil{return nil,errOrdinaryFenceRuntime}
 c:=s.workspaceAlertReviewConfig.Fence
 if !c.valid(){return nil,errOrdinaryFenceRuntime}
 client,e:=quietdelivery.NewProspectiveFenceRuntimeClient(c.Seed,tlsConfig);if e!=nil{return nil,e}
 return s.startOrdinaryQuietFenceRuntimeClient(parent,c,client)
}
func(s *Service) startOrdinaryQuietFenceRuntimeClient(parent context.Context,c prospectiveFenceOwnerConfig,client *quietdelivery.ProspectiveFenceRuntimeClient)(func(),error){
 if s==nil||client==nil||!c.valid(){return nil,errOrdinaryFenceRuntime}
 ctx,cancel:=context.WithCancel(parent);done:=make(chan struct{})
 if !s.quietFenceRuntimeActive.CompareAndSwap(false,true){cancel();client.Close();return nil,errOrdinaryFenceRuntime}
 go func(){
  defer close(done);defer client.Close();defer s.quietFenceRuntimeActive.Store(false)
  // One bounded attempt per tick. No dropped/rewritten events, no successor
  // on missing receipt, no reset, bypass or inferred remote success.
  tick:=time.NewTicker(2*time.Second);defer tick.Stop()
  for {
   select{case <-ctx.Done():return;case <-tick.C:_,_=s.drainProspectiveFenceRuntimeOnce(ctx,c,client.Deliver)}
  }
 }()
 return func(){cancel();<-done},nil
}
