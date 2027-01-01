package quietdelivery

// A prospective optional ring permit is distinct from a receiver witness,
// and never proves delivery. Only the owner transaction may sign and burn it.
import (
    "bytes"
    "crypto/ed25519"
    "crypto/sha256"
    "encoding/hex"
    "encoding/json"
    "time"

    "phara/internal/platform"
)

const ProspectiveRingPermitTTL=time.Second
const prospectiveRingPermitDomain="phara-prospective-incoming-ring-permit-v1\x00"

type ProspectiveRingPermit struct {
    Scope,Incarnation,DeliveryEpoch,DispatchID string
    Recipient int64
    SessionID string
    SessionEpoch int64
    ReceiverDigest,GlobalDigest,RecipientDigest string
    GlobalGeneration,RecipientGeneration int64
    ObservedAt,ExpiresAt int64
}

func ReceiverProofDigest(p RingReceiverV2OwnerProof)(string,error){
    b,e:=RingReceiverV2SigningBytes(p);if e!=nil{return "",e}
    d:=sha256.Sum256(b);return hex.EncodeToString(d[:]),nil
}
func validPermitDigest(x string)bool{
    d,e:=hex.DecodeString(x);return e==nil&&len(d)==32&&hex.EncodeToString(d)==x&&!bytes.Equal(d,make([]byte,32))
}
func(p ProspectiveRingPermit) validAt(now time.Time)bool{
    n:=now.UnixMilli()
    return !now.IsZero()&&platform.ValidID(p.Scope)&&platform.ValidID(p.Incarnation)&&platform.ValidID(p.DeliveryEpoch)&&p.DeliveryEpoch!=p.Incarnation&&platform.ValidID(p.DispatchID)&&p.Recipient>0&&platform.ValidID(p.SessionID)&&p.SessionEpoch>0&&validPermitDigest(p.ReceiverDigest)&&validPermitDigest(p.GlobalDigest)&&validPermitDigest(p.RecipientDigest)&&p.GlobalGeneration>0&&p.RecipientGeneration>0&&p.ObservedAt>0&&p.ObservedAt<=n&&p.ExpiresAt>n&&p.ExpiresAt-p.ObservedAt<=ProspectiveRingPermitTTL.Milliseconds()
}
func ProspectiveRingPermitBytes(p ProspectiveRingPermit)([]byte,error){
    raw,e:=json.Marshal(p);if e!=nil{return nil,e}
    return append([]byte(prospectiveRingPermitDomain),raw...),nil
}
func ProspectiveRingPermitDigest(p ProspectiveRingPermit)([32]byte,error){
    b,e:=ProspectiveRingPermitBytes(p);if e!=nil{return [32]byte{},e};return sha256.Sum256(b),nil
}
func VerifyProspectiveRingPermit(key ed25519.PublicKey,now time.Time,p ProspectiveRingPermit,sig []byte,witness RingReceiverV2OwnerProof,dispatch string)bool{
    d,e:=ReceiverProofDigest(witness)
    if e!=nil||len(key)!=ed25519.PublicKeySize||bytes.Equal(key,make([]byte,ed25519.PublicKeySize))||len(sig)!=ed25519.SignatureSize||!p.validAt(now)||p.DispatchID!=dispatch||p.Scope!=witness.Scope||p.Incarnation!=witness.Incarnation||p.DeliveryEpoch!=witness.DeliveryEpoch||p.Recipient!=witness.Recipient||p.SessionID!=witness.SessionID||p.SessionEpoch!=witness.SessionEpoch||p.ReceiverDigest!=d||p.ObservedAt<witness.ObservedAt||p.ExpiresAt>witness.ExpiresAt{return false}
    body,e:=ProspectiveRingPermitBytes(p)
    return e==nil&&ed25519.Verify(key,body,sig)
}

type ProspectiveRingRevalidation struct {
    Nonce,PermitDigest string
    ObservedAt,ExpiresAt int64
}
func ProspectiveRingRevalidationBytes(r ProspectiveRingRevalidation)([]byte,error){
    raw,e:=json.Marshal(r);if e!=nil{return nil,e}
    return append([]byte("phara-prospective-incoming-ring-revalidate-v1\x00"),raw...),nil
}
func VerifyProspectiveRingRevalidation(key ed25519.PublicKey,now time.Time,p ProspectiveRingPermit,nonce string,r ProspectiveRingRevalidation,sig []byte)bool{
    d,e:=ProspectiveRingPermitDigest(p)
    if e!=nil||len(key)!=ed25519.PublicKeySize||len(sig)!=ed25519.SignatureSize||!p.validAt(now)||!platform.ValidID(nonce)||nonce==p.DispatchID||r.Nonce!=nonce||r.PermitDigest!=hex.EncodeToString(d[:])||r.ObservedAt<p.ObservedAt||r.ObservedAt>now.UnixMilli()||r.ExpiresAt<=now.UnixMilli()||r.ExpiresAt>p.ExpiresAt||r.ExpiresAt-r.ObservedAt>250{return false}
    raw,e:=ProspectiveRingRevalidationBytes(r);return e==nil&&ed25519.Verify(key,raw,sig)
}

type RingPermitWireRequest struct{
    DispatchID,Nonce string
    Witness RingReceiverV2OwnerProof
    WitnessSignature []byte
    Permit ProspectiveRingPermit
    PermitSignature []byte
}
type RingPermitWireResponse struct {
    Permit ProspectiveRingPermit
    Confirmation ProspectiveRingRevalidation
    Signature []byte
}
const RingPermitIssuePath="/internal/quiet-review/v2/ring-permit"
const RingPermitRevalidatePath="/internal/quiet-review/v2/ring-revalidate"
