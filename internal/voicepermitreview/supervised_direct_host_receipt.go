package voicepermitreview

import (
 "context"
 "crypto/ed25519"
 "time"
)

// A separately installed host verifier signs these exact measured results. A
// receipt is not a WAN observation or a permit. The third key must be pinned
// by the reviewed private configuration, distinct from authority/observer.
const DirectHostReceiptDomain="phara.voice-supervised-direct.host-receipt.v1\x00"
type DirectHostReceipt struct {
 Policy string `json:"policy"`
 ManifestSHA256 string `json:"manifestSHA256"`
 MaintenanceSHA256 string `json:"maintenanceSHA256"`
 RecoverySHA256 string `json:"recoverySHA256"`
 SchemaSHA256 string `json:"schemaSHA256"`
 RuntimeSHA256 string `json:"runtimeSHA256"`
 SourceSHA256 string `json:"sourceSHA256"`
 AdvertisedIPv4 string `json:"advertisedIPv4"`
 IdentityVerified bool `json:"identityVerified"`
 RevocationHealthy bool `json:"revocationHealthy"`
 TURNEnabled bool `json:"turnEnabled"`
 MeasuredUnix int64 `json:"measuredUnix"`
}
func VerifyDirectHostReceipt(pub ed25519.PublicKey,out Signed,p DirectInstalledPlan,now time.Time)(DirectHostRuntimeFact,error){
 var r DirectHostReceipt;if len(pub)!=ed25519.PublicKeySize||Digest(pub)!=p.ObserverExpectedSHA256||!DirectMaintenanceMatches(p.Maintenance,p.Intent)||!VerifyCanonical(DirectHostReceiptDomain,pub,out,&r)||r.Policy!=SupervisedDirectPolicy||r.ManifestSHA256!=p.Intent.ManifestSHA256||r.MaintenanceSHA256!=p.Intent.MaintenanceSHA256||r.RecoverySHA256!=p.Maintenance.RecoverySHA256||r.SchemaSHA256!=p.Maintenance.SchemaSHA256||r.RuntimeSHA256!=p.Maintenance.RuntimeSHA256||r.SourceSHA256!=p.ObserverExpectedSHA256||r.AdvertisedIPv4!=p.Maintenance.AdvertisedIPv4||!r.IdentityVerified||!r.RevocationHealthy||r.TURNEnabled||r.MeasuredUnix<=0||r.MeasuredUnix>now.Unix()||!now.Before(time.Unix(r.MeasuredUnix,0).Add(StatusFreshness)){return DirectHostRuntimeFact{},ErrReviewTransport}
 return DirectHostRuntimeFact{RuntimeSHA256:r.RuntimeSHA256,AdvertisedIPv4:r.AdvertisedIPv4,SourceSHA256:r.SourceSHA256,IdentityVerified:true,RevocationHealthy:true,RuntimeUnix:r.MeasuredUnix},nil
}

// The read callback is installed trusted code only. Even a compromised file
// cannot choose a scope, key, policy, runtime, recovery receipt or timestamp.
// This adapter cannot be used to mint facts or to substitute for the host probe.
func NewDirectHostReceiptSource(pub ed25519.PublicKey,read func(context.Context)(Signed,error)) (DirectHostRuntimeSource,error){
 if len(pub)!=ed25519.PublicKeySize||read==nil{return nil,ErrReviewTransport};key:=append(ed25519.PublicKey(nil),pub...)
 return func(ctx context.Context,p DirectInstalledPlan)(DirectHostRuntimeFact,error){if ctx.Err()!=nil||Digest(key)==p.AuthorityKeySHA256||Digest(key)==p.ObserverKeySHA256{return DirectHostRuntimeFact{},ErrReviewTransport};out,e:=read(ctx);if e!=nil||ctx.Err()!=nil{return DirectHostRuntimeFact{},ErrReviewTransport};return VerifyDirectHostReceipt(key,out,p,time.Now().UTC())},nil
}
