package voicepermitreview

import (
 "context"
 "crypto/ed25519"
 "crypto/tls"
 "io"
 "net"
 "net/http"
 "net/netip"
 "time"
)
// Actual standard-trust local site readiness; never claims public inbound
// ICE. Fixed LAN endpoint and exact public hostname, no proxy/redirect.
func MeasureDirectSiteTLS(ctx context.Context,siteLAN,siteName string)(string,int64,error){
 ip,e:=netip.ParseAddr(siteLAN);if !DirectDNSName(siteName)||e!=nil||!ip.Is4()||!ip.IsPrivate()||ip.String()!=siteLAN{return "",0,ErrReviewTransport}
 transport:=&http.Transport{Proxy:nil,TLSClientConfig:&tls.Config{MinVersion:tls.VersionTLS12,ServerName:siteName},DialContext:func(ctx context.Context,network,addr string)(net.Conn,error){if network!="tcp"||addr!=siteName+":443"{return nil,ErrReviewTransport};return (&net.Dialer{Timeout:1200*time.Millisecond}).DialContext(ctx,"tcp",net.JoinHostPort(siteLAN,"443"))},DisableKeepAlives:true};defer transport.CloseIdleConnections();client:=&http.Client{Transport:transport,Timeout:1500*time.Millisecond,CheckRedirect:func(*http.Request,[]*http.Request)error{return ErrReviewTransport}}
 req,e:=http.NewRequestWithContext(ctx,"GET","https://"+siteName+"/readyz",nil);if e!=nil{return "",0,ErrReviewTransport};res,e:=client.Do(req);if e!=nil{return "",0,ErrReviewTransport};defer res.Body.Close();body,e:=io.ReadAll(io.LimitReader(res.Body,64));if e!=nil||ctx.Err()!=nil||res.StatusCode!=200||res.TLS==nil||len(res.TLS.PeerCertificates)==0||len(res.TLS.VerifiedChains)==0||(string(body)!="ready"&&string(body)!="ready\n"){return "",0,ErrReviewTransport};return Digest(res.TLS.PeerCertificates[0].Raw),time.Now().UTC().Unix(),nil
}
// Actual installed host source must independently validate current exact
// Docker/namespace/config/listeners and actual control/removal readiness.
// This callback is trusted-code only; no browser, env or static substitute.
type DirectHostRuntimeFact struct {RuntimeSHA256,AdvertisedIPv4,SourceSHA256 string;IdentityVerified,RevocationHealthy,TURNEnabled bool;RuntimeUnix int64}
type DirectHostRuntimeSource func(context.Context,DirectInstalledPlan)(DirectHostRuntimeFact,error)
type DirectObserver struct{public *PrivatePublicMeasurer;host DirectHostRuntimeSource;siteLAN string;key ed25519.PrivateKey}
func NewDirectObserver(host DirectHostRuntimeSource,siteLAN string,key ed25519.PrivateKey)(*DirectObserver,error){ip,e:=netip.ParseAddr(siteLAN);if e!=nil||!ip.Is4()||!ip.IsPrivate()||ip.String()!=siteLAN||host==nil||len(key)!=ed25519.PrivateKeySize{return nil,ErrReviewTransport};return &DirectObserver{public:NewPrivatePublicMeasurer(),host:host,siteLAN:siteLAN,key:append(ed25519.PrivateKey(nil),key...)},nil}
func(a *DirectObserver) Close(){if a!=nil{a.public.Close();clear(a.key)}}
func(a *DirectObserver) sample(ctx context.Context,plan DirectInstalledPlan,nonce string)(DirectObservation,error){
 if a==nil||a.public==nil||a.host==nil||len(a.key)!=ed25519.PrivateKeySize||Digest(a.key.Public().(ed25519.PublicKey))!=plan.ObserverKeySHA256||!ReviewHash(nonce)||ctx.Err()!=nil{return DirectObservation{},ErrReviewTransport}
 work,cancel:=context.WithTimeout(ctx,2*time.Second);defer cancel();type publicResult struct{p DirectPublicMeasurement;e error};type tlsResult struct{sha string;at int64;e error};type hostResult struct{h DirectHostRuntimeFact;e error};pc:=make(chan publicResult,1);tc:=make(chan tlsResult,1);hc:=make(chan hostResult,1);go func(){p,e:=a.public.MeasureDirect(work,plan.Maintenance);pc<-publicResult{p,e}}();go func(){sha,at,e:=MeasureDirectSiteTLS(work,a.siteLAN,plan.Maintenance.SiteName);tc<-tlsResult{sha,at,e}}();go func(){h,e:=a.host(work,plan);hc<-hostResult{h,e}}();var p publicResult;var tls tlsResult;var host hostResult
 for i:=0;i<3;i++{select{case p=<-pc:pc=nil;case tls=<-tc:tc=nil;case host=<-hc:hc=nil;case <-work.Done():return DirectObservation{},ErrReviewTransport}};if p.e!=nil||tls.e!=nil||host.e!=nil||host.h.SourceSHA256!=plan.ObserverExpectedSHA256||work.Err()!=nil{return DirectObservation{},ErrReviewTransport};r:=DirectRuntimeFact{RuntimeSHA256:host.h.RuntimeSHA256,SiteCertSHA256:tls.sha,AdvertisedIPv4:host.h.AdvertisedIPv4,TLSHealthy:true,IdentityVerified:host.h.IdentityVerified,RevocationHealthy:host.h.RevocationHealthy,TURNEnabled:host.h.TURNEnabled,TLSUnix:tls.at,RuntimeUnix:host.h.RuntimeUnix};o,ok:=AssembleDirectObservation(plan.Maintenance,p.p,r,plan.Permit,nonce,plan.Intent,time.Now().UTC());if !ok{return DirectObservation{},ErrReviewTransport};return o,nil
}
func(a *DirectObserver) Observe(ctx context.Context,plan DirectInstalledPlan,nonce string)(Signed,error){o,e:=a.sample(ctx,plan,nonce);if e!=nil{return Signed{},e};out,ok:=Sign(DirectObservationDomain,a.key,o);if !ok{return Signed{},ErrReviewTransport};return out,nil}
func(a *DirectObserver) Readiness(ctx context.Context,plan DirectInstalledPlan,planSigned Signed)(Signed,error){o,e:=a.sample(ctx,plan,DirectPlanNonce(plan));if e!=nil{return Signed{},e};out,ok:=Sign(DirectReadinessDomain,a.key,DirectReadiness{PlanSHA256:Digest(planSigned.Payload),Observation:o});if !ok{return Signed{},ErrReviewTransport};return out,nil}
