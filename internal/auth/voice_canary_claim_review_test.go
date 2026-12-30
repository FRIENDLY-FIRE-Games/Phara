package auth

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Synthetic independent key identity only, no runtime provider or provisioned
// signer. Test fixture keys may never become a production trust root.
func voiceClaimTestKeys()(ed25519.PrivateKey,ed25519.PrivateKey){return ed25519.NewKeyFromSeed(bytes.Repeat([]byte{41},ed25519.SeedSize)),ed25519.NewKeyFromSeed(bytes.Repeat([]byte{42},ed25519.SeedSize))}
func voiceClaimTestSigned(t *testing.T,domain string,key ed25519.PrivateKey,v any)voiceSignedReview{t.Helper();raw,e:=json.Marshal(v);if e!=nil{t.Fatal(e)};return voiceSignedReview{Payload:raw,Signature:ed25519.Sign(key,append([]byte(domain),raw...))}}
func voiceClaimTestObservation(id,scope,manifest,nonce string,now time.Time)voiceObserverReviewReceipt{
	// Public-shaped synthetic literal only; no lookup or traffic.
	wan:="8.8.8.8"
	return voiceObserverReviewReceipt{Permit:id,Scope:scope,Manifest:manifest,InstanceNonceSHA256:nonce,WAN:wan,External:wan,Node:wan,Site:[2]string{wan,wan},TURN:[2]string{wan,wan},SiteNoAAAA:[2]bool{true,true},TURNNoAAAA:[2]bool{true,true},CertificateHealthy:true,RuntimeIdentityVerified:true,RevocationHealthy:true,ObservedUnix:now.Add(-time.Second).Unix(),SiteUnix:now.Add(-2*time.Second).Unix(),TURNUnix:now.Add(-3*time.Second).Unix()}
}
func voiceClaimTestRow(t *testing.T)(voiceClaimReviewRow,freshOwnerAuthority,string,time.Time){
	p,a,now:=voiceCanaryOwnerTestAction(t);p.state="approved";p.deadline=now.Add(time.Minute);p.issued=now.Add(-time.Second);approved:=now;now=time.Unix(p.intent.StartUnix,0).Add(time.Second);return voiceClaimReviewRow{p,approved},a,strings.Repeat("d",64),now
}

func TestVoiceCanaryClaimReviewSignedBinding(t *testing.T){
	p,a,nonce,now:=voiceClaimTestRow(t);observer,authority:=voiceClaimTestKeys();pub:=observer.Public().(ed25519.PublicKey);authPub:=authority.Public().(ed25519.PublicKey)
	o:=voiceClaimTestObservation(p.id,p.intent.Scope,p.intent.ManifestSHA256,nonce,now)
	signed:=voiceClaimTestSigned(t,voiceObserverReviewDomain,observer,o)
	payload,ok:=p.payload(a,nonce,signed,pub,now);if !ok{t.Fatal("valid exact synthetic receipt denied")}
	if payload.LeaseUntilUnix!=o.TURNUnix+60 || payload.Intent!=p.intent || payload.Owner!=a.id || payload.OwnerEpoch!=a.epoch || payload.OwnerRevision!=a.revision{t.Fatal("incorrect earliest lease or authority")}
	claim:=voiceClaimTestSigned(t,voiceAuthorityReviewDomain,authority,payload)
	if got,ok:=verifyVoiceAuthorityReview(authPub,claim,p.id,nonce,now);!ok||got!=payload{t.Fatal("signed exact authority rejected")}
	for _,tc:=range []struct{name string;pub ed25519.PublicKey;id,nonce string;now time.Time}{
		{"wrong-key",pub,p.id,nonce,now},{"wrong-id",authPub,p.intent.Channel,nonce,now},{"wrong-instance",authPub,p.id,strings.Repeat("e",64),now},{"expired",authPub,p.id,nonce,time.Unix(payload.LeaseUntilUnix,0)},
	}{t.Run(tc.name,func(t *testing.T){if _,ok:=verifyVoiceAuthorityReview(tc.pub,claim,tc.id,tc.nonce,tc.now);ok{t.Fatal("wrong authority accepted")}})}
	// Even a valid signature over duplicate/unknown fields is rejected.
	for _,suffix:=range []string{`,"purpose":"phara.messenger.voice-canary-approve.v1"}`,`,"screenShare":true}`} {
		raw:=append(append([]byte(nil),claim.Payload[:len(claim.Payload)-1]...),[]byte(suffix)...);bad:=voiceSignedReview{Payload:raw,Signature:ed25519.Sign(authority,append([]byte(voiceAuthorityReviewDomain),raw...))};if _,ok:=verifyVoiceAuthorityReview(authPub,bad,p.id,nonce,now);ok{t.Fatal("noncanonical signed authority accepted")}
	}
	altered:=claim;altered.Payload=append([]byte(nil),claim.Payload...);altered.Payload[10]^=1;if _,ok:=verifyVoiceAuthorityReview(authPub,altered,p.id,nonce,now);ok{t.Fatal("modified authority accepted")}
}

