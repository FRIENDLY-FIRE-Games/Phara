package quietdelivery

// Prospective private owner witness fetcher. Not an ordinary runtime, policy
// permit, delivery attempt or ACK. Use the existing exact TLS1.3 owner pin and
// dedicated client key. Never send the opaque handle to a public endpoint.
import (
    "bytes"
    "context"
    "crypto/ed25519"
    "crypto/sha256"
    "encoding/base64"
    "encoding/hex"
    "encoding/json"
    "io"
    "net/http"
    "net/url"
    "time"

    "phara/internal/platform"
)

const RingReceiverV2Path = "/internal/quiet-review/v2/ring-receiver"
const RingReceiverV2SignatureHeader = "X-Phara-Ring-Receiver-Signature"

type RingReceiverV2ClientReview struct {
    endpoint string
    client *http.Client
    proofKey ed25519.PublicKey
}

func NewRingReceiverV2ClientReview(origin string,c platform.PrivateMTLSConfigReview,key ed25519.PublicKey)(*RingReceiverV2ClientReview,error){
    if len(key)!=ed25519.PublicKeySize || bytes.Equal(key,make([]byte,ed25519.PublicKeySize)) { return nil,ErrRingReceiverProof }
    checked,e:=platform.InternalEndpoint(origin,"app","/readyz")
    if e!=nil{return nil,ErrRingReceiverProof}
    u,e:=url.Parse(checked)
    if e!=nil||u.Hostname()!="app"||u.Scheme!="https"{return nil,ErrRingReceiverProof}
    u.Path=RingReceiverV2Path
    client,e:=platform.NewPrivateMTLSClientReview(c,"app",RingReceiverV2ProofTTL)
    if e!=nil{return nil,ErrRingReceiverProof}
    transport,ok:=client.Transport.(*http.Transport);if !ok{return nil,ErrRingReceiverProof};transport.DisableCompression=true
    return &RingReceiverV2ClientReview{u.String(),client,append(ed25519.PublicKey(nil),key...)},nil
}

func(c *RingReceiverV2ClientReview) Close(){if c!=nil&&c.client!=nil{c.client.CloseIdleConnections()}}

func(c *RingReceiverV2ClientReview) Fetch(ctx context.Context,ticket string,q RingReceiverV2Request)(RingReceiverV2OwnerProof,[]byte,error){
    deny:=func()(RingReceiverV2OwnerProof,[]byte,error){return RingReceiverV2OwnerProof{},nil,ErrRingReceiverProof}
    if c==nil||c.client==nil||len(ticket)==0||len(ticket)>2048||!q.ValidAt(time.Now()){return deny()}
    raw,e:=json.Marshal(q)
    if e!=nil||len(raw)>2048{return deny()}
    req,e:=http.NewRequestWithContext(ctx,http.MethodPost,c.endpoint,bytes.NewReader(raw))
    if e!=nil{return deny()}
    req.Header.Set("Content-Type","application/json")
    req.Header.Set("Cache-Control","no-store")
    req.Header.Set("X-Phara-Capability",ticket)
    res,e:=c.client.Do(req)
    if e!=nil{return deny()}
    defer res.Body.Close()
    if res.StatusCode!=http.StatusOK||len(res.Header.Values("Cache-Control"))!=1||res.Header.Get("Cache-Control")!="no-store"||len(res.Header.Values("Content-Type"))!=1||res.Header.Get("Content-Type")!="application/json"||len(res.Header.Values("Content-Encoding"))!=0{return deny()}
    values:=res.Header.Values(RingReceiverV2SignatureHeader)
    if len(values)!=1||len(values[0])!=86{return deny()}
    sig,e:=base64.RawStdEncoding.Strict().DecodeString(values[0])
    if e!=nil||len(sig)!=ed25519.SignatureSize||base64.RawStdEncoding.EncodeToString(sig)!=values[0]{return deny()}
    body,e:=io.ReadAll(io.LimitReader(res.Body,2049))
    var p RingReceiverV2OwnerProof
    if e!=nil||len(body)==0||len(body)>2048||!platform.DecodeStrictJSON(body,&p){return deny()}
    canonical,e:=json.Marshal(p)
    now:=time.Now()
    digest:=sha256.Sum256([]byte(ticket))
    if e!=nil||!bytes.Equal(body,canonical)||!q.ValidAt(now)||p.Scope!=q.Scope||p.Incarnation!=q.Incarnation||p.DeliveryEpoch!=q.DeliveryEpoch||p.Connection!=q.Connection||p.Challenge!=q.Challenge||p.TicketDigest!=hex.EncodeToString(digest[:])||p.Recipient<=0||!platform.ValidID(p.SessionID)||p.SessionEpoch<=0||!platform.ValidID(p.DeviceLease)||p.ObservedAt<q.EchoObservedAt||p.ObservedAt>now.UnixMilli()||p.ExpiresAt<=now.UnixMilli()||p.ExpiresAt>q.ChallengeExpiresAt||p.ExpiresAt-p.ObservedAt>RingReceiverV2ProofTTL.Milliseconds()||!VerifyRingReceiverV2Signature(c.proofKey,p,sig){return deny()}
    return p,sig,nil
}

