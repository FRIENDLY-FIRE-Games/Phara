package voicepermitreview

// Review-only shared wire contract. No provider, routes, key provisioning or
// automatic activation. All synthetic proofs use separately injected keys.
import (
 "bytes"
 "crypto/ed25519"
 "crypto/sha256"
 "encoding/hex"
 "encoding/json"
 "net/netip"
 "time"
 "phara/internal/platform"
)
const OwnerPurpose = "phara.messenger.voice-canary-approve.v1"
const ObserverDomain = "phara.voice-canary.observer.v1\x00"
const AuthorityDomain = "phara.voice-canary.authority.v1\x00"
const ClaimTTL = 60*time.Second

type Intent struct {
	Scope                string   `json:"scope"`
	Channel              string   `json:"channel"`
	Accounts             [2]int64 `json:"accounts"`
	ManifestSHA256       string   `json:"manifestSHA256"`
	MembershipSHA256     string   `json:"membershipSHA256"`
	MaintenanceSHA256    string   `json:"maintenanceSHA256"`
	StartUnix            int64    `json:"startUnix"`
	EndUnix              int64    `json:"endUnix"`
}

// Manifest, membership and maintenance are exact server-owned review receipt
// hashes, not user strings or boolean attestations. Providers must validate
// these before a future prepare operation. Limits and source policy are fixed
// in the purpose itself: one room, two accounts, audio mic/listen only.
func ReviewHash(s string) bool {
	b, e := hex.DecodeString(s)
	return e == nil && len(b) == 32 && s == hex.EncodeToString(b) && !bytes.Equal(b, make([]byte, 32))
}

func IntentDigest(i Intent) ([32]byte, bool) {
	if !platform.ValidID(i.Scope) || !platform.ValidID(i.Channel) || i.Accounts[0] <= 0 || i.Accounts[1] <= i.Accounts[0] || !ReviewHash(i.ManifestSHA256) || !ReviewHash(i.MembershipSHA256) || !ReviewHash(i.MaintenanceSHA256) || i.StartUnix <= 0 || i.EndUnix <= i.StartUnix || i.EndUnix-i.StartUnix > 3600 {
		return [32]byte{}, false
	}
	raw, e := json.Marshal(i)
	if e != nil { return [32]byte{}, false }
	return sha256.Sum256(append([]byte(OwnerPurpose+"\x00"), raw...)), true
}

type Observation struct {
	Permit string `json:"permit"`
	Scope string `json:"scope"`
	Manifest string `json:"manifest"`
	InstanceNonceSHA256 string `json:"instanceNonceSHA256"`
	WAN string `json:"wan"`
	External string `json:"external"`
	Node string `json:"node"`
	Site [2]string `json:"site"`
	TURN [2]string `json:"turn"`
	SiteNoAAAA [2]bool `json:"siteNoAAAA"`
	TURNNoAAAA [2]bool `json:"turnNoAAAA"`
	CertificateHealthy bool `json:"certificateHealthy"`
	RuntimeIdentityVerified bool `json:"runtimeIdentityVerified"`
	RevocationHealthy bool `json:"revocationHealthy"`
	ObservedUnix int64 `json:"observedUnix"`
	SiteUnix int64 `json:"siteUnix"`
	TURNUnix int64 `json:"turnUnix"`
}

type Signed struct { Payload, Signature []byte }

// A production observer would require its own pinned key ID and authenticated
// independent router, external probe and two resolver sources. A signature is
// NOT evidence that those sources exist. None are configured by this draft.
// This verification function accepts only canonical signed values and rejects
// unknown/duplicate JSON aliases, malformed signatures and mismatched scope.
func VerifyCanonical(domain string, pub ed25519.PublicKey, signed Signed, out any) bool {
	if len(pub)!=ed25519.PublicKeySize || len(signed.Signature)!=ed25519.SignatureSize || len(signed.Payload)==0 || len(signed.Payload)>4096 || !ed25519.Verify(pub,append([]byte(domain),signed.Payload...),signed.Signature) || json.Unmarshal(signed.Payload,out)!=nil {return false}
	canonical,e:=json.Marshal(out)
	return e==nil && bytes.Equal(canonical,signed.Payload)
}

