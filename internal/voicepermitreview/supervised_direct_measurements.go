package voicepermitreview

import (
 "context"
 "time"
)
// Only the owner-supervised direct policy uses these site-only public facts.
// The strict Measure() and its mandatory TURN/router/independent path remain
// unchanged. This adapter does not prove inbound ICE or router WAN identity.
type DirectPublicMeasurement struct {EgressIPv4,SiteIPv4 [2]string;SiteNoAAAA [2]bool;EgressUnix,SiteUnix int64}
func(m *PrivatePublicMeasurer) MeasureDirect(ctx context.Context,maintenance DirectMaintenance)(DirectPublicMeasurement,error){
 if _,ok:=DirectMaintenanceDigest(maintenance);!ok{return DirectPublicMeasurement{},ErrReviewTransport};site:=maintenance.SiteName;chain:=[]string{site,maintenance.DDNSName}
 type task struct{origin,name string;typ int};type result struct{index int;value string;unix int64;ok bool}
 tasks:=[6]task{{privateIpifyURL,"",0},{privateCloudflareTraceURL,"",0},{privateGoogleDNSURL,site,1},{privateGoogleDNSURL,site,28},{privateCloudflareDNSURL,site,1},{privateCloudflareDNSURL,site,28}}
 work,cancel:=context.WithTimeout(ctx,1500*time.Millisecond);defer cancel();out:=make(chan result,len(tasks));for i,job:=range tasks{go func(i int,j task){raw,e:=m.getForChain(work,j.origin,j.name,j.typ,chain);r:=result{index:i,unix:time.Now().UTC().Unix()};if e==nil{switch j.origin{case privateIpifyURL:r.value,r.ok=privatePlainIPv4(raw);case privateCloudflareTraceURL:r.value,r.ok=privateTraceIPv4(raw);default:r.value,r.ok=privateDNSResultForChain(raw,j.name,j.typ,chain)}};out<-r}(i,job)}
 var values [6]result;for range tasks{select{case r:=<-out:if !r.ok{return DirectPublicMeasurement{},ErrReviewTransport};values[r.index]=r;case <-work.Done():return DirectPublicMeasurement{},ErrReviewTransport}}
 earliest:=func(a,b int)int64{v:=values[a].unix;for i:=a+1;i<=b;i++{if values[i].unix<v{v=values[i].unix}};return v};p:=DirectPublicMeasurement{EgressIPv4:[2]string{values[0].value,values[1].value},SiteIPv4:[2]string{values[2].value,values[4].value},SiteNoAAAA:[2]bool{values[3].ok,values[5].ok},EgressUnix:earliest(0,1),SiteUnix:earliest(2,5)}
 if !PublicIPv4(p.EgressIPv4[0])||p.EgressIPv4[0]!=p.EgressIPv4[1]||p.SiteIPv4!=p.EgressIPv4{return DirectPublicMeasurement{},ErrReviewTransport};return p,nil
}

// Actual local facts must come from an independently configured fixed
// host verifier/standard-trust site TLS measurement; never env/client flags.
// This type has no router or independent external ICE field to fabricate.
type DirectRuntimeFact struct {RuntimeSHA256,SiteCertSHA256,AdvertisedIPv4 string;TLSHealthy,IdentityVerified,RevocationHealthy,TURNEnabled bool;TLSUnix,RuntimeUnix int64}
func AssembleDirectObservation(m DirectMaintenance,public DirectPublicMeasurement,r DirectRuntimeFact,id,nonce string,intent Intent,now time.Time)(DirectObservation,bool){
 o:=DirectObservation{Policy:SupervisedDirectPolicy,Permit:id,Scope:intent.Scope,ManifestSHA256:intent.ManifestSHA256,InstanceNonceSHA256:nonce,MaintenanceSHA256:intent.MaintenanceSHA256,EgressIPv4:public.EgressIPv4,SiteIPv4:public.SiteIPv4,SiteNoAAAA:public.SiteNoAAAA,AdvertisedIPv4:r.AdvertisedIPv4,RuntimeSHA256:r.RuntimeSHA256,SiteCertSHA256:r.SiteCertSHA256,TLSHealthy:r.TLSHealthy,RuntimeVerified:r.IdentityVerified,RevocationHealthy:r.RevocationHealthy,TURNEnabled:r.TURNEnabled,EgressUnix:public.EgressUnix,SiteUnix:public.SiteUnix,TLSUnix:r.TLSUnix,RuntimeUnix:r.RuntimeUnix,ObservedUnix:now.Unix()};_,ok:=DirectObservationDeadline(o,m,id,nonce,intent,now);return o,ok
}
