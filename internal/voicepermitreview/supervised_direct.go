package voicepermitreview

// Separate owner-supervised direct real-app pilot. This is not the strict
// independent WAN authority, and must never populate its Observation.WAN.
// Direct external ICE reachability is intentionally unknown until the owner
// uses Phara. Current identity/ACL/TLS/host facts and terminal removal remain.
import (
 "crypto/ed25519"
 "encoding/hex"
 "encoding/json"
 "strings"
 "time"
 "phara/internal/platform"
)
const SupervisedDirectPolicy="owner-supervised-direct-v1"
const DirectMaintenanceDomain="phara.voice-supervised-direct.maintenance.v1\x00"
const DirectObservationDomain="phara.voice-supervised-direct.observation.v1\x00"
const DirectClaimDomain="phara.voice-supervised-direct.claim.v1\x00"
const DirectClaimRequestDomain="phara.voice-supervised-direct.claim-request.v1\x00"
const DirectClaimResponseDomain="phara.voice-supervised-direct.claim-response.v1\x00"
const DirectStatusRequestDomain="phara.voice-supervised-direct.status-request.v1\x00"
const DirectStatusResponseDomain="phara.voice-supervised-direct.status-response.v1\x00"

// Exact server-owned maintenance receipt hashed into the existing owner
// intent. No schema expansion and no alternate policy inferred from env.
// The owner-visible confirmation must state direct-only best effort.
type DirectMaintenance struct {
 Policy string `json:"policy"`
 ManifestSHA256 string `json:"manifestSHA256"`
 SchemaSHA256 string `json:"schemaSHA256"`
 RecoverySHA256 string `json:"recoverySHA256"`
 RuntimeSHA256 string `json:"runtimeSHA256"`
 SiteCertSHA256 string `json:"siteCertSHA256"`
 AdvertisedIPv4 string `json:"advertisedIPv4"`
 SiteName string `json:"siteName"`
 DDNSName string `json:"ddnsName"`
 StartUnix int64 `json:"startUnix"`
 EndUnix int64 `json:"endUnix"`
 ICEUDP int `json:"iceUDP"`
 ICETCP int `json:"iceTCP"`
 TURNEnabled bool `json:"turnEnabled"`
 IndependentWANVerified bool `json:"independentWANVerified"`
 ExternalICEVerified bool `json:"externalICEVerified"`
}
// A single canonical DNS hostname, never a URL, IP literal, wildcard,
// path, arbitrary redirect or caller-controlled query. Direct names are
// private operator configuration and part of the immutable owner digest.
func DirectDNSName(s string)bool{
 if len(s)<3||len(s)>253||strings.ToLower(s)!=s||!strings.Contains(s,"."){return false};labels:=strings.Split(s,".");for _,label:=range labels{if len(label)<1||len(label)>63||label[0]=='-'||label[len(label)-1]=='-'{return false};for i:=0;i<len(label);i++{c:=label[i];if !(c>='a'&&c<='z'||c>='0'&&c<='9'||c=='-'){return false}}};last:=labels[len(labels)-1];for i:=0;i<len(last);i++{if last[i]>='a'&&last[i]<='z'{return true}};return false
}
func DirectMaintenanceDigest(m DirectMaintenance)(string,bool){
 if m.Policy!=SupervisedDirectPolicy||!ReviewHash(m.ManifestSHA256)||!ReviewHash(m.SchemaSHA256)||!ReviewHash(m.RecoverySHA256)||!ReviewHash(m.RuntimeSHA256)||!ReviewHash(m.SiteCertSHA256)||!PublicIPv4(m.AdvertisedIPv4)||!DirectDNSName(m.SiteName)||!DirectDNSName(m.DDNSName)||m.SiteName==m.DDNSName||m.StartUnix<=0||m.EndUnix<=m.StartUnix||m.EndUnix-m.StartUnix>1800||m.ICEUDP!=7882||m.ICETCP!=7881||m.TURNEnabled||m.IndependentWANVerified||m.ExternalICEVerified{return "",false};raw,e:=json.Marshal(m);if e!=nil{return "",false};return Digest(append([]byte(DirectMaintenanceDomain),raw...)),true
}
func DirectMaintenanceMatches(m DirectMaintenance,i Intent)bool{digest,ok:=DirectMaintenanceDigest(m);_,intentOK:=IntentDigest(i);return ok&&intentOK&&digest==i.MaintenanceSHA256&&m.ManifestSHA256==i.ManifestSHA256&&m.StartUnix==i.StartUnix&&m.EndUnix==i.EndUnix}

