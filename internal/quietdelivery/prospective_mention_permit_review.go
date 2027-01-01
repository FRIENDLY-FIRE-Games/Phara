package quietdelivery

// Messenger mention alert permits are deliberately distinct from Workspace
// and incoming-ring permits. The connection witness is only a receiver proof.
import (
    "bytes"
    "crypto/ed25519"
    "crypto/sha256"
    "encoding/hex"
    "encoding/json"
    "time"

    "phara/internal/platform"
)

// Exact immutable committed event and narrowed reasons. The authenticated
// Messenger writer must independently prove these values against its catalogue.
// The owner cannot infer channel ACL from its independent database.
type ProspectiveMentionSource struct {
    Scope, Incarnation, Channel, Message, Dispatch, ClaimLease string
    MessageVersion, Sender, Recipient, Membership int64
    OriginalReasons, Reasons int16
    CreatedAtMicros, ClaimUntilMicros int64
}
func (s ProspectiveMentionSource) ValidAt(now time.Time) bool {
    created:=time.UnixMicro(s.CreatedAtMicros)
    until:=time.UnixMicro(s.ClaimUntilMicros)
    return !now.IsZero()&&platform.ValidID(s.Scope)&&platform.ValidID(s.Incarnation)&&platform.ValidID(s.Channel)&&platform.ValidID(s.Message)&&platform.ValidID(s.Dispatch)&&platform.ValidID(s.ClaimLease)&&s.MessageVersion==1&&s.Sender>0&&s.Recipient>0&&s.Sender!=s.Recipient&&s.Membership>0&&s.OriginalReasons>=1&&s.OriginalReasons<=7&&s.Reasons>=1&&s.Reasons<=7&&s.Reasons &^ s.OriginalReasons==0&&s.CreatedAtMicros>0&&!created.After(now)&&now.Before(created.Add(5*time.Second))&&until.After(now)&&until.Sub(now)<=2*time.Second
}

type ProspectiveMentionPermit struct {
    Source ProspectiveMentionSource
    Authority ProspectiveRingPermit // common policy/connection fields only, never a ring signature
}
func ProspectiveMentionPermitBytes(p ProspectiveMentionPermit)([]byte,error){
    raw,e:=json.Marshal(p);if e!=nil{return nil,e}
    return append([]byte("phara-prospective-messenger-mention-inapp-v1\x00"),raw...),nil
}
func ProspectiveMentionPermitDigest(p ProspectiveMentionPermit)([32]byte,error){
    b,e:=ProspectiveMentionPermitBytes(p);if e!=nil{return [32]byte{},e};return sha256.Sum256(b),nil
}
func VerifyProspectiveMentionPermit(key ed25519.PublicKey,now time.Time,p ProspectiveMentionPermit,sig []byte,w RingReceiverV2OwnerProof,source ProspectiveMentionSource)bool{
    a:=p.Authority;receiver,e:=ReceiverProofDigest(w)
    if e!=nil||len(key)!=ed25519.PublicKeySize||bytes.Equal(key,make([]byte,ed25519.PublicKeySize))||len(sig)!=ed25519.SignatureSize||p.Source!=source||!source.ValidAt(now)||!a.validAt(now)||a.DispatchID!=source.Dispatch||a.Scope!=source.Scope||a.Incarnation!=source.Incarnation||a.Recipient!=source.Recipient||a.Scope!=w.Scope||a.Incarnation!=w.Incarnation||a.DeliveryEpoch!=w.DeliveryEpoch||a.Recipient!=w.Recipient||a.SessionID!=w.SessionID||a.SessionEpoch!=w.SessionEpoch||a.ReceiverDigest!=receiver||a.ObservedAt<w.ObservedAt||a.ExpiresAt>w.ExpiresAt||a.ExpiresAt>time.UnixMicro(source.ClaimUntilMicros).UnixMilli()||a.ExpiresAt>time.UnixMicro(source.CreatedAtMicros).Add(5*time.Second).UnixMilli(){return false}
    raw,e:=ProspectiveMentionPermitBytes(p);return e==nil&&ed25519.Verify(key,raw,sig)
}

type ProspectiveMentionRevalidation struct {Nonce,PermitDigest string;ObservedAt,ExpiresAt int64}
func ProspectiveMentionRevalidationBytes(r ProspectiveMentionRevalidation)([]byte,error){
    raw,e:=json.Marshal(r);if e!=nil{return nil,e}
    return append([]byte("phara-prospective-messenger-mention-inapp-revalidate-v1\x00"),raw...),nil
}
func VerifyProspectiveMentionRevalidation(key ed25519.PublicKey,now time.Time,p ProspectiveMentionPermit,nonce string,r ProspectiveMentionRevalidation,sig []byte)bool{
    d,e:=ProspectiveMentionPermitDigest(p);a:=p.Authority
    if e!=nil||len(key)!=ed25519.PublicKeySize||len(sig)!=ed25519.SignatureSize||!a.validAt(now)||!p.Source.ValidAt(now)||!platform.ValidID(nonce)||nonce==a.DispatchID||r.Nonce!=nonce||r.PermitDigest!=hex.EncodeToString(d[:])||r.ObservedAt<a.ObservedAt||r.ObservedAt>now.UnixMilli()||r.ExpiresAt<=now.UnixMilli()||r.ExpiresAt>a.ExpiresAt||r.ExpiresAt-r.ObservedAt>250{return false}
    raw,e:=ProspectiveMentionRevalidationBytes(r);return e==nil&&ed25519.Verify(key,raw,sig)
}
