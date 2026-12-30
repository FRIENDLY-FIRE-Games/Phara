package voicepermitreview

import (
 "bytes"
 "crypto/ed25519"
 "encoding/json"
 "time"
 "phara/internal/platform"
)

const PrivateRegistrationDomain="phara.voice-canary.private-register.v1\x00"
const PrivateRegistrationPath="/internal/voice-permit/v1/register"
const PrivateObservationPath="/internal/voice-permit/v1/observation"

// Proof of possession of the freshly generated process key, exact installed
// permit, scope and intent. Not an owner approval or an observer receipt.
type PrivateRegistrationRequest struct {
 Permit string `json:"permit"`
 Scope string `json:"scope"`
 ManifestSHA256 string `json:"manifestSHA256"`
 InstanceNonceSHA256 string `json:"instanceNonceSHA256"`
 RuntimePublicKey []byte `json:"runtimePublicKey"`
 IssuedUnix int64 `json:"issuedUnix"`
}

func VerifyPrivateRegistration(signed Signed,spec PrivateAuthoritySpec,permit string,now time.Time,fresh bool)(PrivateRegistrationRequest,bool){
 var r PrivateRegistrationRequest
 if len(signed.Payload)==0||len(signed.Payload)>4096||json.Unmarshal(signed.Payload,&r)!=nil||!spec.Valid()||!platform.ValidID(permit)||r.Permit!=permit||r.Scope!=spec.Scope||r.ManifestSHA256!=spec.ManifestSHA256||!ReviewHash(r.InstanceNonceSHA256)||len(r.RuntimePublicKey)!=ed25519.PublicKeySize||r.IssuedUnix<=0||r.IssuedUnix>now.Unix()||fresh&&!now.Before(time.Unix(r.IssuedUnix,0).Add(StatusFreshness)){return PrivateRegistrationRequest{},false}
 pub:=append(ed25519.PublicKey(nil),r.RuntimePublicKey...)
 var exact PrivateRegistrationRequest;if !VerifyCanonical(PrivateRegistrationDomain,pub,signed,&exact)||!bytes.Equal(exact.RuntimePublicKey,pub){return PrivateRegistrationRequest{},false};return exact,true
}