type DirectObservation struct {
 Policy string `json:"policy"`
 Permit string `json:"permit"`
 Scope string `json:"scope"`
 ManifestSHA256 string `json:"manifestSHA256"`
 InstanceNonceSHA256 string `json:"instanceNonceSHA256"`
 MaintenanceSHA256 string `json:"maintenanceSHA256"`
 EgressIPv4 [2]string `json:"egressIPv4"`
 SiteIPv4 [2]string `json:"siteIPv4"`
 SiteNoAAAA [2]bool `json:"siteNoAAAA"`
 AdvertisedIPv4 string `json:"advertisedIPv4"`
 RuntimeSHA256 string `json:"runtimeSHA256"`
 SiteCertSHA256 string `json:"siteCertSHA256"`
 TLSHealthy bool `json:"tlsHealthy"`
 RuntimeVerified bool `json:"runtimeVerified"`
 RevocationHealthy bool `json:"revocationHealthy"`
 TURNEnabled bool `json:"turnEnabled"`
 IndependentWANVerified bool `json:"independentWANVerified"`
 ExternalICEVerified bool `json:"externalICEVerified"`
 EgressUnix int64 `json:"egressUnix"`
 SiteUnix int64 `json:"siteUnix"`
 TLSUnix int64 `json:"tlsUnix"`
 RuntimeUnix int64 `json:"runtimeUnix"`
 ObservedUnix int64 `json:"observedUnix"`
}
// All samples retain their actual distinct timestamps. This verifies signed
// local/public-provider facts only, never actual inbound external ICE.
func DirectObservationDeadline(o DirectObservation,m DirectMaintenance,id,nonce string,i Intent,now time.Time)(time.Time,bool){
 if !DirectMaintenanceMatches(m,i)||!platform.ValidID(id)||!ReviewHash(nonce)||o.Policy!=SupervisedDirectPolicy||o.Permit!=id||o.Scope!=i.Scope||o.ManifestSHA256!=i.ManifestSHA256||o.InstanceNonceSHA256!=nonce||o.MaintenanceSHA256!=i.MaintenanceSHA256||o.AdvertisedIPv4!=m.AdvertisedIPv4||o.EgressIPv4!=([2]string{m.AdvertisedIPv4,m.AdvertisedIPv4})||o.SiteIPv4!=o.EgressIPv4||o.SiteNoAAAA!=([2]bool{true,true})||o.RuntimeSHA256!=m.RuntimeSHA256||o.SiteCertSHA256!=m.SiteCertSHA256||!o.TLSHealthy||!o.RuntimeVerified||!o.RevocationHealthy||o.TURNEnabled||o.IndependentWANVerified||o.ExternalICEVerified||now.Unix()<i.StartUnix||now.Unix()>=i.EndUnix{return time.Time{},false}
 until:=time.Unix(i.EndUnix,0);for _,unix:=range []int64{o.EgressUnix,o.SiteUnix,o.TLSUnix,o.RuntimeUnix,o.ObservedUnix}{t:=time.Unix(unix,0);if unix<=0||t.After(now)||!now.Before(t.Add(StatusFreshness)){return time.Time{},false};if d:=t.Add(StatusFreshness);d.Before(until){until=d}};return until,true
}
type DirectClaim struct {
 Policy string `json:"policy"`
 Permit string `json:"permit"`
 Owner int64 `json:"owner"`
 OwnerEpoch int64 `json:"ownerEpoch"`
 OwnerRevision int64 `json:"ownerRevision"`
 Intent Intent `json:"intent"`
 InstanceNonceSHA256 string `json:"instanceNonceSHA256"`
 IntentSHA256 string `json:"intentSHA256"`
 ObserverSHA256 string `json:"observerSHA256"`
 AdvertisedIPv4 string `json:"advertisedIPv4"`
 ApprovedUnix int64 `json:"approvedUnix"`
 ClaimedUnix int64 `json:"claimedUnix"`
 LeaseUntilUnix int64 `json:"leaseUntilUnix"`
 IndependentWANVerified bool `json:"independentWANVerified"`
 ExternalICEVerified bool `json:"externalICEVerified"`
}
func DirectClaimValid(p DirectClaim,m DirectMaintenance,id,nonce string,now time.Time)bool{d,ok:=IntentDigest(p.Intent);return ok&&DirectMaintenanceMatches(m,p.Intent)&&p.Policy==SupervisedDirectPolicy&&p.Permit==id&&platform.ValidID(id)&&p.InstanceNonceSHA256==nonce&&ReviewHash(nonce)&&p.IntentSHA256==hex.EncodeToString(d[:])&&ReviewHash(p.ObserverSHA256)&&p.AdvertisedIPv4==m.AdvertisedIPv4&&!p.IndependentWANVerified&&!p.ExternalICEVerified&&p.Owner>0&&p.OwnerEpoch>0&&p.OwnerRevision>=0&&p.ApprovedUnix>0&&p.ApprovedUnix<=p.Intent.StartUnix&&p.ClaimedUnix>=p.Intent.StartUnix&&p.ClaimedUnix<=now.Unix()&&p.LeaseUntilUnix>now.Unix()&&p.LeaseUntilUnix>p.ClaimedUnix&&p.LeaseUntilUnix-p.ClaimedUnix<=60&&p.LeaseUntilUnix<=p.Intent.EndUnix}
func VerifyDirectClaim(pub ed25519.PublicKey,signed Signed,m DirectMaintenance,id,nonce string,now time.Time)(DirectClaim,bool){var p DirectClaim;if !VerifyCanonical(DirectClaimDomain,pub,signed,&p)||!DirectClaimValid(p,m,id,nonce,now){return DirectClaim{},false};return p,true}
// Existing envelope field shape is reused only behind distinct signed domains.
// No strict claim or observation verifies in this policy or vice versa.
func VerifyDirectStatusRequest(signed Signed,runtime,authority,observer ed25519.PublicKey,m DirectMaintenance,now time.Time)(StatusRequest,DirectClaim,DirectObservation,time.Time,bool){
 var r StatusRequest;var o DirectObservation;if !DistinctKeys(runtime,authority,observer)||!VerifyCanonical(DirectStatusRequestDomain,runtime,signed,&r)||!platform.ValidID(r.Permit)||!ReviewHash(r.InstanceNonceSHA256)||!ReviewHash(r.PollNonce)||r.IssuedUnix<=0||r.IssuedUnix>now.Unix()||!now.Before(time.Unix(r.IssuedUnix,0).Add(StatusFreshness)){return StatusRequest{},DirectClaim{},DirectObservation{},time.Time{},false}
 p,ok:=VerifyDirectClaim(authority,r.Claim,m,r.Permit,r.InstanceNonceSHA256,now);if !ok||!VerifyCanonical(DirectObservationDomain,observer,r.Observation,&o){return StatusRequest{},DirectClaim{},DirectObservation{},time.Time{},false};until,ok:=DirectObservationDeadline(o,m,r.Permit,r.InstanceNonceSHA256,p.Intent,now);if !ok{return StatusRequest{},DirectClaim{},DirectObservation{},time.Time{},false};for _,d:=range []time.Time{time.Unix(p.LeaseUntilUnix,0),time.Unix(r.IssuedUnix,0).Add(StatusFreshness)}{if d.Before(until){until=d}};return r,p,o,until,true
}
func DirectStatusFor(request Signed,r StatusRequest,p DirectClaim,now,until time.Time,allowed bool)StatusResponse{if !allowed{until=now};return StatusResponse{Permit:r.Permit,Scope:p.Intent.Scope,InstanceNonceSHA256:r.InstanceNonceSHA256,PollNonce:r.PollNonce,RequestSHA256:Digest(request.Payload),CheckedUnix:now.Unix(),UntilUnix:until.Unix(),Allowed:allowed}}
func VerifyDirectStatusResponse(signed,request Signed,r StatusRequest,p DirectClaim,authority ed25519.PublicKey,now,until time.Time)(time.Time,bool){var s StatusResponse;if !VerifyCanonical(DirectStatusResponseDomain,authority,signed,&s)||!s.Allowed||s.Permit!=p.Permit||s.Scope!=p.Intent.Scope||s.InstanceNonceSHA256!=p.InstanceNonceSHA256||s.PollNonce!=r.PollNonce||s.RequestSHA256!=Digest(request.Payload)||s.CheckedUnix<r.IssuedUnix||s.CheckedUnix>now.Unix()||s.UntilUnix<=now.Unix()||s.UntilUnix>s.CheckedUnix+int64(StatusFreshness/time.Second)||s.UntilUnix>p.LeaseUntilUnix||time.Unix(s.UntilUnix,0).After(until){return time.Time{},false};return time.Unix(s.UntilUnix,0).UTC(),true}
func VerifyDirectClaimRequest(signed Signed,runtime,authority,observer ed25519.PublicKey,now time.Time)(ClaimRequest,bool){var r ClaimRequest;var o DirectObservation;if !DistinctKeys(runtime,authority,observer)||!VerifyCanonical(DirectClaimRequestDomain,runtime,signed,&r)||!platform.ValidID(r.Permit)||!ReviewHash(r.InstanceNonceSHA256)||!ReviewHash(r.PollNonce)||r.IssuedUnix<=0||r.IssuedUnix>now.Unix()||!now.Before(time.Unix(r.IssuedUnix,0).Add(StatusFreshness))||!VerifyCanonical(DirectObservationDomain,observer,r.Observation,&o)||o.Policy!=SupervisedDirectPolicy||o.Permit!=r.Permit||o.InstanceNonceSHA256!=r.InstanceNonceSHA256{return ClaimRequest{},false};return r,true}
func VerifyDirectClaimResponse(signed,request Signed,r ClaimRequest,m DirectMaintenance,authority ed25519.PublicKey,now time.Time)(Signed,DirectClaim,bool){var s ClaimResponse;if !VerifyCanonical(DirectClaimResponseDomain,authority,signed,&s)||s.PollNonce!=r.PollNonce||s.RequestSHA256!=Digest(request.Payload)||now.Unix()<r.IssuedUnix||!now.Before(time.Unix(r.IssuedUnix,0).Add(StatusFreshness)){return Signed{},DirectClaim{},false};p,ok:=VerifyDirectClaim(authority,s.Claim,m,r.Permit,r.InstanceNonceSHA256,now);if !ok{return Signed{},DirectClaim{},false};return s.Claim,p,true}
