package voicepermitreview

import (
 "bytes"
 "crypto/ed25519"
 "strings"
 "testing"
 "time"
)

func TestPrivateRegistrationReviewExactProof(t *testing.T){
 spec,_,_,_,_:=privateFixture(t);now:=time.Now().UTC();runtime:=ed25519.NewKeyFromSeed(bytes.Repeat([]byte{92},32));foreign:=ed25519.NewKeyFromSeed(bytes.Repeat([]byte{93},32));permit:="22222222-2222-4222-8222-222222222222"
 r:=PrivateRegistrationRequest{Permit:permit,Scope:spec.Scope,ManifestSHA256:spec.ManifestSHA256,InstanceNonceSHA256:strings.Repeat("b",64),RuntimePublicKey:runtime.Public().(ed25519.PublicKey),IssuedUnix:now.Unix()};signed,_:=Sign(PrivateRegistrationDomain,runtime,r)
 if _,ok:=VerifyPrivateRegistration(signed,spec,permit,now,true);!ok{t.Fatal("valid process proof rejected")}
 forged,_:=Sign(PrivateRegistrationDomain,foreign,r);if _,ok:=VerifyPrivateRegistration(forged,spec,permit,now,true);ok{t.Fatal("foreign signer accepted")}
 for _,change:=range []func(*PrivateRegistrationRequest){func(r *PrivateRegistrationRequest){r.Permit=spec.Scope},func(r *PrivateRegistrationRequest){r.ManifestSHA256=strings.Repeat("c",64)},func(r *PrivateRegistrationRequest){r.Scope=permit},func(r *PrivateRegistrationRequest){r.InstanceNonceSHA256=""},func(r *PrivateRegistrationRequest){r.IssuedUnix=now.Unix()+1}}{bad:=r;change(&bad);s,_:=Sign(PrivateRegistrationDomain,runtime,bad);if _,ok:=VerifyPrivateRegistration(s,spec,permit,now,true);ok{t.Fatal("invalid proof accepted")}}
 future:=now.Add(StatusFreshness);if _,ok:=VerifyPrivateRegistration(signed,spec,permit,future,true);ok{t.Fatal("stale registration accepted")};if _,ok:=VerifyPrivateRegistration(signed,spec,permit,future,false);!ok{t.Fatal("immutable process proof for exact already-bound observation rejected")}
}

func TestPrivateStartupReviewIndependentlySignedPreflight(t *testing.T){
 spec,_,_,_,_:=privateFixture(t);now:=time.Now().UTC();authority:=ed25519.NewKeyFromSeed(bytes.Repeat([]byte{90},32));observer:=ed25519.NewKeyFromSeed(bytes.Repeat([]byte{91},32));ap:=authority.Public().(ed25519.PublicKey);op:=observer.Public().(ed25519.PublicKey)
 p:=PrivateInstalledPlan{Spec:spec,Permit:"22222222-2222-4222-8222-222222222222",Intent:Intent{Scope:spec.Scope,Channel:"33333333-3333-4333-8333-333333333333",Accounts:[2]int64{2,3},ManifestSHA256:spec.ManifestSHA256,MembershipSHA256:strings.Repeat("b",64),MaintenanceSHA256:strings.Repeat("c",64),StartUnix:now.Unix()-1,EndUnix:now.Unix()+50},AuthorityKeySHA256:Digest(ap),ObserverKeySHA256:Digest(op),ObserverExpectedSHA256:strings.Repeat("f",64),SchemaManifestSHA256:strings.Repeat("d",64),RecoverySHA256:strings.Repeat("e",64),IssuedUnix:now.Unix(),ExpiresUnix:now.Unix()+30}
 signed,_:=Sign(PrivatePlanDomain,authority,p)
 o:=Observation{Permit:p.Permit,Scope:spec.Scope,Manifest:spec.ManifestSHA256,InstanceNonceSHA256:PrivatePlanNonce(p),WAN:"8.8.8.8",External:"8.8.8.8",Node:"8.8.8.8",Site:[2]string{"8.8.8.8","8.8.8.8"},TURN:[2]string{"8.8.8.8","8.8.8.8"},SiteNoAAAA:[2]bool{true,true},TURNNoAAAA:[2]bool{true,true},CertificateHealthy:true,RuntimeIdentityVerified:true,RevocationHealthy:true,ObservedUnix:now.Unix(),SiteUnix:now.Unix(),TURNUnix:now.Unix()}
 r:=PrivateReadiness{PlanSHA256:Digest(signed.Payload),SchemaManifestSHA256:p.SchemaManifestSHA256,RecoverySHA256:p.RecoverySHA256,Observation:o};ready,_:=Sign(PrivateReadinessDomain,observer,r)
 if _,ok:=VerifyPrivateStartupPlan(ap,op,signed,ready,spec.Scope,p.SchemaManifestSHA256,now);!ok{t.Fatal("valid independent readiness rejected")}
 if _,ok:=VerifyPrivateStartupPlan(ap,op,signed,ready,spec.Scope,"",now);ok{t.Fatal("empty compiled schema accepted")}
 if _,ok:=VerifyPrivateStartupPlan(ap,op,signed,ready,spec.Scope,p.SchemaManifestSHA256,now.Add(StatusFreshness));ok{t.Fatal("stale preflight accepted")}
 for _,change:=range []func(*PrivateReadiness){func(r *PrivateReadiness){r.PlanSHA256=strings.Repeat("f",64)},func(r *PrivateReadiness){r.RecoverySHA256=strings.Repeat("f",64)},func(r *PrivateReadiness){r.Observation.External="1.1.1.1"},func(r *PrivateReadiness){r.Observation.RuntimeIdentityVerified=false},func(r *PrivateReadiness){r.Observation.InstanceNonceSHA256=strings.Repeat("f",64)}}{bad:=r;change(&bad);s,_:=Sign(PrivateReadinessDomain,observer,bad);if _,ok:=VerifyPrivateStartupPlan(ap,op,signed,s,spec.Scope,p.SchemaManifestSHA256,now);ok{t.Fatal("bad preflight accepted")}}
 forged,_:=Sign(PrivateReadinessDomain,authority,r);if _,ok:=VerifyPrivateStartupPlan(ap,op,signed,forged,spec.Scope,p.SchemaManifestSHA256,now);ok{t.Fatal("authority impersonated observer")}
 var sample Observation;if VerifyCanonical(ObserverDomain,op,ready,&sample){t.Fatal("preflight promoted to runtime observation")}
}
