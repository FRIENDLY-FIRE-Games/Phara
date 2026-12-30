package voicepermitreview

import (
 "bytes"
 "context"
 "crypto/ed25519"
 "strings"
 "testing"
 "time"
)

func TestPrivatePublicMeasurementStrictParsers(t *testing.T){
 if ip,ok:=privatePlainIPv4([]byte("8.8.8.8\n"));!ok||ip!="8.8.8.8"{t.Fatal("plain IP fixture")}
 if ip,ok:=privateTraceIPv4([]byte("fl=synthetic\nip=8.8.8.8\nloc=ZZ\n"));!ok||ip!="8.8.8.8"{t.Fatal("trace fixture")}
 for _,raw:=range []string{"ip=8.8.8.8\nip=8.8.8.8","ip=192.168.0.1","ip=8.8.8.8\r\n"}{if _,ok:=privateTraceIPv4([]byte(raw));ok{t.Fatal("bad trace accepted",raw)}}
 for _,raw:=range []string{"8.8.8.8\n1.1.1.1","10.0.0.1","100.64.1.2","::1"}{if _,ok:=privatePlainIPv4([]byte(raw));ok{t.Fatal("bad plain IP accepted",raw)}}
 siteA:="{\"Status\":0,\"TC\":false,\"Question\":[{\"name\":\"workspace.example.invalid.\",\"type\":1}],\"Answer\":[{\"name\":\"workspace.example.invalid.\",\"type\":5,\"data\":\"workspace-ddns.example.invalid.\"},{\"name\":\"workspace-ddns.example.invalid.\",\"type\":1,\"data\":\"8.8.8.8\"}]}"
 siteAAAA:="{\"Status\":0,\"TC\":false,\"Question\":[{\"name\":\"workspace.example.invalid.\",\"type\":28}],\"Answer\":[{\"name\":\"workspace.example.invalid.\",\"type\":5,\"data\":\"workspace-ddns.example.invalid.\"}]}"
 turnA:="{\"Status\":0,\"Question\":[{\"name\":\"turn.workspace.example.invalid.\",\"type\":1}],\"Answer\":[{\"name\":\"turn.workspace.example.invalid.\",\"type\":5,\"data\":\"workspace.example.invalid.\"},{\"name\":\"workspace.example.invalid.\",\"type\":5,\"data\":\"workspace-ddns.example.invalid.\"},{\"name\":\"workspace-ddns.example.invalid.\",\"type\":1,\"data\":\"8.8.8.8\"}]}"
 if ip,ok:=privateDNSResult([]byte(siteA),SupervisedSiteName,1);!ok||ip!="8.8.8.8"{t.Fatal("site A parser")};if _,ok:=privateDNSResult([]byte(siteAAAA),SupervisedSiteName,28);!ok{t.Fatal("site no AAAA parser")};if ip,ok:=privateDNSResult([]byte(turnA),SupervisedTURNName,1);!ok||ip!="8.8.8.8"{t.Fatal("turn A parser")}
 for _,raw:=range []string{strings.Replace(siteA,"\"Status\":0","\"Status\":0,\"status\":0",1),strings.Replace(siteA,"\"Status\":0","\"Status\":3",1),strings.Replace(siteA,"\"TC\":false","\"TC\":true",1),strings.Replace(siteA,"workspace-ddns.example.invalid.","other.invalid.",1),strings.Replace(siteA,"8.8.8.8","192.168.0.1",1),strings.Replace(siteA,"\"type\":1,\"data\":\"8.8.8.8\"","\"type\":1,\"data\":\"8.8.8.8\"},{\"name\":\"workspace-ddns.example.invalid.\",\"type\":1,\"data\":\"8.8.8.8\"",1),siteA+"{}"}{if _,ok:=privateDNSResult([]byte(raw),SupervisedSiteName,1);ok{t.Fatal("bad DNS result accepted",raw)}}
 if _,ok:=privateDNSResult([]byte(strings.Replace(siteAAAA,"}]}","},{\"name\":\"workspace-ddns.example.invalid.\",\"type\":28,\"data\":\"2001:4860::1\"}]}",1)),SupervisedSiteName,28);ok{t.Fatal("AAAA accepted")}
 if _,ok:=privateDNSResult([]byte(siteA),"external.invalid",1);ok{t.Fatal("arbitrary lookup accepted")}
}

