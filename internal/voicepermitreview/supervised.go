package voicepermitreview

// Review-only one-off signed DEVICE DIAGNOSTIC, not a WAN observer or permit.
// A device signature binds a challenge and measured transport facts; it does
// not attest router WAN, independent resolver authenticity, externally
// observed server outbound source, runtime private identity or revocation.
// No ordinary route, provider or invocation exists in this package.
import (
 "bufio"
 "bytes"
 "context"
 "crypto/ed25519"
 "crypto/tls"
 "crypto/x509"
 "errors"
 "io"
 "net"
 "net/http"
 "net/netip"
 "net/url"
 "strconv"
 "sort"
 "strings"
 "time"
 "phara/internal/platform"
)

const SupervisedChallengeDomain="phara.voice-supervised-device-challenge.v1\x00"
const SupervisedDeviceDomain="phara.voice-supervised-device-diagnostic.v1\x00"
const SupervisedSiteName="workspace.example.invalid"
const SupervisedTURNName="turn.workspace.example.invalid"
const SupervisedTTL=60*time.Second
var ErrSupervisedDiagnostic=errors.New("supervised device diagnostic unavailable")

type SupervisedChallenge struct {
 Permit string `json:"permit"`
 Scope string `json:"scope"`
 IntentSHA256 string `json:"intentSHA256"`
 ManifestSHA256 string `json:"manifestSHA256"`
 InstanceNonceSHA256 string `json:"instanceNonceSHA256"`
 ChallengeNonce string `json:"challengeNonce"`
 DeviceKeySHA256 string `json:"deviceKeySHA256"`
 ExpectedIPv4 string `json:"expectedIPv4"`
 SiteName string `json:"siteName"`
 TURNName string `json:"turnName"`
 SiteCertSHA256 string `json:"siteCertSHA256"`
 TURNCertSHA256 string `json:"turnCertSHA256"`
 ListenerManifestSHA256 string `json:"listenerManifestSHA256"`
 IssuedUnix int64 `json:"issuedUnix"`
 ExpiresUnix int64 `json:"expiresUnix"`
}

type DeviceDNSDiagnostic struct {
 Name string `json:"name"`
 CanonicalName string `json:"canonicalName"`
 Addresses []string `json:"addresses"`
 SampleUnix int64 `json:"sampleUnix"`
}

type DeviceTLSDiagnostic struct {
 Name string `json:"name"`
 RemoteIPv4 string `json:"remoteIPv4"`
 Port int `json:"port"`
 LeafSHA256 string `json:"leafSHA256"`
 // True only after normal x509 chain and hostname validation by Go TLS.
 ChainVerified bool `json:"chainVerified"`
 // App only: exact GET /readyz 200 with ready\n. TURN never sends HTTP.
 Ready bool `json:"ready"`
 SampleUnix int64 `json:"sampleUnix"`
}

type SupervisedDeviceEvidence struct {
 ChallengeSHA256 string `json:"challengeSHA256"`
 Permit string `json:"permit"`
 Scope string `json:"scope"`
 InstanceNonceSHA256 string `json:"instanceNonceSHA256"`
 ChallengeNonce string `json:"challengeNonce"`
 DeviceKeySHA256 string `json:"deviceKeySHA256"`
 // Explicit property: the local device system resolver, not two independent
 // authenticated resolver observations. Never promote this to Observation.
 DNSKind string `json:"dnsKind"`
 SiteDNS DeviceDNSDiagnostic `json:"siteDNS"`
 TURNDNS DeviceDNSDiagnostic `json:"turnDNS"`
 SiteTLS DeviceTLSDiagnostic `json:"siteTLS"`
 TURNTLS DeviceTLSDiagnostic `json:"turnTLS"`
 FinishedUnix int64 `json:"finishedUnix"`
}

func SupervisedChallengeValid(c SupervisedChallenge,now time.Time)bool{
 return platform.ValidID(c.Permit)&&platform.ValidID(c.Scope)&&ReviewHash(c.IntentSHA256)&&ReviewHash(c.ManifestSHA256)&&ReviewHash(c.InstanceNonceSHA256)&&ReviewHash(c.ChallengeNonce)&&ReviewHash(c.DeviceKeySHA256)&&PublicIPv4(c.ExpectedIPv4)&&c.SiteName==SupervisedSiteName&&c.TURNName==SupervisedTURNName&&ReviewHash(c.SiteCertSHA256)&&ReviewHash(c.TURNCertSHA256)&&c.SiteCertSHA256!=c.TURNCertSHA256&&ReviewHash(c.ListenerManifestSHA256)&&c.IssuedUnix>0&&c.IssuedUnix<=now.Unix()&&c.ExpiresUnix>now.Unix()&&c.ExpiresUnix-c.IssuedUnix<=int64(SupervisedTTL/time.Second)
}
func VerifySupervisedChallenge(authority,device ed25519.PublicKey,signed Signed,now time.Time)(SupervisedChallenge,bool){
 var c SupervisedChallenge
 if len(authority)!=ed25519.PublicKeySize||len(device)!=ed25519.PublicKeySize||bytes.Equal(authority,device)||!VerifyCanonical(SupervisedChallengeDomain,authority,signed,&c)||!SupervisedChallengeValid(c,now)||c.DeviceKeySHA256!=Digest(device){return SupervisedChallenge{},false};return c,true
}

