package voicepermitreview

import (
 "bytes"
 "crypto/ed25519"
 "crypto/rand"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "time"
 "phara/internal/platform"
)

const StatusRequestDomain="phara.voice-canary.status-request.v1\x00"
const StatusResponseDomain="phara.voice-canary.status-response.v1\x00"
const StatusFreshness=10*time.Second

// Review-only private wire. A unique local poll nonce makes status receipts
// usable only for this exact request, not another instance/poll/restart.
type StatusRequest struct {
 Permit string `json:"permit"`
 InstanceNonceSHA256 string `json:"instanceNonceSHA256"`
 PollNonce string `json:"pollNonce"`
 IssuedUnix int64 `json:"issuedUnix"`
 Claim Signed `json:"claim"`
 Observation Signed `json:"observation"`
}
type StatusResponse struct {
 Permit string `json:"permit"`
 Scope string `json:"scope"`
 InstanceNonceSHA256 string `json:"instanceNonceSHA256"`
 PollNonce string `json:"pollNonce"`
 RequestSHA256 string `json:"requestSHA256"`
 CheckedUnix int64 `json:"checkedUnix"`
 UntilUnix int64 `json:"untilUnix"`
 Allowed bool `json:"allowed"`
}
func Digest(raw []byte)string{d:=sha256.Sum256(raw);return hex.EncodeToString(d[:])}
func NewPollNonce()(string,error){var b [32]byte;_,e:=rand.Read(b[:]);return hex.EncodeToString(b[:]),e}
func DistinctKeys(a,b,c ed25519.PublicKey)bool{return len(a)==ed25519.PublicKeySize&&len(b)==ed25519.PublicKeySize&&len(c)==ed25519.PublicKeySize&&!bytes.Equal(a,b)&&!bytes.Equal(a,c)&&!bytes.Equal(b,c)}
func Sign(domain string,key ed25519.PrivateKey,value any)(Signed,bool){
 if len(key)!=ed25519.PrivateKeySize{return Signed{},false};raw,e:=json.Marshal(value);if e!=nil||len(raw)>4096{return Signed{},false};return Signed{raw,ed25519.Sign(key,append([]byte(domain),raw...))},true
}
func VerifyStatusRequest(signed Signed,runtime,authority,observer ed25519.PublicKey,now time.Time)(StatusRequest,Claim,Observation,time.Time,bool){
 var r StatusRequest;var o Observation
 if !DistinctKeys(runtime,authority,observer)||!VerifyCanonical(StatusRequestDomain,runtime,signed,&r)||!platform.ValidID(r.Permit)||!ReviewHash(r.InstanceNonceSHA256)||!ReviewHash(r.PollNonce)||r.IssuedUnix>now.Unix()||r.IssuedUnix<=0||!now.Before(time.Unix(r.IssuedUnix,0).Add(StatusFreshness)){return StatusRequest{},Claim{},Observation{},time.Time{},false}
 p,ok:=VerifyClaim(authority,r.Claim,r.Permit,r.InstanceNonceSHA256,now);if !ok||!VerifyCanonical(ObserverDomain,observer,r.Observation,&o)||o.WAN!=p.WAN{return StatusRequest{},Claim{},Observation{},time.Time{},false}
 until,ok:=ObserverDeadline(o,r.Permit,r.InstanceNonceSHA256,p.Intent,now);if !ok{return StatusRequest{},Claim{},Observation{},time.Time{},false}
 for _,d:=range []time.Time{time.Unix(p.LeaseUntilUnix,0),now.Add(StatusFreshness),time.Unix(r.IssuedUnix,0).Add(StatusFreshness)}{if d.Before(until){until=d}}
 return r,p,o,until,true
}
func StatusFor(request Signed,r StatusRequest,p Claim,now,until time.Time,allowed bool)StatusResponse{
 if !allowed{until=now};return StatusResponse{Permit:r.Permit,Scope:p.Intent.Scope,InstanceNonceSHA256:r.InstanceNonceSHA256,PollNonce:r.PollNonce,RequestSHA256:Digest(request.Payload),CheckedUnix:now.Unix(),UntilUnix:until.Unix(),Allowed:allowed}
}
func VerifyStatusResponse(signed,request Signed,r StatusRequest,p Claim,authority ed25519.PublicKey,now,verifiedUntil time.Time)(time.Time,bool){
 var response StatusResponse
 if !VerifyCanonical(StatusResponseDomain,authority,signed,&response)||!response.Allowed||response.Permit!=r.Permit||response.Scope!=p.Intent.Scope||response.InstanceNonceSHA256!=r.InstanceNonceSHA256||response.PollNonce!=r.PollNonce||response.RequestSHA256!=Digest(request.Payload)||response.CheckedUnix<r.IssuedUnix||response.CheckedUnix>now.Unix()||response.UntilUnix<=now.Unix()||response.UntilUnix>response.CheckedUnix+int64(StatusFreshness/time.Second)||response.UntilUnix>p.LeaseUntilUnix||time.Unix(response.UntilUnix,0).After(verifiedUntil){return time.Time{},false}
 return time.Unix(response.UntilUnix,0).UTC(),true
}

const ClaimRequestDomain="phara.voice-canary.claim-request.v1\x00"
const ClaimResponseDomain="phara.voice-canary.claim-response.v1\x00"
type ClaimRequest struct {
 Permit string `json:"permit"`
 InstanceNonceSHA256 string `json:"instanceNonceSHA256"`
 PollNonce string `json:"pollNonce"`
 IssuedUnix int64 `json:"issuedUnix"`
 Observation Signed `json:"observation"`
}
type ClaimResponse struct {
 PollNonce string `json:"pollNonce"`
 RequestSHA256 string `json:"requestSHA256"`
 Claim Signed `json:"claim"`
}
func VerifyClaimRequest(signed Signed,runtime,authority,observer ed25519.PublicKey,now time.Time)(ClaimRequest,bool){
 var r ClaimRequest;var o Observation
 if !DistinctKeys(runtime,authority,observer)||!VerifyCanonical(ClaimRequestDomain,runtime,signed,&r)||!platform.ValidID(r.Permit)||!ReviewHash(r.InstanceNonceSHA256)||!ReviewHash(r.PollNonce)||r.IssuedUnix<=0||r.IssuedUnix>now.Unix()||!now.Before(time.Unix(r.IssuedUnix,0).Add(StatusFreshness))||!VerifyCanonical(ObserverDomain,observer,r.Observation,&o)||o.Permit!=r.Permit||o.InstanceNonceSHA256!=r.InstanceNonceSHA256{return ClaimRequest{},false}
 // The auth-owned durable claim still validates against the exact persisted
 // intent, independent observation freshness, current owner and one-use CAS.
 return r,true
}
func VerifyClaimResponse(signed,request Signed,r ClaimRequest,authority ed25519.PublicKey,now time.Time)(Signed,Claim,bool){
 var response ClaimResponse
 if !VerifyCanonical(ClaimResponseDomain,authority,signed,&response)||response.PollNonce!=r.PollNonce||response.RequestSHA256!=Digest(request.Payload)||now.Unix()<r.IssuedUnix||!now.Before(time.Unix(r.IssuedUnix,0).Add(StatusFreshness)){return Signed{},Claim{},false}
 p,ok:=VerifyClaim(authority,response.Claim,r.Permit,r.InstanceNonceSHA256,now);if !ok{return Signed{},Claim{},false};return response.Claim,p,true
}
