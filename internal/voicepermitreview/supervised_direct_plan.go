package voicepermitreview

import (
 "bytes"
 "crypto/ed25519"
 "encoding/json"
 "time"
 "phara/internal/platform"
)
const DirectPlanDomain="phara.voice-supervised-direct.private-plan.v1\x00"
const DirectReadinessDomain="phara.voice-supervised-direct.private-readiness.v1\x00"
type DirectInstalledPlan struct {Spec PrivateAuthoritySpec `json:"spec"`;Permit string `json:"permit"`;Intent Intent `json:"intent"`;Maintenance DirectMaintenance `json:"maintenance"`;AuthorityKeySHA256 string `json:"authorityKeySHA256"`;ObserverKeySHA256 string `json:"observerKeySHA256"`;ObserverExpectedSHA256 string `json:"observerExpectedSHA256"`;IssuedUnix int64 `json:"issuedUnix"`;ExpiresUnix int64 `json:"expiresUnix"`}
type DirectReadiness struct {PlanSHA256 string `json:"planSHA256"`;Observation DirectObservation `json:"observation"`}
func DirectPlanNonce(p DirectInstalledPlan)string{raw,e:=json.Marshal(p);if e!=nil{return ""};return Digest(append([]byte(DirectReadinessDomain),raw...))}
func VerifyDirectStartupPlan(authority,observer ed25519.PublicKey,planSigned,readySigned Signed,expectedScope,expectedSchema string,now time.Time)(DirectInstalledPlan,bool){
 var p DirectInstalledPlan;if len(authority)!=ed25519.PublicKeySize||len(observer)!=ed25519.PublicKeySize||bytes.Equal(authority,observer)||!VerifyCanonical(DirectPlanDomain,authority,planSigned,&p)||!p.Spec.Valid()||!platform.ValidID(p.Permit)||p.Spec.Scope!=expectedScope||p.Intent.Scope!=expectedScope||p.Spec.ManifestSHA256!=p.Intent.ManifestSHA256||!DirectMaintenanceMatches(p.Maintenance,p.Intent)||p.Maintenance.SchemaSHA256!=expectedSchema||p.AuthorityKeySHA256!=Digest(authority)||p.ObserverKeySHA256!=Digest(observer)||!ReviewHash(p.ObserverExpectedSHA256)||p.IssuedUnix<=0||p.IssuedUnix>now.Unix()||p.ExpiresUnix<=now.Unix()||p.ExpiresUnix>p.Intent.EndUnix||p.ExpiresUnix-p.IssuedUnix>1800||now.Unix()<p.Intent.StartUnix{return DirectInstalledPlan{},false}
 var ready DirectReadiness;if !VerifyCanonical(DirectReadinessDomain,observer,readySigned,&ready)||ready.PlanSHA256!=Digest(planSigned.Payload){return DirectInstalledPlan{},false};if _,ok:=DirectObservationDeadline(ready.Observation,p.Maintenance,p.Permit,DirectPlanNonce(p),p.Intent,now);!ok{return DirectInstalledPlan{},false};return p,true
}