// A valid receipt means only the independently provisioned device key signed
// these expected diagnostic observations. It NEVER authorizes a voice claim.
func VerifySupervisedDeviceEvidence(authority,device ed25519.PublicKey,signed,challenge Signed,now time.Time)(SupervisedDeviceEvidence,SupervisedChallenge,bool){
 c,ok:=VerifySupervisedChallenge(authority,device,challenge,now);if !ok{return SupervisedDeviceEvidence{},SupervisedChallenge{},false}
 var e SupervisedDeviceEvidence
 if len(device)!=ed25519.PublicKeySize||c.DeviceKeySHA256!=Digest(device)||!SupervisedChallengeValid(c,now)||!VerifyCanonical(SupervisedDeviceDomain,device,signed,&e)||e.ChallengeSHA256!=Digest(challenge.Payload)||e.Permit!=c.Permit||e.Scope!=c.Scope||e.InstanceNonceSHA256!=c.InstanceNonceSHA256||e.ChallengeNonce!=c.ChallengeNonce||e.DeviceKeySHA256!=c.DeviceKeySHA256||e.DNSKind!="device-system-resolver"||e.FinishedUnix<c.IssuedUnix||e.FinishedUnix>now.Unix()||e.FinishedUnix>=c.ExpiresUnix{return SupervisedDeviceEvidence{},SupervisedChallenge{},false}
 fresh:=func(t int64)bool{return t>=c.IssuedUnix&&t<=e.FinishedUnix&&t<c.ExpiresUnix}
 dns:=func(d DeviceDNSDiagnostic,name string)bool{return d.Name==name&&d.CanonicalName==c.SiteName&&len(d.Addresses)==1&&d.Addresses[0]==c.ExpectedIPv4&&fresh(d.SampleUnix)}
 tlsCheck:=func(d DeviceTLSDiagnostic,name,cert string,ready bool)bool{return d.Name==name&&d.RemoteIPv4==c.ExpectedIPv4&&d.Port==443&&d.LeafSHA256==cert&&d.ChainVerified&&d.Ready==ready&&fresh(d.SampleUnix)}
 if !dns(e.SiteDNS,c.SiteName)||!dns(e.TURNDNS,c.TURNName)||!tlsCheck(e.SiteTLS,c.SiteName,c.SiteCertSHA256,true)||!tlsCheck(e.TURNTLS,c.TURNName,c.TURNCertSHA256,false){return SupervisedDeviceEvidence{},SupervisedChallenge{},false};return e,c,true
}

func measureDeviceDNS(ctx context.Context,r *net.Resolver,name string)(DeviceDNSDiagnostic,error){
 // This is actual device-system resolution only. No independence/TLS claim.
 cname,e:=r.LookupCNAME(ctx,name+".");if e!=nil{return DeviceDNSDiagnostic{},ErrSupervisedDiagnostic};addresses,e:=r.LookupNetIP(ctx,"ip",name+".");if e!=nil||len(addresses)==0||len(addresses)>8{return DeviceDNSDiagnostic{},ErrSupervisedDiagnostic}
 out:=make([]string,0,len(addresses));seen:=map[netip.Addr]bool{};for _,a:=range addresses{if !a.IsValid()||a.Is4In6()||seen[a]{return DeviceDNSDiagnostic{},ErrSupervisedDiagnostic};seen[a]=true;out=append(out,a.String())};sort.Strings(out)
 return DeviceDNSDiagnostic{Name:name,CanonicalName:strings.ToLower(strings.TrimSuffix(cname,".")),Addresses:out,SampleUnix:time.Now().UTC().Unix()},nil
}

