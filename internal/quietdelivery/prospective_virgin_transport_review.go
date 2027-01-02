package quietdelivery

// Explicit virgin-only admission transport. It authorizes no runtime delivery,
// old closure recovery, new account admission, or automatic epoch opening.
import (
 "bytes"
 "context"
 "crypto/ed25519"
 "encoding/json"
 "io"
 "net"
 "net/http"
 "net/netip"
 "time"

 "phara/internal/platform"
)

const VirginEpochHost = "messenger:8446"
const VirginEpochAbsencePath = "/internal/quiet-epoch/v1/virgin/absence"
const VirginEpochPreparePath = "/internal/quiet-epoch/v1/virgin/prepare"
const VirginEpochCommitPath = "/internal/quiet-epoch/v1/virgin/commit"
const virginEpochWireLimit = 1 << 20

type VirginEpochPin struct {
 Binding ProspectiveFenceBinding
 OwnerKey, WriterKey, ReleaseDigest [32]byte
}
func(p VirginEpochPin) Valid()bool{return p.Binding.valid()&&p.OwnerKey!=([32]byte{})&&p.WriterKey!=([32]byte{})&&p.OwnerKey!=p.WriterKey&&p.ReleaseDigest!=([32]byte{})}
func(p VirginEpochPin) seed(s ProspectiveFenceSeed)bool{_,e:=s.Digest();return e==nil&&p.Valid()&&s.Binding==p.Binding&&s.OwnerKey==p.OwnerKey&&s.WriterKey==p.WriterKey}
type VirginEpochAbsence struct{ Proof ProspectiveVirginClosureProof; Signature []byte }
type VirginEpochPrepare struct {
 Seed ProspectiveFenceSeed
 Absence VirginEpochAbsence
 Approval ProspectiveEpochApproval
 Signature []byte
}
type VirginEpochPrepared struct {Receipt ProspectiveEpochReceipt; Signature []byte}
type VirginEpochCommit struct {
 Prepare VirginEpochPrepare
 Writer VirginEpochPrepared
 Commit ProspectiveEpochCommit
 Signature []byte
}
// A distinct postcommit writer confirmation is not the earlier prepared
// receipt. Its timestamp and exact owner commit digest originate in the
// actual durable writer row; it is not an app delivery or runtime activation.
type VirginEpochCommitted struct{
 Binding ProspectiveFenceBinding
 SeedDigest, OwnerCommitDigest [32]byte
 CommittedAt time.Time
}
type SignedVirginEpochCommitted struct { Confirmation VirginEpochCommitted; Signature []byte }
func(p VirginEpochPin) VerifyAbsence(a VirginEpochAbsence,now time.Time)bool{
 if !p.Valid()||a.Proof.Binding!=p.Binding||a.Proof.ReleaseDigest!=p.ReleaseDigest{return false}
 _,e:=VerifyProspectiveVirginClosure(a.Proof,a.Signature,p.WriterKey,now);return e==nil
}
func(p VirginEpochPin) VerifyPrepare(q VirginEpochPrepare,now time.Time)bool{
 if !p.seed(q.Seed)||!p.VerifyAbsence(q.Absence,now)||q.Approval.ReleaseDigest!=p.ReleaseDigest||q.Approval.PredecessorEvent!=q.Absence.Proof.ClosureEvent{return false}
 h,e:=VerifyProspectiveVirginClosure(q.Absence.Proof,q.Absence.Signature,p.WriterKey,now);if e!=nil||h!=q.Approval.ClosureDigest{return false}
 _,e=VerifyProspectiveEpochApproval(q.Seed,q.Approval,q.Signature,now);return e==nil
}
func(p VirginEpochPin) VerifyPrepared(q VirginEpochPrepare,r VirginEpochPrepared,now time.Time)bool{
 if !p.VerifyPrepare(q,now){return false};_,e:=VerifyProspectiveEpochReceipt(q.Seed,q.Approval,q.Signature,r.Receipt,r.Signature,now);return e==nil
}
func(p VirginEpochPin) VerifyCommit(q VirginEpochCommit,now time.Time)([32]byte,error){
 if !p.VerifyPrepared(q.Prepare,q.Writer,now){return [32]byte{},errFenceWire}
 return VerifyProspectiveEpochCommit(q.Prepare.Seed,q.Prepare.Approval,q.Prepare.Signature,q.Writer.Receipt,q.Writer.Signature,q.Commit,q.Signature,now)
}
func virginCommittedBytes(p VirginEpochPin,q VirginEpochCommit,c VirginEpochCommitted,now time.Time)([]byte,error){
 h,e:=p.VerifyCommit(q,now);if e!=nil||c.Binding!=p.Binding||c.SeedDigest!=q.Commit.SeedDigest||c.OwnerCommitDigest!=h||c.CommittedAt.Before(q.Commit.CommittedAt)||!epochLive(now,c.CommittedAt,q.Commit.ExpiresAt){return nil,errFenceWire}
 c.CommittedAt=epochTime(c.CommittedAt)
 return canonicalFenceBytes("phara-prospective-virgin-writer-committed-v1",c)
}
func SignVirginEpochCommitted(p VirginEpochPin,q VirginEpochCommit,c VirginEpochCommitted,k ed25519.PrivateKey,now time.Time)([]byte,error){
 b,e:=virginCommittedBytes(p,q,c,now);if e!=nil||!validFencePrivate(k,p.WriterKey){return nil,errFenceWire};return ed25519.Sign(k,b),nil
}
func(p VirginEpochPin) VerifyCommitted(q VirginEpochCommit,r SignedVirginEpochCommitted,now time.Time)bool{
 b,e:=virginCommittedBytes(p,q,r.Confirmation,now);return e==nil&&epochVerify(p.WriterKey,b,r.Signature)
}
// Canonical bounded wire only. Reject unknown, duplicate, noncanonical and
// trailing JSON; fixed endpoint and independently authenticated TLS peer.
func ReadVirginEpochWire(r io.Reader,out any)bool{
 raw,e:=io.ReadAll(io.LimitReader(r,virginEpochWireLimit+1));if e!=nil||len(raw)>virginEpochWireLimit||!platform.DecodeStrictJSON(raw,out){return false}
 canonical,e:=json.Marshal(out);return e==nil&&bytes.Equal(raw,canonical)
}
func WriteVirginEpochWire(w http.ResponseWriter,out any)bool{
 raw,e:=json.Marshal(out);if e!=nil||len(raw)>virginEpochWireLimit{return false}
 w.Header().Set("Content-Type","application/json");w.Header().Set("Cache-Control","no-store");w.WriteHeader(http.StatusOK);_,_=w.Write(raw);return true
}
func VirginEpochRequestOK(r *http.Request,pin [32]byte)bool{
 return r.Method==http.MethodPost&&r.Host==VirginEpochHost&&r.URL.RawPath==""&&r.URL.RawQuery==""&&!r.URL.ForceQuery&&r.Header.Get("Content-Type")=="application/json"&&fenceRuntimePeer(r.TLS,pin)
}
type VirginEpochClient struct{pin VirginEpochPin;http *http.Client}
func NewVirginEpochClient(pin VirginEpochPin,tls platform.PrivateMTLSConfigReview)(*VirginEpochClient,error){
 if !pin.Valid(){return nil,errFenceWire}
 c,e:=platform.NewPrivateMTLSClientReview(tls,"messenger",2*time.Second);if e!=nil{return nil,e}
 return &VirginEpochClient{pin,c},nil
}
// A real Compose app shares more than one network with Messenger. Only the
// dedicated admission interface serves 8446. Pin its numeric dial address
// without changing URL/Host, TLS hostname, chain verification or SPKI.
func pinnedVirginEpochDialAddress(writerIP,network,addr string)(string,error){
 ip,e:=netip.ParseAddr(writerIP);if e!=nil||!ip.Is4()||!ip.IsPrivate()||ip.String()!=writerIP||network!="tcp"||addr!=VirginEpochHost{return "",errFenceWire}
 return net.JoinHostPort(ip.String(),"8446"),nil
}
func NewPinnedVirginEpochClient(pin VirginEpochPin,tls platform.PrivateMTLSConfigReview,writerIP string)(*VirginEpochClient,error){
 if _,e:=pinnedVirginEpochDialAddress(writerIP,"tcp",VirginEpochHost);e!=nil{return nil,e}
 c,e:=NewVirginEpochClient(pin,tls);if e!=nil{return nil,e}
 transport,ok:=c.http.Transport.(*http.Transport);if !ok{return nil,errFenceWire}
 dialer:=&net.Dialer{Timeout:2*time.Second}
 transport.DialContext=func(ctx context.Context,network,addr string)(net.Conn,error){
  target,e:=pinnedVirginEpochDialAddress(writerIP,network,addr);if e!=nil{return nil,e}
  return dialer.DialContext(ctx,"tcp4",target)
 }
 return c,nil
}
func(c *VirginEpochClient) Close(){if c!=nil&&c.http!=nil{c.http.CloseIdleConnections()}}
func(c *VirginEpochClient) call(ctx context.Context,path string,in,out any)error{
 if c==nil||c.http==nil{return errFenceWire}
 raw,e:=json.Marshal(in);if e!=nil||len(raw)>virginEpochWireLimit{return errFenceWire}
 r,e:=http.NewRequestWithContext(ctx,http.MethodPost,"https://"+VirginEpochHost+path,bytes.NewReader(raw));if e!=nil{return errFenceWire};r.Header.Set("Content-Type","application/json")
 res,e:=c.http.Do(r);if e!=nil{return errFenceWire};defer res.Body.Close()
 if res.StatusCode!=http.StatusOK||res.Header.Get("Content-Type")!="application/json"||!ReadVirginEpochWire(res.Body,out)||ctx.Err()!=nil{return errFenceWire}
 return nil
}
func(c *VirginEpochClient) Absence(ctx context.Context)(VirginEpochAbsence,error){
 var r VirginEpochAbsence;if c==nil{return r,errFenceWire}
 if e:=c.call(ctx,VirginEpochAbsencePath,c.pin,&r);e!=nil||!c.pin.VerifyAbsence(r,time.Now().UTC()){return VirginEpochAbsence{},errFenceWire};return r,nil
}
func(c *VirginEpochClient) Prepare(ctx context.Context,q VirginEpochPrepare)(VirginEpochPrepared,error){
 var r VirginEpochPrepared;if c==nil||!c.pin.VerifyPrepare(q,time.Now().UTC()){return r,errFenceWire}
 if e:=c.call(ctx,VirginEpochPreparePath,q,&r);e!=nil||!c.pin.VerifyPrepared(q,r,time.Now().UTC()){return VirginEpochPrepared{},errFenceWire};return r,nil
}
func(c *VirginEpochClient) Commit(ctx context.Context,q VirginEpochCommit)(SignedVirginEpochCommitted,error){
 var r SignedVirginEpochCommitted;if c==nil{return r,errFenceWire}
 if _,e:=c.pin.VerifyCommit(q,time.Now().UTC());e!=nil{return r,errFenceWire}
 if e:=c.call(ctx,VirginEpochCommitPath,q,&r);e!=nil||!c.pin.VerifyCommitted(q,r,time.Now().UTC()){return SignedVirginEpochCommitted{},errFenceWire};return r,nil
}
