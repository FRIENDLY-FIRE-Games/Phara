package messenger

import (
 "context"
 "time"

 "github.com/jackc/pgx/v5"
)
const ordinaryMentionSendCapability="channel-mention-send-v1"
const ordinaryMentionHereCapability="channel-mention-here-v1"
const ordinaryMentionReceiverCapability="mention-receiver-v2"
// Local capability is availability of the typed feature, not a notification
// guarantee. Actual sender and recipient owner policy/lease and mTLS are
// independently rechecked in normal send/receive. Unknown writer map denies.
func(s Server) ordinaryMentionCapabilities(parent context.Context,account int64)[]string{
 if s.ordinaryMentionSourceAvailable(parent,account){return []string{ordinaryMentionSendCapability,ordinaryMentionHereCapability,ordinaryMentionInboxCapability}}
 rt:=s.mentionRuntime;if rt==nil||account<=0{return nil};if _,ok:=rt.seed.Initial(account);!ok{return nil}
 ctx,cancel:=context.WithTimeout(parent,2*time.Second);defer cancel()
 c:=prospectiveFenceWriterConfig{Ring:rt.config.Ring,Seed:rt.seed}
 e:=pgx.BeginFunc(ctx,s.Store.DB,func(tx pgx.Tx)error{
  if e:=lockProspectiveFenceWriterEpoch(ctx,tx,c);e!=nil{return e}
  for _,id:=range []int64{0,account}{m,e:=readProspectiveWriterMap(ctx,tx,c.Seed.Binding.DeliveryEpoch,id,false);if e!=nil{return e};if _,e=verifyProspectiveWriterMap(ctx,tx,c.Seed,id,m);e!=nil{return e}}
  return nil
 })
 if e!=nil||ctx.Err()!=nil{return nil}
 return []string{ordinaryMentionSendCapability,ordinaryMentionHereCapability,ordinaryMentionReceiverCapability}
}
