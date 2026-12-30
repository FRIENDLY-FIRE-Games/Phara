package voicepermitreview

import (
 "bytes"
 "context"
 "crypto/ed25519"
 "encoding/json"
 "time"
)

// Typed measurements are delivered by reviewed authenticated source adapters,
// never browser/root-env booleans. Real router and runtime adapters are
// intentionally absent until actual identity, management API, deployed media
// listener/certs and revocation readiness are verified. No fallback from
// missing router WAN to public source address.
type PrivateRouterWANMeasurement struct {
 SourceIdentitySHA256 string
 IPv4 string
 ObservedUnix int64
 Authenticated bool
}
type PrivateRuntimeMeasurement struct {
 Scope,Permit,ManifestSHA256,InstanceNonceSHA256 string
 RuntimeIdentitySHA256,ListenerManifestSHA256 string
 NodeIPv4,SiteCertSHA256,TURNCertSHA256 string
 ObservedUnix int64
 CertificateHealthy,RuntimeIdentityVerified,RevocationHealthy bool
}
type PrivateObserverSources struct {
 Public func(context.Context)(PrivatePublicMeasurement,error)
 Router func(context.Context)(PrivateRouterWANMeasurement,error)
 Runtime func(context.Context,PrivateInstalledPlan,string,bool)(PrivateRuntimeMeasurement,error)
}
type PrivateObserverExpected struct {
 RouterIdentitySHA256,RuntimeIdentitySHA256,ListenerManifestSHA256 string
 SiteCertSHA256,TURNCertSHA256 string
}
func(p PrivateObserverExpected)Digest()string{if !p.Valid(){return ""};raw,e:=json.Marshal(p);if e!=nil{return ""};return Digest(append([]byte("phara.voice-canary.private-observer-expected.v1\x00"),raw...))}
func(p PrivateObserverExpected)Valid()bool{return ReviewHash(p.RouterIdentitySHA256)&&ReviewHash(p.RuntimeIdentitySHA256)&&ReviewHash(p.ListenerManifestSHA256)&&ReviewHash(p.SiteCertSHA256)&&ReviewHash(p.TURNCertSHA256)&&p.SiteCertSHA256!=p.TURNCertSHA256}

type PrivateObserverAssembler struct {
 planSigned Signed
 plan PrivateInstalledPlan
 expected PrivateObserverExpected
 sources PrivateObserverSources
 key ed25519.PrivateKey
}

func NewPrivateObserverAssembler(planSigned Signed,authority ed25519.PublicKey,key ed25519.PrivateKey,expected PrivateObserverExpected,sources PrivateObserverSources)(*PrivateObserverAssembler,error){
 if len(authority)!=ed25519.PublicKeySize||len(key)!=ed25519.PrivateKeySize||bytes.Equal(authority,key.Public().(ed25519.PublicKey))||!expected.Valid()||sources.Public==nil||sources.Router==nil||sources.Runtime==nil{return nil,ErrReviewTransport}
 var plan PrivateInstalledPlan;if !VerifyCanonical(PrivatePlanDomain,authority,planSigned,&plan)||!plan.Spec.Valid()||plan.Spec.Scope!=plan.Intent.Scope||plan.Spec.ManifestSHA256!=plan.Intent.ManifestSHA256||plan.AuthorityKeySHA256!=Digest(authority)||plan.ObserverKeySHA256!=Digest(key.Public().(ed25519.PublicKey))||plan.ObserverExpectedSHA256!=expected.Digest()||!ReviewHash(plan.SchemaManifestSHA256)||!ReviewHash(plan.RecoverySHA256){return nil,ErrReviewTransport};if _,ok:=IntentDigest(plan.Intent);!ok{return nil,ErrReviewTransport}
 return &PrivateObserverAssembler{planSigned:Signed{Payload:append([]byte(nil),planSigned.Payload...),Signature:append([]byte(nil),planSigned.Signature...)},plan:plan,expected:expected,sources:sources,key:append(ed25519.PrivateKey(nil),key...)},nil
}

