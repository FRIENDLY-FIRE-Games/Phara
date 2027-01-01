package messenger

// Future explicit runtime, not constructed by ordinary startup. The existing
// v1 path stays unchanged when nil. Once a reviewed cutover installs this
// runtime, v1 may deliver reactions but never optional rings.
import (
    "bytes"
    "context"
    "crypto/sha256"
    "encoding/base64"
    "encoding/hex"
    "time"

    "github.com/gorilla/websocket"
    "github.com/jackc/pgx/v5"
    "phara/internal/platform"
    "phara/internal/quietdelivery"
)

type prospectiveRingRuntime struct{
    config prospectiveRingAttemptConfig
    owner *quietdelivery.RingReceiverV2ClientReview
}
func validRingPresenceHandle(v string)bool{
    d,e:=base64.RawURLEncoding.Strict().DecodeString(v)
    return e==nil&&len(d)==32&&base64.RawURLEncoding.EncodeToString(d)==v
}
func(s Store) markProspectiveRingUnconfirmed(p quietdelivery.ProspectiveRingPermit){
    digest,e:=quietdelivery.ProspectiveRingPermitDigest(p);if e!=nil{return}
    ctx,cancel:=context.WithTimeout(context.Background(),500*time.Millisecond);defer cancel()
    _,_=s.DB.Exec(ctx,`UPDATE public.messenger_quiet_prospective_attempts SET unconfirmed_at=clock_timestamp() WHERE dispatch_id=$1::uuid AND delivery_epoch=$2::uuid AND permit_binding_sha256=$3 AND acknowledged_at IS NULL AND unconfirmed_at IS NULL`,p.DispatchID,p.DeliveryEpoch,digest[:])
}
func(s Store) recordProspectiveRingAck(ctx context.Context,p quietdelivery.ProspectiveRingPermit,frame ringReceiverDeliveryV2,raw []byte)bool{
    if _,ok:=decodeRingReceiverAckV2(raw,frame);!ok||frame.Dispatch!=p.DispatchID{return false}
    digest,e:=quietdelivery.ProspectiveRingPermitDigest(p);if e!=nil{return false}
    ack:=sha256.Sum256(append([]byte("phara-prospective-ring-app-ack-v2\x00"),raw...))
    tag,e:=s.DB.Exec(ctx,`UPDATE public.messenger_quiet_prospective_attempts SET app_ack_sha256=$4,acknowledged_at=clock_timestamp() WHERE dispatch_id=$1::uuid AND delivery_epoch=$2::uuid AND permit_binding_sha256=$3 AND acknowledged_at IS NULL AND unconfirmed_at IS NULL AND expires_at>clock_timestamp() AND EXISTS(SELECT 1 FROM public.messenger_quiet_prospective_epochs ep WHERE ep.delivery_epoch=$2::uuid AND ep.committed_at IS NOT NULL AND ep.retired_at IS NULL)`,p.DispatchID,p.DeliveryEpoch,digest[:],ack[:])
    return e==nil&&tag.RowsAffected()==1
}
// This method owns the single socket writer and one ephemeral attempt. No
// persisted attempt can be resumed. Returning false closes v2 on protocol or
// write failure, while current policy denial is silent (no sender disclosure).
func(rt *prospectiveRingRuntime) deliver(ctx context.Context,s Server,h *VoiceSocialHub,sub *voiceSocialSubscription,cap platform.Capability,ticket,client,handle,connection string,e socialEnvelope,conn *websocket.Conn,in ringReceiverSocketInbox)bool{
    if rt==nil||rt.owner==nil||e.event.Type!="voice.ring"||e.event.PolicyVersion==nil||!platform.ValidID(e.event.RingID)||!h.deliverable(sub,e,s.now()){return true}
    c:=rt.config
    w,ws,err:=negotiateActualRingReceiverV2(ctx,s,h,sub,cap,ticket,client,handle,connection,c.Incarnation,c.DeliveryEpoch,c.WitnessKey,rt.owner,conn,in)
    if err!=nil{return false}
    p,ps,err:=rt.owner.IssuePermit(ctx,c.PermitKey,ticket,e.event.RingID,w,ws)
    if err!=nil{return true}
    if err=s.Store.burnProspectiveRingAttempt(ctx,c,ticket,e.event.RingID,e.source.account,*e.event.PolicyVersion,w,ws,p,ps);err!=nil{return true}
    acknowledged:=false
    defer func(){if !acknowledged{s.Store.markProspectiveRingUnconfirmed(p)}}()
    frame:=ringReceiverDeliveryV2{Type:"ring.receiver.delivery.v2",Connection:w.Connection,Challenge:w.Challenge,Dispatch:p.DispatchID,Nonce:platform.RandomID(),Event:e.event}
    sent:=false
    writeFailed:=false
    writeCtx,cancel:=context.WithTimeout(ctx,750*time.Millisecond)
    defer cancel()
    // The durable burn is already committed. This second transaction keeps
    // current writer projections, original attempt and local recipient policy
    // locked until the one bounded WS write. It never writes on uncertain proof.
    err=pgx.BeginFunc(writeCtx,s.Store.DB,func(tx pgx.Tx)error{
        if er:=lockProspectiveWriterFence(writeCtx,tx,c,p);er!=nil{return er}
        var lock bool
        if er:=tx.QueryRow(writeCtx,`SELECT pg_try_advisory_xact_lock(hashtextextended('messenger:voice-social:'||$1::bigint::text,0))`,p.Recipient).Scan(&lock);er!=nil||!lock{return errProspectiveRingAttempt}
        pref,er:=readVoiceSocialPreferences(writeCtx,tx,p.Recipient);if er!=nil||!voiceRingPolicyMatches(pref,e.source.account,*e.event.PolicyVersion){return errProspectiveRingAttempt}
        digest,er:=quietdelivery.ProspectiveRingPermitDigest(p);if er!=nil{return er}
        var receipt,receiver []byte;var expires time.Time
        if er=tx.QueryRow(writeCtx,`SELECT permit_binding_sha256,receiver_binding_sha256,expires_at FROM public.messenger_quiet_prospective_attempts WHERE dispatch_id=$1::uuid AND delivery_epoch=$2::uuid AND recipient_id=$3 AND surface='incoming-ring' AND acknowledged_at IS NULL AND unconfirmed_at IS NULL FOR SHARE`,p.DispatchID,p.DeliveryEpoch,p.Recipient).Scan(&receipt,&receiver,&expires);er!=nil||!bytes.Equal(receipt,digest[:])||hex.EncodeToString(receiver)!=p.ReceiverDigest||expires.UnixMilli()!=p.ExpiresAt{return errProspectiveRingAttempt}
        source,er:=s.Voice.socialByID(writeCtx,e.source.id)
        if er!=nil||source!=e.source||!currentRingReceiverV2Peer(writeCtx,s,h,sub,cap,ticket,client){return errProspectiveRingAttempt}
        // One fresh owner check, no extra burn and no extension of expiry.
        nonce:=platform.RandomID()
        confirm,cs,er:=rt.owner.RevalidatePermit(writeCtx,c.PermitKey,ticket,nonce,w,ws,p,ps)
        if er!=nil||!quietdelivery.VerifyProspectiveRingRevalidation(c.PermitKey,time.Now(),p,nonce,confirm,cs)||!h.deliverable(sub,e,s.now()){return errProspectiveRingAttempt}
        select{case <-in.done:return errRingReceiverSocket;default:}
        sampled:=time.Now();var dbNow time.Time
        if er=tx.QueryRow(writeCtx,`SELECT clock_timestamp()`).Scan(&dbNow);er!=nil{return er}
        end,_:=writeCtx.Deadline()
        limit:=expires
        if e.event.ExpiresAt.Before(limit){limit=e.event.ExpiresAt}
        deadline,valid:=voiceRingWriteDeadline(sampled,dbNow,limit,end)
        ownerDeadline:=time.UnixMilli(confirm.ExpiresAt)
        if ownerDeadline.Before(deadline){deadline=ownerDeadline}
        if !valid||!time.Now().Before(deadline)||writeCtx.Err()!=nil||!h.deliverable(sub,e,s.now()){return errProspectiveRingAttempt}
        if er=conn.SetWriteDeadline(deadline);er!=nil{writeFailed=true;return er}
        sent=true // no retry even if WriteJSON or later commit fails
        if er=conn.WriteJSON(frame);er!=nil{writeFailed=true;return er}
        return nil
    })
    if err!=nil{return !sent&&!writeFailed}
    if !sent{return true}
    raw,err:=in.next(ctx,time.UnixMilli(p.ExpiresAt));if err!=nil{return false}
    if _,ok:=decodeRingReceiverAckV2(raw,frame);!ok{return false}
    if !currentRingReceiverV2Peer(ctx,s,h,sub,cap,ticket,client){return false}
    acknowledged=s.Store.recordProspectiveRingAck(ctx,p,frame,raw)
    return true
}