func(c *RingReceiverV2ClientReview) permitCall(ctx context.Context,ticket,path string,q RingPermitWireRequest)(RingPermitWireResponse,error){
    var zero RingPermitWireResponse
    if c==nil||c.client==nil||len(ticket)==0||len(ticket)>2048||(path!=RingPermitIssuePath&&path!=RingPermitRevalidatePath)||!VerifyRingReceiverV2Signature(c.proofKey,q.Witness,q.WitnessSignature){return zero,ErrRingReceiverProof}
    u,e:=url.Parse(c.endpoint);if e!=nil||u.Hostname()!="app"||u.Scheme!="https"||u.Path!=RingReceiverV2Path{return zero,ErrRingReceiverProof}
    u.Path=path;raw,e:=json.Marshal(q);if e!=nil||len(raw)>4096{return zero,ErrRingReceiverProof}
    req,e:=http.NewRequestWithContext(ctx,http.MethodPost,u.String(),bytes.NewReader(raw));if e!=nil{return zero,ErrRingReceiverProof}
    req.Header.Set("Content-Type","application/json");req.Header.Set("Cache-Control","no-store");req.Header.Set("X-Phara-Capability",ticket)
    res,e:=c.client.Do(req);if e!=nil{return zero,ErrRingReceiverProof};defer res.Body.Close()
    if res.StatusCode!=http.StatusOK||len(res.Header.Values("Cache-Control"))!=1||res.Header.Get("Cache-Control")!="no-store"||len(res.Header.Values("Content-Type"))!=1||res.Header.Get("Content-Type")!="application/json"||len(res.Header.Values("Content-Encoding"))!=0{return zero,ErrRingReceiverProof}
    b,e:=io.ReadAll(io.LimitReader(res.Body,4097));var out RingPermitWireResponse
    if e!=nil||len(b)==0||len(b)>4096||!platform.DecodeStrictJSON(b,&out)||len(out.Signature)!=ed25519.SignatureSize{return zero,ErrRingReceiverProof}
    canonical,e:=json.Marshal(out);if e!=nil||!bytes.Equal(canonical,b){return zero,ErrRingReceiverProof}
    return out,nil
}
func(c *RingReceiverV2ClientReview) IssuePermit(ctx context.Context,key ed25519.PublicKey,ticket,dispatch string,w RingReceiverV2OwnerProof,ws []byte)(ProspectiveRingPermit,[]byte,error){
    out,e:=c.permitCall(ctx,ticket,RingPermitIssuePath,RingPermitWireRequest{DispatchID:dispatch,Witness:w,WitnessSignature:ws})
    if e!=nil||out.Confirmation!=(ProspectiveRingRevalidation{})||!VerifyProspectiveRingPermit(key,time.Now(),out.Permit,out.Signature,w,dispatch){return ProspectiveRingPermit{},nil,ErrRingReceiverProof}
    return out.Permit,out.Signature,nil
}
func(c *RingReceiverV2ClientReview) RevalidatePermit(ctx context.Context,key ed25519.PublicKey,ticket,nonce string,w RingReceiverV2OwnerProof,ws []byte,p ProspectiveRingPermit,ps []byte)(ProspectiveRingRevalidation,[]byte,error){
    if !VerifyProspectiveRingPermit(key,time.Now(),p,ps,w,p.DispatchID){return ProspectiveRingRevalidation{},nil,ErrRingReceiverProof}
    out,e:=c.permitCall(ctx,ticket,RingPermitRevalidatePath,RingPermitWireRequest{DispatchID:p.DispatchID,Nonce:nonce,Witness:w,WitnessSignature:ws,Permit:p,PermitSignature:ps})
    if e!=nil||out.Permit!=(ProspectiveRingPermit{})||!VerifyProspectiveRingRevalidation(key,time.Now(),p,nonce,out.Confirmation,out.Signature){return ProspectiveRingRevalidation{},nil,ErrRingReceiverProof}
    return out.Confirmation,out.Signature,nil
}
