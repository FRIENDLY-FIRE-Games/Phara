package messenger

// Review-only original retained one-shot optional mention socket attempt.
// No public registration, source queue worker, replay or ordinary startup.
import (
 "bytes"
 "context"
 "crypto/ed25519"
 "crypto/sha256"
 "encoding/json"
 "time"

 "github.com/gorilla/websocket"
 "github.com/jackc/pgx/v5"
 "phara/internal/platform"
 "phara/internal/quietdelivery"
)
type mentionReceiverFrame struct{
 Type string `json:"type"`
 Connection string `json:"connection"`
 Challenge string `json:"challenge"`
 Dispatch string `json:"dispatch"`
 Nonce string `json:"nonce"`
 Channel string `json:"channel"`
 Message string `json:"message"`
 Reasons int16 `json:"reasons"`
}
type mentionReceiverAck struct{
 Type string `json:"type"`
 Connection string `json:"connection"`
 Challenge string `json:"challenge"`
 Dispatch string `json:"dispatch"`
 Nonce string `json:"nonce"`
}
func validMentionReceiverAck(raw []byte,frame mentionReceiverFrame)bool{
 var a mentionReceiverAck
 if len(raw)==0||len(raw)>512||!platform.DecodeStrictJSON(raw,&a)||a.Type!="mention.receiver.ack.v2"||!platform.ValidID(a.Connection)||!platform.ValidID(a.Challenge)||!platform.ValidID(a.Dispatch)||!platform.ValidID(a.Nonce)||a.Connection!=frame.Connection||a.Challenge!=frame.Challenge||a.Dispatch!=frame.Dispatch||a.Nonce!=frame.Nonce{return false}
 canonical,e:=json.Marshal(a);return e==nil&&bytes.Equal(canonical,raw)
}
func(s Store) markMentionAttemptUnconfirmed(p quietdelivery.ProspectiveMentionPermit){
 d,e:=quietdelivery.ProspectiveMentionPermitDigest(p);if e!=nil{return}
 ctx,cancel:=context.WithTimeout(context.Background(),500*time.Millisecond);defer cancel()
 _,_=s.DB.Exec(ctx,`UPDATE public.messenger_quiet_prospective_attempts SET unconfirmed_at=clock_timestamp() WHERE dispatch_id=$1::uuid AND delivery_epoch=$2::uuid AND permit_binding_sha256=$3 AND surface='in-app' AND acknowledged_at IS NULL AND unconfirmed_at IS NULL`,p.Authority.DispatchID,p.Authority.DeliveryEpoch,d[:])
}
// Only one actual exact app acknowledgement after actual same-socket write.
// Both ledger transitions commit together; no durable success on mere write.
func(s Store) recordMentionSocketAck(ctx context.Context,p quietdelivery.ProspectiveMentionPermit,claim mentionReviewClaim,frame mentionReceiverFrame,raw []byte)bool{
 a:=p.Authority
 if !validMentionReceiverAck(raw,frame)||frame.Dispatch!=a.DispatchID||claim.Binding.DispatchID!=a.DispatchID||!platform.ValidID(claim.LeaseID){return false}
 d,e:=quietdelivery.ProspectiveMentionPermitDigest(p);if e!=nil{return false}
 ack:=sha256.Sum256(append([]byte("phara-prospective-mention-app-ack-v2\x00"),raw...))
 return pgx.BeginFunc(ctx,s.DB,func(tx pgx.Tx)error{
  tag,e:=tx.Exec(ctx,`UPDATE public.messenger_quiet_prospective_attempts SET acknowledged_at=clock_timestamp(),app_ack_sha256=$4 WHERE dispatch_id=$1::uuid AND delivery_epoch=$2::uuid AND permit_binding_sha256=$3 AND surface='in-app' AND acknowledged_at IS NULL AND unconfirmed_at IS NULL AND expires_at>clock_timestamp() AND EXISTS(SELECT 1 FROM public.messenger_quiet_prospective_epochs WHERE delivery_epoch=$2::uuid AND committed_at IS NOT NULL AND retired_at IS NULL)`,a.DispatchID,a.DeliveryEpoch,d[:],ack[:]);if e!=nil||tag.RowsAffected()!=1{return errMentionReviewUnavailable}
  tag,e=tx.Exec(ctx,`UPDATE public.messenger_channel_mention_review_dispatch SET state='app-accepted',acknowledged_at=clock_timestamp() WHERE dispatch_id=$1::uuid AND surface='in-app' AND state='consumed' AND lease_id=$2::uuid AND permit_digest=$3 AND acknowledged_at IS NULL AND lease_until>clock_timestamp()`,a.DispatchID,claim.LeaseID,d[:]);if e!=nil||tag.RowsAffected()!=1{return errMentionReviewUnavailable};return nil
 })==nil
}
type prospectiveMentionSocketConfig struct{
 Ring prospectiveRingAttemptConfig
 Owner *quietdelivery.RingReceiverV2ClientReview
 AudienceRequest []byte
 AudienceKeys map[string]ed25519.PublicKey
}
// Caller must hold the actual admitted authenticated socket, current
// application connection and the original in-memory claim (not reconstructed
// from persisted attempt). This method consumes one attempt, never retries.
func(s Server) deliverProspectiveMentionOnSocket(ctx context.Context,c prospectiveMentionSocketConfig,cap platform.Capability,ticket,handle,connection,senderTicket string,claim mentionReviewClaim,binding mentionReviewAudienceBinding,conn *websocket.Conn,in ringReceiverSocketInbox)bool{
 k:=claim.Binding.Key;ring:=c.Ring
 if c.Owner==nil||conn==nil||!validRingPresenceHandle(handle)||cap.Subject!=k.Recipient||cap.ServerScope!=ring.Scope||binding.Viewer!=k.Sender||len(c.AudienceRequest)!=32||len(c.AudienceKeys)==0{return false}
 // Genuine current authenticated account and both actual ticket contexts.
 if _,e:=s.socketAuth(ctx,ticket,cap);e!=nil{return false}
 sender,e:=ring.Tickets.Verify(senderTicket,time.Now());if e!=nil||sender.Subject!=k.Sender||sender.SessionID!=binding.Session||sender.SessionEpoch!=binding.SessionEpoch{return false}
 if _,e=s.socketAuth(ctx,senderTicket,sender);e!=nil{return false}
 challenge,e:=exchangeRingReceiverV2(ctx,conn,in,connection);if e!=nil{return false}
 q:=quietdelivery.RingReceiverV2Request{Scope:ring.Scope,Incarnation:ring.Incarnation,DeliveryEpoch:ring.DeliveryEpoch,Connection:challenge.frame.Connection,Challenge:challenge.frame.Challenge,EchoObservedAt:challenge.echoed.UnixMilli(),ChallengeExpiresAt:challenge.frame.ExpiresAt,Handle:handle}
 w,ws,e:=c.Owner.Fetch(ctx,ticket,q);if e!=nil||!verifyRingReceiverV2OwnerProof(ring.WitnessKey,time.Now(),ring.Scope,ring.Incarnation,ring.DeliveryEpoch,ticket,cap,challenge,w,ws){return false}
 fresh:=func()(mentionReviewAudienceBinding,mentionReviewSignedOwner,error){b:=binding;b.Challenge=platform.RandomID();proof,e:=c.Owner.FetchMentionAudience(ctx,c.AudienceRequest,ring.Tickets,senderTicket,b);return b,proof,e}
 b,proof,e:=fresh();if e!=nil{return false}
 var source quietdelivery.ProspectiveMentionSource
 if e=pgx.BeginFunc(ctx,s.Store.DB,func(tx pgx.Tx)error{var er error;source,er=s.Store.currentMentionPermitSource(ctx,tx,claim,ring.Incarnation,b,proof,c.AudienceKeys,"pending",nil);return er});e!=nil{return false}
 p,ps,e:=c.Owner.IssueMentionPermit(ctx,ring.PermitKey,ticket,w,ws,source);if e!=nil{return false}
 if e=s.Store.burnProspectiveMentionAttempt(ctx,ring,ticket,w,ws,p,ps,claim,b,proof,c.AudienceKeys);e!=nil{return false}
 acknowledged:=false;defer func(){if !acknowledged{s.Store.markMentionAttemptUnconfirmed(p)}}()
 frame:=mentionReceiverFrame{Type:"mention.receiver.delivery.v2",Connection:w.Connection,Challenge:w.Challenge,Dispatch:source.Dispatch,Nonce:platform.RandomID(),Channel:source.Channel,Message:source.Message,Reasons:source.Reasons}
 sent:=false
 writeCtx,cancel:=context.WithTimeout(ctx,750*time.Millisecond);defer cancel()
 e=pgx.BeginFunc(writeCtx,s.Store.DB,func(tx pgx.Tx)error{
  if e:=lockProspectiveWriterFence(writeCtx,tx,ring,p.Authority);e!=nil{return e}
  if _,e:=s.socketAuth(writeCtx,ticket,cap);e!=nil{return e}
  if _,e:=s.socketAuth(writeCtx,senderTicket,sender);e!=nil{return e}
  b:=binding;b.Challenge=platform.RandomID();fresh,e:=c.Owner.FetchMentionAudience(writeCtx,c.AudienceRequest,ring.Tickets,senderTicket,b);if e!=nil{return e}
  nonce:=platform.RandomID();confirm,cs,e:=c.Owner.RevalidateMentionPermit(writeCtx,ring.PermitKey,ticket,nonce,w,ws,p,ps);if e!=nil{return e}
  until,e:=s.Store.revalidateProspectiveMentionAttempt(writeCtx,tx,ring,ticket,w,ws,p,ps,claim,b,fresh,c.AudienceKeys,nonce,confirm,cs);if e!=nil{return e}
  select{case <-in.done:return errMentionReviewUnavailable;default:}
  sampled:=time.Now();var dbNow time.Time
  if e=tx.QueryRow(writeCtx,"SELECT clock_timestamp()").Scan(&dbNow);e!=nil{return e}
  end,_:=writeCtx.Deadline();deadline,ok:=voiceRingWriteDeadline(sampled,dbNow,until,end)
  if !ok||!time.Now().Before(deadline)||writeCtx.Err()!=nil{return errMentionReviewUnavailable}
  if e=conn.SetWriteDeadline(deadline);e!=nil{return e};sent=true;return conn.WriteJSON(frame)
 })
 if e!=nil||!sent{return false}
 raw,e:=in.next(ctx,time.UnixMilli(p.Authority.ExpiresAt));if e!=nil||!validMentionReceiverAck(raw,frame){return false}
 if _,e=s.socketAuth(ctx,ticket,cap);e!=nil{return false}
 acknowledged=s.Store.recordMentionSocketAck(ctx,p,claim,frame,raw);return acknowledged
}