// Actual bounded direct TLS socket measurement, no proxy or redirect. The
// only non-loopback caller below has already verified a signed challenge
// with fixed exact names, public IPv4 and port443. Local tests use explicit
// synthetic loopback cert/port, never a production target or trust bypass.
func measureDeviceTLS(ctx context.Context,ip,name,cert string,port int,roots *x509.CertPool,ready bool)(DeviceTLSDiagnostic,error){
 addr:=net.JoinHostPort(ip,strconv.Itoa(port));dial:=net.Dialer{Timeout:2*time.Second};raw,e:=dial.DialContext(ctx,"tcp",addr);if e!=nil{return DeviceTLSDiagnostic{},ErrSupervisedDiagnostic};defer raw.Close()
 deadline:=time.Now().Add(3*time.Second);if d,ok:=ctx.Deadline();ok&&d.Before(deadline){deadline=d};_ = raw.SetDeadline(deadline)
 conn:=tls.Client(raw,&tls.Config{ServerName:name,RootCAs:roots,MinVersion:tls.VersionTLS12});if e=conn.HandshakeContext(ctx);e!=nil{return DeviceTLSDiagnostic{},ErrSupervisedDiagnostic};defer conn.Close()
 state:=conn.ConnectionState();host,remotePort,e:=net.SplitHostPort(conn.RemoteAddr().String());if e!=nil||host!=ip||remotePort!=strconv.Itoa(port)||len(state.VerifiedChains)==0||len(state.PeerCertificates)==0||Digest(state.PeerCertificates[0].Raw)!=cert{return DeviceTLSDiagnostic{},ErrSupervisedDiagnostic}
 if ready {
  request:=&http.Request{Method:"GET",URL:&url.URL{Path:"/readyz"},Host:name,Header:http.Header{"Connection":[]string{"close"}},Close:true}
  if e=request.Write(conn);e!=nil{return DeviceTLSDiagnostic{},ErrSupervisedDiagnostic}
  // Cap the entire response (headers plus body), not only the body.
  limited:=&io.LimitedReader{R:conn,N:8192};response,e:=http.ReadResponse(bufio.NewReader(limited),request);if e!=nil{return DeviceTLSDiagnostic{},ErrSupervisedDiagnostic};defer response.Body.Close()
  body,e:=io.ReadAll(io.LimitReader(response.Body,32));if e!=nil||response.StatusCode!=200||string(body)!="ready\n"||limited.N==0{return DeviceTLSDiagnostic{},ErrSupervisedDiagnostic}
 }
 return DeviceTLSDiagnostic{Name:name,RemoteIPv4:host,Port:port,LeafSHA256:cert,ChainVerified:true,Ready:ready,SampleUnix:time.Now().UTC().Unix()},nil
}

// Actual device implementation is deliberately unregistered. It can only
// measure the exact signed, unexpired owned site and TURN name/IPv4/cert on
// TCP443. It produces bounded signed diagnostics only, no credential-bearing
// request, TURN allocation, media grant, provider setup, DNS/port mutation or
// arbitrary URL. Call only in a separately authorized practical test.
func ProbeSupervisedDevice(parent context.Context,authority ed25519.PublicKey,device ed25519.PrivateKey,challenge Signed)(Signed,error){
 if len(device)!=ed25519.PrivateKeySize{return Signed{},ErrSupervisedDiagnostic};pub:=device.Public().(ed25519.PublicKey);c,ok:=VerifySupervisedChallenge(authority,pub,challenge,time.Now().UTC());if !ok{return Signed{},ErrSupervisedDiagnostic}
 deadline:=time.Unix(c.ExpiresUnix,0);if d:=time.Now().Add(10*time.Second);d.Before(deadline){deadline=d};ctx,cancel:=context.WithDeadline(parent,deadline);defer cancel()
 r:=&net.Resolver{PreferGo:true,StrictErrors:true};site,e:=measureDeviceDNS(ctx,r,c.SiteName);if e!=nil{return Signed{},e};turn,e:=measureDeviceDNS(ctx,r,c.TURNName);if e!=nil{return Signed{},e}
 // Do not dial a target not confirmed by the exact device DNS result. No
 // private/alternate address, multiple A, AAAA or CNAME mismatch accepted.
 for _,d:=range []DeviceDNSDiagnostic{site,turn}{if d.CanonicalName!=c.SiteName||len(d.Addresses)!=1||d.Addresses[0]!=c.ExpectedIPv4{return Signed{},ErrSupervisedDiagnostic}}
 app,e:=measureDeviceTLS(ctx,c.ExpectedIPv4,c.SiteName,c.SiteCertSHA256,443,nil,true);if e!=nil{return Signed{},e};relay,e:=measureDeviceTLS(ctx,c.ExpectedIPv4,c.TURNName,c.TURNCertSHA256,443,nil,false);if e!=nil{return Signed{},e}
 evidence:=SupervisedDeviceEvidence{ChallengeSHA256:Digest(challenge.Payload),Permit:c.Permit,Scope:c.Scope,InstanceNonceSHA256:c.InstanceNonceSHA256,ChallengeNonce:c.ChallengeNonce,DeviceKeySHA256:c.DeviceKeySHA256,DNSKind:"device-system-resolver",SiteDNS:site,TURNDNS:turn,SiteTLS:app,TURNTLS:relay,FinishedUnix:time.Now().UTC().Unix()}
 signed,ok:=Sign(SupervisedDeviceDomain,device,evidence);if !ok{return Signed{},ErrSupervisedDiagnostic};if _,_,ok=VerifySupervisedDeviceEvidence(authority,pub,signed,challenge,time.Now().UTC());!ok{return Signed{},ErrSupervisedDiagnostic};return signed,nil
}
