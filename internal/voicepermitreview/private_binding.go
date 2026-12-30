package voicepermitreview

import (
 "bytes"
 "crypto/ed25519"
 "encoding/hex"
 "encoding/json"
 "time"
 "phara/internal/platform"
)

const PrivateRuntimeBindingDomain="phara.voice-canary.private-runtime-binding.v1\x00"

// Auth-owned durable binding receipt. It is not owner approval, an
// Observation, a Claim or runtime status. Private authenticated registration
// and actual trusted readiness provider are still required.
type PrivateRuntimeBinding struct {
 Permit string `json:"permit"`
 Scope string `json:"scope"`
 IntentSHA256 string `json:"intentSHA256"`
 ManifestSHA256 string `json:"manifestSHA256"`
 InstanceNonceSHA256 string `json:"instanceNonceSHA256"`
 RuntimeKeySHA256 string `json:"runtimeKeySHA256"`
 AuthorityIPv4 string `json:"authorityIPv4"`
 RuntimeIPv4 string `json:"runtimeIPv4"`
 AuthorityCertSHA256 string `json:"authorityCertSHA256"`
 RuntimeCertSHA256 string `json:"runtimeCertSHA256"`
 IssuedUnix int64 `json:"issuedUnix"`
 ExpiresUnix int64 `json:"expiresUnix"`
}
func VerifyPrivateRuntimeBinding(authority,runtime ed25519.PublicKey,signed Signed,spec PrivateAuthoritySpec,intent Intent,id,nonce string,now time.Time)(PrivateRuntimeBinding,bool){
 var b PrivateRuntimeBinding;d,ok:=IntentDigest(intent)
 if !ok||!spec.Valid()||len(authority)!=ed25519.PublicKeySize||len(runtime)!=ed25519.PublicKeySize||bytes.Equal(authority,runtime)||!platform.ValidID(id)||!ReviewHash(nonce)||!VerifyCanonical(PrivateRuntimeBindingDomain,authority,signed,&b)||b.Permit!=id||b.Scope!=spec.Scope||b.Scope!=intent.Scope||b.IntentSHA256!=hex.EncodeToString(d[:])||b.ManifestSHA256!=spec.ManifestSHA256||b.ManifestSHA256!=intent.ManifestSHA256||b.InstanceNonceSHA256!=nonce||b.RuntimeKeySHA256!=Digest(runtime)||b.AuthorityIPv4!=spec.AuthorityIPv4||b.RuntimeIPv4!=spec.RuntimeIPv4||b.AuthorityCertSHA256!=spec.AuthorityCertSHA256||b.RuntimeCertSHA256!=spec.RuntimeCertSHA256||b.IssuedUnix<=0||b.IssuedUnix>now.Unix()||b.ExpiresUnix<=now.Unix()||b.ExpiresUnix>intent.EndUnix||b.ExpiresUnix-b.IssuedUnix>3600{return PrivateRuntimeBinding{},false};return b,true
}

// Untrusted selector ONLY permits bounded exact DB lookup of runtime public
// key for this permit/instance. It never authenticates the request; the actual
// claim/status adapter must verify the runtime signature under that key.
func PrivateBindingSelector(signed Signed,status bool)(string,string,bool){
 if len(signed.Payload)==0||len(signed.Payload)>4096||len(signed.Signature)!=ed25519.SignatureSize{return "","",false}
 var id,nonce string;var canonical []byte;var e error
 if status{var r StatusRequest;if json.Unmarshal(signed.Payload,&r)!=nil{return "","",false};id,nonce=r.Permit,r.InstanceNonceSHA256;canonical,e=json.Marshal(r)}else{var r ClaimRequest;if json.Unmarshal(signed.Payload,&r)!=nil{return "","",false};id,nonce=r.Permit,r.InstanceNonceSHA256;canonical,e=json.Marshal(r)}
 if e!=nil||!bytes.Equal(canonical,signed.Payload)||!platform.ValidID(id)||!ReviewHash(nonce){return "","",false};return id,nonce,true
}