func(a *PrivateObserverAssembler)sample(ctx context.Context,nonce string,preflight bool)(Observation,error){
 if a==nil||!ReviewHash(nonce)||ctx.Err()!=nil||(!preflight&&nonce==PrivatePlanNonce(a.plan))||(preflight&&nonce!=PrivatePlanNonce(a.plan)){return Observation{},ErrReviewTransport}
 // Verified sources may retain a short public sample, but original timestamps
 // must stay intact. All sources are mandatory, no reconstruction from an
 // outbound IP or one-use diagnostic.
 work,cancel:=context.WithTimeout(ctx,1500*time.Millisecond);defer cancel()
 type publicResult struct{value PrivatePublicMeasurement;e error};type routerResult struct{value PrivateRouterWANMeasurement;e error};type runtimeResult struct{value PrivateRuntimeMeasurement;e error}
 pc:=make(chan publicResult,1);rc:=make(chan routerResult,1);nc:=make(chan runtimeResult,1)
 go func(){v,e:=a.sources.Public(work);pc<-publicResult{v,e}}();go func(){v,e:=a.sources.Router(work);rc<-routerResult{v,e}}();go func(){v,e:=a.sources.Runtime(work,a.plan,nonce,preflight);nc<-runtimeResult{v,e}}()
 var p PrivatePublicMeasurement;var r PrivateRouterWANMeasurement;var n PrivateRuntimeMeasurement
 for range 3{select{case v:=<-pc:if v.e!=nil{return Observation{},ErrReviewTransport};p=v.value;pc=nil;case v:=<-rc:if v.e!=nil{return Observation{},ErrReviewTransport};r=v.value;rc=nil;case v:=<-nc:if v.e!=nil{return Observation{},ErrReviewTransport};n=v.value;nc=nil;case <-work.Done():return Observation{},ErrReviewTransport}}
 now:=time.Now().UTC();if work.Err()!=nil||a.plan.IssuedUnix<=0||a.plan.IssuedUnix>now.Unix()||a.plan.ExpiresUnix<=now.Unix()||a.plan.ExpiresUnix>a.plan.Intent.EndUnix||a.plan.ExpiresUnix-a.plan.IssuedUnix>3600||now.Unix()<a.plan.Intent.StartUnix||!r.Authenticated||r.SourceIdentitySHA256!=a.expected.RouterIdentitySHA256||!PublicIPv4(r.IPv4)||p.ExternalIPv4!=([2]string{r.IPv4,r.IPv4})||p.SiteIPv4!=p.ExternalIPv4||p.TURNIPv4!=p.ExternalIPv4||p.SiteNoAAAA!=([2]bool{true,true})||p.TURNNoAAAA!=([2]bool{true,true})||n.Scope!=a.plan.Spec.Scope||n.Permit!=a.plan.Permit||n.ManifestSHA256!=a.plan.Spec.ManifestSHA256||n.InstanceNonceSHA256!=nonce||n.RuntimeIdentitySHA256!=a.expected.RuntimeIdentitySHA256||n.ListenerManifestSHA256!=a.expected.ListenerManifestSHA256||n.NodeIPv4!=r.IPv4||n.SiteCertSHA256!=a.expected.SiteCertSHA256||n.TURNCertSHA256!=a.expected.TURNCertSHA256||!n.CertificateHealthy||!n.RuntimeIdentityVerified||!n.RevocationHealthy{return Observation{},ErrReviewTransport}
 for _,t:=range []int64{p.ExternalUnix,p.SiteUnix,p.TURNUnix,r.ObservedUnix,n.ObservedUnix}{if t<=0||t>now.Unix()||!now.Before(time.Unix(t,0).Add(StatusFreshness)){return Observation{},ErrReviewTransport}}
 oldest:=p.ExternalUnix;if r.ObservedUnix<oldest{oldest=r.ObservedUnix};if n.ObservedUnix<oldest{oldest=n.ObservedUnix}
 sample:=Observation{Permit:a.plan.Permit,Scope:a.plan.Spec.Scope,Manifest:a.plan.Spec.ManifestSHA256,InstanceNonceSHA256:nonce,WAN:r.IPv4,External:p.ExternalIPv4[0],Node:n.NodeIPv4,Site:p.SiteIPv4,TURN:p.TURNIPv4,SiteNoAAAA:p.SiteNoAAAA,TURNNoAAAA:p.TURNNoAAAA,CertificateHealthy:n.CertificateHealthy,RuntimeIdentityVerified:n.RuntimeIdentityVerified,RevocationHealthy:n.RevocationHealthy,ObservedUnix:oldest,SiteUnix:p.SiteUnix,TURNUnix:p.TURNUnix}
 if _,ok:=ObserverDeadline(sample,a.plan.Permit,nonce,a.plan.Intent,now);!ok{return Observation{},ErrReviewTransport};return sample,nil
}

// Preflight and runtime observations use distinct signed domains. Neither
// accepts a preflight as process evidence or a stale public diagnostic.
func(a *PrivateObserverAssembler)Preflight(ctx context.Context)(Signed,error){
 if a==nil{return Signed{},ErrReviewTransport};sample,e:=a.sample(ctx,PrivatePlanNonce(a.plan),true);if e!=nil{return Signed{},e};out,ok:=Sign(PrivateReadinessDomain,a.key,PrivateReadiness{PlanSHA256:Digest(a.planSigned.Payload),SchemaManifestSHA256:a.plan.SchemaManifestSHA256,RecoverySHA256:a.plan.RecoverySHA256,Observation:sample});if !ok{return Signed{},ErrReviewTransport};return out,nil
}
func(a *PrivateObserverAssembler)Observe(ctx context.Context,plan PrivateInstalledPlan,nonce string)(Signed,error){
 if a==nil||plan!=a.plan{return Signed{},ErrReviewTransport};sample,e:=a.sample(ctx,nonce,false);if e!=nil{return Signed{},e};out,ok:=Sign(ObserverDomain,a.key,sample);if !ok{return Signed{},ErrReviewTransport};return out,nil
}