func PublicIPv4(s string) bool {
	a,e:=netip.ParseAddr(s)
	if e!=nil || !a.Is4() || a.String()!=s || !a.IsGlobalUnicast() || a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() {return false}
	for _,p:=range []string{"0.0.0.0/8","100.64.0.0/10","192.0.0.0/24","192.0.2.0/24","192.88.99.0/24","198.18.0.0/15","198.51.100.0/24","203.0.113.0/24","224.0.0.0/3"}{if netip.MustParsePrefix(p).Contains(a){return false}}
	return true
}

func ObserverDeadline(r Observation, id,nonce string, intent Intent, now time.Time) (time.Time,bool) {
	if !platform.ValidID(id) || !ReviewHash(nonce) || r.Permit!=id || r.Scope!=intent.Scope || r.Manifest!=intent.ManifestSHA256 || r.InstanceNonceSHA256!=nonce || !PublicIPv4(r.WAN) || r.External!=r.WAN || r.Node!=r.WAN || r.Site!=([2]string{r.WAN,r.WAN}) || r.TURN!=([2]string{r.WAN,r.WAN}) || r.SiteNoAAAA!=([2]bool{true,true}) || r.TURNNoAAAA!=([2]bool{true,true}) || !r.CertificateHealthy || !r.RuntimeIdentityVerified || !r.RevocationHealthy { return time.Time{},false }
	deadline:=now.Add(ClaimTTL)
	for _,unix:=range []int64{r.ObservedUnix,r.SiteUnix,r.TURNUnix}{
		t:=time.Unix(unix,0).UTC();if unix<=0 || t.After(now) || !now.Before(t.Add(ClaimTTL)){return time.Time{},false};if d:=t.Add(ClaimTTL);d.Before(deadline){deadline=d}
	}
	return deadline,true
}

type Claim struct {
	Purpose string `json:"purpose"`
	Permit string `json:"permit"`
	Owner int64 `json:"owner"`
	OwnerEpoch int64 `json:"ownerEpoch"`
	OwnerRevision int64 `json:"ownerRevision"`
	Intent Intent `json:"intent"`
	InstanceNonceSHA256 string `json:"instanceNonceSHA256"`
	IntentSHA256 string `json:"intentSHA256"`
	ObserverSHA256 string `json:"observerSHA256"`
	WAN string `json:"wan"`
	ApprovedUnix int64 `json:"approvedUnix"`
	ClaimedUnix int64 `json:"claimedUnix"`
	LeaseUntilUnix int64 `json:"leaseUntilUnix"`
}

// No source policy override fields: purpose fixes one room, exact two audio
// microphone/listen-only actors. A receiving service must still apply its
// current ACL and independently revoke on provider/owner unavailable.
func ClaimValid(p Claim, id,nonce string, now time.Time) bool {
	d,ok:=IntentDigest(p.Intent)
	return ok && p.Purpose==OwnerPurpose && p.Permit==id && platform.ValidID(id) && p.InstanceNonceSHA256==nonce && ReviewHash(nonce) && p.IntentSHA256==hex.EncodeToString(d[:]) && ReviewHash(p.ObserverSHA256) && PublicIPv4(p.WAN) && p.Owner>0 && p.OwnerEpoch>0 && p.OwnerRevision>=0 && p.ApprovedUnix>0 && p.ApprovedUnix<=p.Intent.StartUnix && p.ClaimedUnix>=p.Intent.StartUnix && p.ClaimedUnix<=now.Unix() && p.LeaseUntilUnix>now.Unix() && p.LeaseUntilUnix>p.ClaimedUnix && p.LeaseUntilUnix-p.ClaimedUnix<=60 && p.LeaseUntilUnix<=p.Intent.EndUnix
}

// Cryptographic authenticity only; this does NOT attest current DB state or
// authorize continuing a call. A revoked claim may still have a valid signature.
func VerifyClaim(pub ed25519.PublicKey,signed Signed,id,nonce string,now time.Time)(Claim,bool){
	var p Claim
	if !VerifyCanonical(AuthorityDomain,pub,signed,&p) || !ClaimValid(p,id,nonce,now){return Claim{},false}
	return p,true
}