func TestPrivateObserverAssemblerRequiresAllFreshFacts(t *testing.T){
 spec,_,_,_,_:=privateFixture(t);now:=time.Now().UTC();authority:=ed25519.NewKeyFromSeed(bytes.Repeat([]byte{80},32));observer:=ed25519.NewKeyFromSeed(bytes.Repeat([]byte{81},32));ap:=authority.Public().(ed25519.PublicKey);op:=observer.Public().(ed25519.PublicKey)
 expected:=PrivateObserverExpected{RouterIdentitySHA256:strings.Repeat("1",64),RuntimeIdentitySHA256:strings.Repeat("2",64),ListenerManifestSHA256:strings.Repeat("3",64),SiteCertSHA256:strings.Repeat("4",64),TURNCertSHA256:strings.Repeat("5",64)}
 p:=PrivateInstalledPlan{Spec:spec,Permit:"22222222-2222-4222-8222-222222222222",Intent:Intent{Scope:spec.Scope,Channel:"33333333-3333-4333-8333-333333333333",Accounts:[2]int64{2,3},ManifestSHA256:spec.ManifestSHA256,MembershipSHA256:strings.Repeat("b",64),MaintenanceSHA256:strings.Repeat("c",64),StartUnix:now.Unix()-1,EndUnix:now.Unix()+50},AuthorityKeySHA256:Digest(ap),ObserverKeySHA256:Digest(op),ObserverExpectedSHA256:expected.Digest(),SchemaManifestSHA256:strings.Repeat("d",64),RecoverySHA256:strings.Repeat("e",64),IssuedUnix:now.Unix(),ExpiresUnix:now.Unix()+30};signed,_:=Sign(PrivatePlanDomain,authority,p)
 ip:=[2]string{"8.8.8.8","8.8.8.8"};public:=PrivatePublicMeasurement{ExternalIPv4:ip,SiteIPv4:ip,TURNIPv4:ip,SiteNoAAAA:[2]bool{true,true},TURNNoAAAA:[2]bool{true,true},ExternalUnix:now.Unix(),SiteUnix:now.Unix(),TURNUnix:now.Unix()};router:=PrivateRouterWANMeasurement{SourceIdentitySHA256:expected.RouterIdentitySHA256,IPv4:ip[0],ObservedUnix:now.Unix(),Authenticated:true}
 runtime:=PrivateRuntimeMeasurement{Scope:spec.Scope,Permit:p.Permit,ManifestSHA256:spec.ManifestSHA256,RuntimeIdentitySHA256:expected.RuntimeIdentitySHA256,ListenerManifestSHA256:expected.ListenerManifestSHA256,NodeIPv4:ip[0],SiteCertSHA256:expected.SiteCertSHA256,TURNCertSHA256:expected.TURNCertSHA256,ObservedUnix:now.Unix(),CertificateHealthy:true,RuntimeIdentityVerified:true,RevocationHealthy:true}
 makeSources:=func(p PrivatePublicMeasurement,r PrivateRouterWANMeasurement,n PrivateRuntimeMeasurement)PrivateObserverSources{return PrivateObserverSources{Public:func(context.Context)(PrivatePublicMeasurement,error){return p,nil},Router:func(context.Context)(PrivateRouterWANMeasurement,error){return r,nil},Runtime:func(_ context.Context,_ PrivateInstalledPlan,nonce string,_ bool)(PrivateRuntimeMeasurement,error){n.InstanceNonceSHA256=nonce;return n,nil}}}
 good:=makeSources(public,router,runtime);a,e:=NewPrivateObserverAssembler(signed,ap,observer,expected,good);if e!=nil{t.Fatal(e)}
 pre,e:=a.Preflight(t.Context());if e!=nil{t.Fatal(e)};if _,ok:=VerifyPrivateStartupPlan(ap,op,signed,pre,spec.Scope,p.SchemaManifestSHA256,now);!ok{t.Fatal("independent preflight fixture failed")}
 nonce:=strings.Repeat("f",64);out,e:=a.Observe(t.Context(),p,nonce);var sample Observation;if e!=nil||!VerifyCanonical(ObserverDomain,op,out,&sample)||sample.InstanceNonceSHA256!=nonce{t.Fatal("exact runtime fixture failed",e)}
 if _,e=a.Observe(t.Context(),p,PrivatePlanNonce(p));e==nil{t.Fatal("preflight nonce promoted")}
 missing:=good;missing.Router=nil;if x,e:=NewPrivateObserverAssembler(signed,ap,observer,expected,missing);e==nil||x!=nil{t.Fatal("missing authenticated router accepted")}
 wrongExpected:=expected;wrongExpected.RouterIdentitySHA256=strings.Repeat("6",64);if x,e:=NewPrivateObserverAssembler(signed,ap,observer,wrongExpected,good);e==nil||x!=nil{t.Fatal("unsigned expectation substitution")}
 badRouter:=router;badRouter.Authenticated=false;badPublic:=public;badPublic.ExternalUnix=now.Add(-time.Minute).Unix();badRuntime:=runtime;badRuntime.RevocationHealthy=false
 for _,sources:=range []PrivateObserverSources{makeSources(public,badRouter,runtime),makeSources(badPublic,router,runtime),makeSources(public,router,badRuntime)}{bad,e:=NewPrivateObserverAssembler(signed,ap,observer,expected,sources);if e!=nil{t.Fatal(e)};if out,e:=bad.Observe(t.Context(),p,nonce);e==nil||len(out.Payload)!=0{t.Fatal("missing/stale actual fact signed")}}
}
