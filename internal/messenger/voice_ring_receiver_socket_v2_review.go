package messenger

// Review-only serial WebSocket exchange. One reader owns the connection;
// the caller's single writer consumes only the exact pending frame. Existing
// v1 remains untouched until a separately reviewed runtime is installed.
import (
    "bytes"
    "context"
    "crypto/ed25519"
    "encoding/json"
    "errors"
    "time"

    "github.com/gorilla/websocket"
    "phara/internal/platform"
    "phara/internal/quietdelivery"
)

var errRingReceiverSocket=errors.New("prospective ring receiver socket unavailable")
type ringReceiverSocketInbox struct {
    frames chan []byte
    done chan struct{}
}
func startRingReceiverSocketReader(conn *websocket.Conn) ringReceiverSocketInbox {
    in:=ringReceiverSocketInbox{make(chan []byte,1),make(chan struct{})}
    go func(){
        defer close(in.done)
        for{
            kind,raw,e:=conn.ReadMessage()
            if e!=nil||kind!=websocket.TextMessage||len(raw)==0||len(raw)>2048{return}
            select{case in.frames<-raw:default:return}
        }
    }()
    return in
}
func(in ringReceiverSocketInbox) next(ctx context.Context,deadline time.Time)([]byte,error){
    if in.frames==nil||in.done==nil||!deadline.After(time.Now()){return nil,errRingReceiverSocket}
    timer:=time.NewTimer(time.Until(deadline));defer timer.Stop()
    select{
    case <-ctx.Done():return nil,errRingReceiverSocket
    case <-timer.C:return nil,errRingReceiverSocket
    case <-in.done:return nil,errRingReceiverSocket
    case raw:=<-in.frames:
        select{case <-in.done:return nil,errRingReceiverSocket;default:}
        if ctx.Err()!=nil||!deadline.After(time.Now()){return nil,errRingReceiverSocket}
        return raw,nil
    }
}
// The actual caller must own the single writer and use the exact socket's
// reader pump. A challenge is per optional ring, not a forever readiness bit.
func exchangeRingReceiverV2(ctx context.Context,conn *websocket.Conn,in ringReceiverSocketInbox,connection string)(ringReceiverV2Challenge,error){
    var zero ringReceiverV2Challenge
    if conn==nil||!platform.ValidID(connection)||ctx.Err()!=nil{return zero,errRingReceiverSocket}
    c:=newRingReceiverV2Challenge(time.Now());c.frame.Connection=connection
    if e:=conn.SetWriteDeadline(c.deadline);e!=nil{return zero,e}
    if e:=conn.WriteJSON(c.frame);e!=nil{return zero,e}
    raw,e:=in.next(ctx,c.deadline);if e!=nil{return zero,e}
    echo,ok:=decodeRingReceiverV2Echo(raw)
    if !ok||!c.consume(time.Now(),echo){return zero,errRingReceiverSocket}
    return c,nil
}
func negotiateActualRingReceiverV2(ctx context.Context,s Server,h *VoiceSocialHub,sub *voiceSocialSubscription,cap platform.Capability,ticket,client,handle,connection,inc,epoch string,key ed25519.PublicKey,owner *quietdelivery.RingReceiverV2ClientReview,conn *websocket.Conn,in ringReceiverSocketInbox)(ringReceiverV2OwnerProof,[]byte,error){
    deny:=func()(ringReceiverV2OwnerProof,[]byte,error){return ringReceiverV2OwnerProof{},nil,errRingReceiverSocket}
    if owner==nil||!currentRingReceiverV2Peer(ctx,s,h,sub,cap,ticket,client){return deny()}
    c,e:=exchangeRingReceiverV2(ctx,conn,in,connection);if e!=nil{return deny()}
    request:=quietdelivery.RingReceiverV2Request{Scope:cap.ServerScope,Incarnation:inc,DeliveryEpoch:epoch,Connection:c.frame.Connection,Challenge:c.frame.Challenge,EchoObservedAt:c.echoed.UnixMilli(),ChallengeExpiresAt:c.frame.ExpiresAt,Handle:handle}
    w,sig,e:=owner.Fetch(ctx,ticket,request)
    if e!=nil||!confirmRingReceiverV2Peer(ctx,s,h,sub,cap,ticket,client,inc,epoch,key,&c,w,sig){return deny()}
    return w,sig,nil
}

type ringReceiverDeliveryV2 struct{
    Type string `json:"type"`
    Connection string `json:"connection"`
    Challenge string `json:"challenge"`
    Dispatch string `json:"dispatch"`
    Nonce string `json:"nonce"`
    Event VoiceSocialEvent `json:"event"`
}
type ringReceiverAckV2 struct{
    Type string `json:"type"`
    Connection string `json:"connection"`
    Challenge string `json:"challenge"`
    Dispatch string `json:"dispatch"`
    Nonce string `json:"nonce"`
}
func decodeRingReceiverAckV2(raw []byte,frame ringReceiverDeliveryV2)(ringReceiverAckV2,bool){
    var a ringReceiverAckV2
    if len(raw)==0||len(raw)>512||!platform.DecodeStrictJSON(raw,&a)||a.Type!="ring.receiver.ack.v2"||!platform.ValidID(a.Connection)||!platform.ValidID(a.Challenge)||!platform.ValidID(a.Dispatch)||!platform.ValidID(a.Nonce)||a.Connection!=frame.Connection||a.Challenge!=frame.Challenge||a.Dispatch!=frame.Dispatch||a.Nonce!=frame.Nonce{return a,false}
    canonical,e:=json.Marshal(a);return a,e==nil&&bytes.Equal(canonical,raw)
}
