package quietdelivery

// Private signed fence transport only; no public/browser routes or alert/call
// consumer activation. Both layers independently verify exact signed identity.
import (
 "bytes"
 "context"
 "crypto/sha256"
 "crypto/tls"
 "encoding/json"
 "errors"
 "io"
 "net/http"
 "time"

 "phara/internal/platform"
)
const ProspectiveFenceRuntimePath="/internal/quiet-fence/v1/project"
const prospectiveFenceRuntimeHost="messenger:8444"
const prospectiveFenceRuntimeLimit=8192
var errProspectiveFenceRuntime=errors.New("private signed fence receipt unavailable")
type ProspectiveFenceRuntimeRequest struct{
 Envelope ProspectiveFenceEnvelope
 Signature []byte
}
type ProspectiveFenceRuntimeResponse struct{
 Receipt ProspectiveFenceReceipt
 Signature []byte
}
type ProspectiveFenceApply func(context.Context,ProspectiveFenceEnvelope,[]byte)(ProspectiveFenceReceipt,[]byte,error)
func exactFenceRuntimeJSON(body io.Reader,out any)bool{
 raw,e:=io.ReadAll(io.LimitReader(body,prospectiveFenceRuntimeLimit+1));if e!=nil||len(raw)>prospectiveFenceRuntimeLimit||!platform.DecodeStrictJSON(raw,out){return false}
 canonical,e:=json.Marshal(out);return e==nil&&bytes.Equal(raw,canonical)
}
func fenceRuntimePeer(cs *tls.ConnectionState,pin [32]byte)bool{
 if cs==nil||cs.Version!=tls.VersionTLS13||pin==([32]byte{})||len(cs.PeerCertificates)==0||cs.PeerCertificates[0]==nil||sha256.Sum256(cs.PeerCertificates[0].RawSubjectPublicKeyInfo)!=pin{return false}
 for _,chain:=range cs.VerifiedChains{if len(chain)>0&&chain[0]!=nil&&chain[0].Equal(cs.PeerCertificates[0]){return true}}
 return false
}
func NewProspectiveFenceRuntimeHandler(seed ProspectiveFenceSeed,clientSPKI [32]byte,apply ProspectiveFenceApply)(http.Handler,error){
 if _,e:=seed.Digest();e!=nil||clientSPKI==([32]byte{})||apply==nil{return nil,errProspectiveFenceRuntime}
 seed.Targets=append([]ProspectiveFenceSeedTarget(nil),seed.Targets...)
 // One apply at a time: owner earliest-wins drain and writer idempotent CAS.
 slot:=make(chan struct{},1)
 return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  deny:=func(code int){http.Error(w,"unavailable",code)}
  if r.Method!=http.MethodPost||r.Host!=prospectiveFenceRuntimeHost||r.URL.Path!=ProspectiveFenceRuntimePath||r.URL.RawPath!=""||r.URL.RawQuery!=""||r.URL.ForceQuery||r.Header.Get("Content-Type")!="application/json"||!fenceRuntimePeer(r.TLS,clientSPKI){deny(http.StatusForbidden);return}
  select{case slot<-struct{}{}:defer func(){<-slot}();default:deny(http.StatusServiceUnavailable);return}
  defer r.Body.Close()
  var q ProspectiveFenceRuntimeRequest
  if !exactFenceRuntimeJSON(r.Body,&q)||!VerifyProspectiveFence(seed,q.Envelope,q.Signature){deny(http.StatusBadRequest);return}
  receipt,sig,e:=apply(r.Context(),q.Envelope,q.Signature)
  if e!=nil{deny(http.StatusServiceUnavailable);return}
  if _,e=ProspectiveFenceReceiptDigest(seed,q.Envelope,receipt,sig);e!=nil{deny(http.StatusServiceUnavailable);return}
  raw,e:=json.Marshal(ProspectiveFenceRuntimeResponse{receipt,sig});if e!=nil||len(raw)>prospectiveFenceRuntimeLimit{deny(http.StatusServiceUnavailable);return}
  w.Header().Set("Content-Type","application/json");w.Header().Set("Cache-Control","no-store");w.WriteHeader(http.StatusOK);_,_=w.Write(raw)
 }),nil
}
type ProspectiveFenceRuntimeClient struct{seed ProspectiveFenceSeed;http *http.Client}
func NewProspectiveFenceRuntimeClient(seed ProspectiveFenceSeed,tlsConfig platform.PrivateMTLSConfigReview)(*ProspectiveFenceRuntimeClient,error){
 if _,e:=seed.Digest();e!=nil{return nil,errProspectiveFenceRuntime}
 c,e:=platform.NewPrivateMTLSClientReview(tlsConfig,"messenger",2*time.Second);if e!=nil{return nil,e}
 seed.Targets=append([]ProspectiveFenceSeedTarget(nil),seed.Targets...)
 return &ProspectiveFenceRuntimeClient{seed,c},nil
}
func(c *ProspectiveFenceRuntimeClient) Close(){if c!=nil&&c.http!=nil{c.http.CloseIdleConnections()}}
func(c *ProspectiveFenceRuntimeClient) Deliver(ctx context.Context,env ProspectiveFenceEnvelope,sig []byte)(ProspectiveFenceReceipt,[]byte,error){
 deny:=func()(ProspectiveFenceReceipt,[]byte,error){return ProspectiveFenceReceipt{},nil,errProspectiveFenceRuntime}
 if c==nil||c.http==nil||!VerifyProspectiveFence(c.seed,env,sig){return deny()}
 raw,e:=json.Marshal(ProspectiveFenceRuntimeRequest{env,sig});if e!=nil||len(raw)>prospectiveFenceRuntimeLimit{return deny()}
 req,e:=http.NewRequestWithContext(ctx,http.MethodPost,"https://"+prospectiveFenceRuntimeHost+ProspectiveFenceRuntimePath,bytes.NewReader(raw));if e!=nil{return deny()}
 req.Header.Set("Content-Type","application/json")
 res,e:=c.http.Do(req);if e!=nil{return deny()};defer res.Body.Close()
 if res.StatusCode!=http.StatusOK||res.Header.Get("Content-Type")!="application/json"{return deny()}
 var out ProspectiveFenceRuntimeResponse
 if !exactFenceRuntimeJSON(res.Body,&out){return deny()}
 if _,e=ProspectiveFenceReceiptDigest(c.seed,env,out.Receipt,out.Signature);e!=nil||ctx.Err()!=nil{return deny()}
 return out.Receipt,out.Signature,nil
}
