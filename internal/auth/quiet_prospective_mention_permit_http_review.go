package auth

import (
 "bytes"
 "crypto/ed25519"
 "encoding/json"
 "io"
 "net/http"

 "phara/internal/platform"
 "phara/internal/quietdelivery"
)
func(s *Service) prospectiveMentionPermitHandlerReview(c prospectiveRingReceiverOwnerConfig,key ed25519.PrivateKey)http.Handler{
 slots:=make(chan struct{},8)
 return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  w.Header().Set("Cache-Control","no-store");deny:=func(){w.WriteHeader(http.StatusNotFound)}
  if r==nil||r.URL==nil||r.Host!=c.Host||r.Method!=http.MethodPost||r.URL.RawPath!=""||r.URL.RawQuery!=""||r.URL.ForceQuery||r.URL.Fragment!=""||r.Body==nil||r.ContentLength<=0||r.ContentLength>8192||len(r.TransferEncoding)!=0||len(r.Header.Values("Content-Type"))!=1||r.Header.Get("Content-Type")!="application/json"||c.PeerSPKI==([32]byte{})||!ordinaryDirectPeer(r,c.PeerSPKI){deny();return}
  for _,name:=range []string{"Cookie","Origin","Authorization","Content-Encoding","X-Phara-Account","X-Forwarded-Client-Cert","X-Client-Cert","X-Phara-Audience-MAC"}{if len(r.Header.Values(name))!=0{deny();return}}
  tickets:=r.Header.Values("X-Phara-Capability");if len(tickets)!=1||len(tickets[0])==0||len(tickets[0])>2048{deny();return}
  select{case slots<-struct{}{}:defer func(){<-slots}();default:w.WriteHeader(http.StatusServiceUnavailable);return}
  body,e:=io.ReadAll(io.LimitReader(r.Body,8193));var q quietdelivery.MentionPermitWireRequest
  if e!=nil||len(body)!=int(r.ContentLength)||!platform.DecodeStrictJSON(body,&q){deny();return}
  canonical,e:=json.Marshal(q);if e!=nil||!bytes.Equal(body,canonical)||len(q.WitnessSignature)!=ed25519.SignatureSize{deny();return}
  var out quietdelivery.MentionPermitWireResponse
  switch r.URL.Path{
  case quietdelivery.MentionPermitIssuePath:
   if q.Nonce!=""||q.Permit!=(quietdelivery.ProspectiveMentionPermit{})||q.PermitSignature!=nil||!platform.ValidID(q.Source.Dispatch){deny();return}
   out.Permit,out.Signature,e=s.issueProspectiveMentionPermitReview(r.Context(),c,key,tickets[0],q.Witness,q.WitnessSignature,q.Source)
  case quietdelivery.MentionPermitRevalidatePath:
   if q.Source!=q.Permit.Source||!platform.ValidID(q.Nonce)||len(q.PermitSignature)!=ed25519.SignatureSize{deny();return}
   out.Confirmation,out.Signature,e=s.revalidateProspectiveMentionPermitReview(r.Context(),c,key,tickets[0],q.Nonce,q.Witness,q.WitnessSignature,q.Permit,q.PermitSignature)
  default:deny();return
  }
  if e!=nil||len(out.Signature)!=ed25519.SignatureSize{deny();return}
  raw,e:=json.Marshal(out);if e!=nil||len(raw)>8192{deny();return};w.Header().Set("Content-Type","application/json");_,_=w.Write(raw)
 })
}
