package voicepermitreview

import (
 "bytes"
 "crypto/ed25519"
 "encoding/json"
 "time"
)

// Readiness is distinct from a process observation and never authorizes
// voice. It is an independently signed, fresh preflight fact before the
// runtime's private registration dial. The normal observer still must
// collect a new nonce-bound current sample and sign ObserverDomain.
const PrivateReadinessDomain="phara.voice-canary.private-readiness.v1\x00"
const PrivatePlanDomain="phara.voice-canary.private-installed-plan.v1\x00"

type PrivateInstalledPlan struct {
 Spec PrivateAuthoritySpec `json:"spec"`
 Permit string `json:"permit"`
 Intent Intent `json:"intent"`
 AuthorityKeySHA256 string `json:"authorityKeySHA256"`
 ObserverKeySHA256 string `json:"observerKeySHA256"`
 ObserverExpectedSHA256 string `json:"observerExpectedSHA256"`
 SchemaManifestSHA256 string `json:"schemaManifestSHA256"`
 RecoverySHA256 string `json:"recoverySHA256"`
 IssuedUnix int64 `json:"issuedUnix"`
 ExpiresUnix int64 `json:"expiresUnix"`
}

type PrivateReadiness struct {
 PlanSHA256 string `json:"planSHA256"`
 SchemaManifestSHA256 string `json:"schemaManifestSHA256"`
 RecoverySHA256 string `json:"recoverySHA256"`
 Observation Observation `json:"observation"`
}

func PrivatePlanNonce(p PrivateInstalledPlan)string{raw,e:=json.Marshal(p);if e!=nil{return ""};return Digest(append([]byte(PrivateReadinessDomain),raw...))}

func VerifyPrivateStartupPlan(authority,observer ed25519.PublicKey,planSigned,readySigned Signed,expectedScope string,expectedSchema string,now time.Time)(PrivateInstalledPlan,bool){
 var p PrivateInstalledPlan
 if len(authority)!=ed25519.PublicKeySize||len(observer)!=ed25519.PublicKeySize||bytes.Equal(authority,observer)||!VerifyCanonical(PrivatePlanDomain,authority,planSigned,&p)||!p.Spec.Valid()||p.Spec.Scope!=expectedScope||p.Intent.Scope!=expectedScope||p.Spec.ManifestSHA256!=p.Intent.ManifestSHA256||p.AuthorityKeySHA256!=Digest(authority)||p.ObserverKeySHA256!=Digest(observer)||!ReviewHash(p.ObserverExpectedSHA256)||!ReviewHash(expectedSchema)||p.SchemaManifestSHA256!=expectedSchema||!ReviewHash(p.RecoverySHA256)||p.IssuedUnix<=0||p.IssuedUnix>now.Unix()||p.ExpiresUnix<=now.Unix()||p.ExpiresUnix>p.Intent.EndUnix||p.ExpiresUnix-p.IssuedUnix>3600||now.Unix()<p.Intent.StartUnix{return PrivateInstalledPlan{},false}
 if _,ok:=IntentDigest(p.Intent);!ok{return PrivateInstalledPlan{},false}
 var r PrivateReadiness
 if !VerifyCanonical(PrivateReadinessDomain,observer,readySigned,&r)||r.PlanSHA256!=Digest(planSigned.Payload)||r.SchemaManifestSHA256!=p.SchemaManifestSHA256||r.RecoverySHA256!=p.RecoverySHA256{return PrivateInstalledPlan{},false}
 if _,ok:=ObserverDeadline(r.Observation,p.Permit,PrivatePlanNonce(p),p.Intent,now);!ok{return PrivateInstalledPlan{},false}
 // A preflight receipt may not be as old as the maximum admission lease.
 // Independent observations must be refreshed before even beginning the dial.
 for _,t:=range []int64{r.Observation.ObservedUnix,r.Observation.SiteUnix,r.Observation.TURNUnix}{if !now.Before(time.Unix(t,0).Add(StatusFreshness)){return PrivateInstalledPlan{},false}}
 return p,true
}
