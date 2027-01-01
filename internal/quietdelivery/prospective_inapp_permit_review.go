package quietdelivery

// Review-only optional Workspace alert reference. Inbox entries, unread counts,
// message content and incoming-ring permits are deliberately different surfaces.
import (
    "bytes"
    "crypto/ed25519"
    "crypto/sha256"
    "encoding/hex"
    "encoding/json"
    "errors"
    "fmt"
    "time"

    "phara/internal/platform"
)

const ProspectiveInAppPermitTTL = time.Second
const ProspectiveInAppEventLifetime = 2 * time.Second

var errInAppPermit = errors.New("invalid prospective in-app permit")

type ProspectiveInAppEvent struct {
    Scope string
    Recipient int64
    Source string // task or document; never a caller-selected message body
    NotificationID int64
    CreatedAtMicros int64
}

// Dispatch identity intentionally excludes session/incarnation/delivery epoch.
// A notification row is one immutable attempt across tabs, retries and epochs.
// A collision denies availability rather than authorizing a second event.
func (e ProspectiveInAppEvent) DispatchID() (string, error) {
    if !platform.ValidID(e.Scope) || e.Recipient <= 0 || (e.Source != "task" && e.Source != "document") || e.NotificationID <= 0 || e.CreatedAtMicros <= 0 {
        return "", errInAppPermit
    }
    v := struct { Scope string; Recipient int64; Source string; NotificationID int64 }{e.Scope,e.Recipient,e.Source,e.NotificationID}
    raw, err := json.Marshal(v)
    if err != nil { return "", err }
    digest := sha256.Sum256(append([]byte("phara-prospective-workspace-alert-dispatch-v1\x00"),raw...))
    p := digest[:16]
    p[6]=(p[6]&0x0f)|0x80 // opaque deterministic UUIDv8
    p[8]=(p[8]&0x3f)|0x80
    return fmt.Sprintf("%x-%x-%x-%x-%x",p[:4],p[4:6],p[6:8],p[8:10],p[10:]),nil
}

// This is an actual owner-recorded browser lease, not an arbitrary device ID.
// Future receiver integration must use its privately bound connection and
// current same-origin session; possession of these public values alone grants nothing.
type ProspectiveInAppReceiver struct {
    Scope, Incarnation, DeliveryEpoch string
    Recipient int64
    SessionID string
    SessionEpoch int64
    LeaseID, ConnectionID string
    ExpiresAt int64 // UTC Unix milliseconds
}
func (r ProspectiveInAppReceiver) digest() ([32]byte,error) {
    if !platform.ValidID(r.Scope)||!platform.ValidID(r.Incarnation)||!platform.ValidID(r.DeliveryEpoch)||r.DeliveryEpoch==r.Incarnation||r.Recipient<=0||!platform.ValidID(r.SessionID)||r.SessionEpoch<=0||!platform.ValidID(r.LeaseID)||!platform.ValidID(r.ConnectionID)||r.ExpiresAt<=0 { return [32]byte{},errInAppPermit }
    raw,e:=json.Marshal(r);if e!=nil{return [32]byte{},e}
    return sha256.Sum256(append([]byte("phara-prospective-workspace-alert-receiver-v1\x00"),raw...)),nil
}

type ProspectiveInAppPermit struct {
    Event ProspectiveInAppEvent
    DispatchID, Incarnation, DeliveryEpoch string
    SessionID string
    SessionEpoch int64
    ReceiverDigest, GlobalDigest, RecipientDigest string
    GlobalGeneration, RecipientGeneration int64
    ObservedAt, ExpiresAt int64
}

func NewProspectiveInAppPermit(event ProspectiveInAppEvent,receiver ProspectiveInAppReceiver,global,recipient [32]byte,globalGeneration,recipientGeneration int64,now,until time.Time)(ProspectiveInAppPermit,error){
    d,e:=event.DispatchID();if e!=nil{return ProspectiveInAppPermit{},e}
    rd,e:=receiver.digest();if e!=nil{return ProspectiveInAppPermit{},e}
    p:=ProspectiveInAppPermit{Event:event,DispatchID:d,Incarnation:receiver.Incarnation,DeliveryEpoch:receiver.DeliveryEpoch,SessionID:receiver.SessionID,SessionEpoch:receiver.SessionEpoch,ReceiverDigest:hex.EncodeToString(rd[:]),GlobalDigest:hex.EncodeToString(global[:]),RecipientDigest:hex.EncodeToString(recipient[:]),GlobalGeneration:globalGeneration,RecipientGeneration:recipientGeneration,ObservedAt:now.UnixMilli(),ExpiresAt:until.UnixMilli()}
    if !p.validAt(now,event,receiver){return ProspectiveInAppPermit{},errInAppPermit}
    return p,nil
}
func (p ProspectiveInAppPermit) validAt(now time.Time,event ProspectiveInAppEvent,receiver ProspectiveInAppReceiver)bool{
    d,e:=event.DispatchID();rd,re:=receiver.digest();created:=time.UnixMicro(event.CreatedAtMicros)
    return e==nil&&re==nil&&!now.IsZero()&&p.Event==event&&p.DispatchID==d&&event.Scope==receiver.Scope&&event.Recipient==receiver.Recipient&&p.Incarnation==receiver.Incarnation&&p.DeliveryEpoch==receiver.DeliveryEpoch&&p.SessionID==receiver.SessionID&&p.SessionEpoch==receiver.SessionEpoch&&p.ReceiverDigest==hex.EncodeToString(rd[:])&&validPermitDigest(p.GlobalDigest)&&validPermitDigest(p.RecipientDigest)&&p.GlobalGeneration>0&&p.RecipientGeneration>0&&p.ObservedAt>0&&p.ObservedAt<=now.UnixMilli()&&p.ExpiresAt>now.UnixMilli()&&p.ExpiresAt-p.ObservedAt<=ProspectiveInAppPermitTTL.Milliseconds()&&p.ExpiresAt<=receiver.ExpiresAt&&created.UnixMilli()<=p.ObservedAt&&p.ExpiresAt<=created.Add(ProspectiveInAppEventLifetime).UnixMilli()
}
func ProspectiveInAppPermitBytes(p ProspectiveInAppPermit)([]byte,error){
    raw,e:=json.Marshal(p);if e!=nil{return nil,e}
    return append([]byte("phara-prospective-workspace-in-app-permit-v1\x00"),raw...),nil
}
func ProspectiveInAppPermitDigest(p ProspectiveInAppPermit)([32]byte,error){
    b,e:=ProspectiveInAppPermitBytes(p);if e!=nil{return [32]byte{},e};return sha256.Sum256(b),nil
}
func VerifyProspectiveInAppPermit(key ed25519.PublicKey,now time.Time,p ProspectiveInAppPermit,sig []byte,event ProspectiveInAppEvent,receiver ProspectiveInAppReceiver)bool{
    if len(key)!=ed25519.PublicKeySize||bytes.Equal(key,make([]byte,ed25519.PublicKeySize))||len(sig)!=ed25519.SignatureSize||!p.validAt(now,event,receiver){return false}
    raw,e:=ProspectiveInAppPermitBytes(p);return e==nil&&ed25519.Verify(key,raw,sig)
}