func TestVoiceCanaryClaimReviewObserverAndOwnerDenied(t *testing.T){
	p,a,nonce,now:=voiceClaimTestRow(t);observer,authority:=voiceClaimTestKeys();pub:=observer.Public().(ed25519.PublicKey)
	base:=voiceClaimTestObservation(p.id,p.intent.Scope,p.intent.ManifestSHA256,nonce,now)
	for _,tc:=range []struct{name string;change func(*voiceObserverReviewReceipt)}{
		{"wrong-scope",func(r *voiceObserverReviewReceipt){r.Scope=p.intent.Channel}},
		{"wrong-permit",func(r *voiceObserverReviewReceipt){r.Permit=p.intent.Channel}},
		{"wrong-manifest",func(r *voiceObserverReviewReceipt){r.Manifest=p.intent.MembershipSHA256}},
		{"wrong-nonce",func(r *voiceObserverReviewReceipt){r.InstanceNonceSHA256=strings.Repeat("e",64)}},
		{"stale-wan",func(r *voiceObserverReviewReceipt){r.ObservedUnix=now.Add(-60*time.Second).Unix()}},
		{"stale-site",func(r *voiceObserverReviewReceipt){r.SiteUnix=now.Add(-60*time.Second).Unix()}},
		{"stale-turn",func(r *voiceObserverReviewReceipt){r.TURNUnix=now.Add(-60*time.Second).Unix()}},
		{"future-wan",func(r *voiceObserverReviewReceipt){r.ObservedUnix=now.Add(time.Second).Unix()}},
		{"CGNAT",func(r *voiceObserverReviewReceipt){r.WAN="100.64.1.1";r.External=r.WAN;r.Node=r.WAN;r.Site=[2]string{r.WAN,r.WAN};r.TURN=r.Site}},
		{"external-mismatch",func(r *voiceObserverReviewReceipt){r.External="1.1.1.1"}},
		{"node-mismatch",func(r *voiceObserverReviewReceipt){r.Node="1.1.1.1"}},
		{"resolver-divergent",func(r *voiceObserverReviewReceipt){r.Site[1]="1.1.1.1"}},
		{"turn-divergent",func(r *voiceObserverReviewReceipt){r.TURN[1]="1.1.1.1"}},
		{"AAAA-present",func(r *voiceObserverReviewReceipt){r.SiteNoAAAA[1]=false}},
		{"TURN-AAAA-present",func(r *voiceObserverReviewReceipt){r.TURNNoAAAA[0]=false}},
		{"certificate",func(r *voiceObserverReviewReceipt){r.CertificateHealthy=false}},
		{"runtime",func(r *voiceObserverReviewReceipt){r.RuntimeIdentityVerified=false}},
		{"revocation",func(r *voiceObserverReviewReceipt){r.RevocationHealthy=false}},
	}{t.Run(tc.name,func(t *testing.T){r:=base;tc.change(&r);signed:=voiceClaimTestSigned(t,voiceObserverReviewDomain,observer,r);if _,ok:=p.payload(a,nonce,signed,pub,now);ok{t.Fatal("unhealthy observation accepted")}})}
	signed:=voiceClaimTestSigned(t,voiceObserverReviewDomain,observer,base)
	for _,tc:=range []struct{name string;change func(*voiceClaimReviewRow,*freshOwnerAuthority)}{
		{"claimed",func(p *voiceClaimReviewRow,a *freshOwnerAuthority){p.state="claimed"}},
		{"revoked",func(p *voiceClaimReviewRow,a *freshOwnerAuthority){p.state="revoked"}},
		{"expired",func(p *voiceClaimReviewRow,a *freshOwnerAuthority){p.state="expired"}},
		{"owner-ABA",func(p *voiceClaimReviewRow,a *freshOwnerAuthority){a.revision++}},
		{"session-epoch",func(p *voiceClaimReviewRow,a *freshOwnerAuthority){a.epoch++}},
		{"wrong-owner",func(p *voiceClaimReviewRow,a *freshOwnerAuthority){a.id++}},
		{"expired-owner",func(p *voiceClaimReviewRow,a *freshOwnerAuthority){a.expires=now}},
		{"wrong-intent",func(p *voiceClaimReviewRow,a *freshOwnerAuthority){p.intent.Accounts[1]++}},
	}{t.Run(tc.name,func(t *testing.T){row,auth:=p,a;tc.change(&row,&auth);if _,ok:=row.payload(auth,nonce,signed,pub,now);ok{t.Fatal("obsolete approval accepted")}})}
	if _,ok:=p.payload(a,nonce,signed,authority.Public().(ed25519.PublicKey),now);ok{t.Fatal("authority key used as observer")}
	if _,ok:=p.payload(a,nonce,voiceSignedReview{},pub,now);ok{t.Fatal("missing signed observation accepted")}
}
