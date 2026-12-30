package voicepermitreview

// Review-only private authority transport. Not the synthetic loopback client
// and not the public app listener. No listeners, keys, certificates, DNS,
// provider configuration or routes are provisioned by this source.
import (
 "bytes"
 "context"
 "crypto"
 "crypto/tls"
 "crypto/x509"
 "encoding/json"
 "io"
 "net"
 "net/http"
 "net/netip"
 "time"
 "phara/internal/platform"
)

const PrivateAuthorityName="voice-authority.phara.internal"
const PrivateRuntimeName="voice-runtime.phara.internal"
const PrivateAuthorityPort="8443"
const PrivateClaimPath="/internal/voice-permit/v1/claim"
const PrivateStatusPath="/internal/voice-permit/v1/status"

// Exact values must come from reviewed installed private manifest, never
// browser/env alone. A /29 inventory/collision/firewall review remains required.
// This fixed transport may use only the two distinct reviewed private IPv4s.
type PrivateAuthoritySpec struct {
 Scope string
 ManifestSHA256 string
 AuthorityIPv4 string
 RuntimeIPv4 string
 AuthorityCertSHA256 string
 RuntimeCertSHA256 string
}

func(p PrivateAuthoritySpec)Valid()bool{
 a,e:=netip.ParseAddr(p.AuthorityIPv4);b,e2:=netip.ParseAddr(p.RuntimeIPv4)
 if e!=nil||e2!=nil||!a.Is4()||!b.Is4()||a.String()!=p.AuthorityIPv4||b.String()!=p.RuntimeIPv4||!a.IsPrivate()||!b.IsPrivate()||a==b{return false}
 network:=netip.PrefixFrom(a,29).Masked();if !network.Contains(b){return false};bits:=a.As4();other:=b.As4();if bits[3]&7==0||bits[3]&7==7||other[3]&7==0||other[3]&7==7{return false}
 return platform.ValidID(p.Scope)&&ReviewHash(p.ManifestSHA256)&&ReviewHash(p.AuthorityCertSHA256)&&ReviewHash(p.RuntimeCertSHA256)&&p.AuthorityCertSHA256!=p.RuntimeCertSHA256
}

func exactPrivateName(leaf *x509.Certificate,name string)bool{return leaf!=nil&&len(leaf.DNSNames)==1&&leaf.DNSNames[0]==name&&len(leaf.IPAddresses)==0&&len(leaf.EmailAddresses)==0&&len(leaf.URIs)==0&&leaf.VerifyHostname(name)==nil}
func exactPrivateCert(cert tls.Certificate,roots *x509.CertPool,name,fingerprint string,usage x509.ExtKeyUsage)bool{
 if len(cert.Certificate)==0||cert.PrivateKey==nil||roots==nil{return false};leaf,e:=x509.ParseCertificate(cert.Certificate[0]);if e!=nil||Digest(leaf.Raw)!=fingerprint||!exactPrivateName(leaf,name){return false};signer,ok:=cert.PrivateKey.(crypto.Signer);if !ok{return false};a,e:=x509.MarshalPKIXPublicKey(signer.Public());if e!=nil{return false};b,e:=x509.MarshalPKIXPublicKey(leaf.PublicKey);if e!=nil||!bytes.Equal(a,b){return false};intermediate:=x509.NewCertPool();for _,raw:=range cert.Certificate[1:]{c,e:=x509.ParseCertificate(raw);if e!=nil{return false};intermediate.AddCert(c)};_,e=leaf.Verify(x509.VerifyOptions{DNSName:name,Roots:roots,Intermediates:intermediate,KeyUsages:[]x509.ExtKeyUsage{usage}});return e==nil
}
func exactPrivatePeer(cs tls.ConnectionState,name,fingerprint string)bool{
 return cs.Version==tls.VersionTLS13&&len(cs.VerifiedChains)>0&&len(cs.PeerCertificates)>0&&Digest(cs.PeerCertificates[0].Raw)==fingerprint&&exactPrivateName(cs.PeerCertificates[0],name)
}

// Distinct narrow private TLS CA + leaf pin + expected peer SAN. Normal TLS
// chain/hostname validation stays enabled; no InsecureSkipVerify, callbacks
// bypassing chain verification, default system trust, or public CA auto issue.
func PrivateAuthorityServerTLS(p PrivateAuthoritySpec,roots *x509.CertPool,server tls.Certificate)(*tls.Config,error){
 if !p.Valid()||roots==nil||!exactPrivateCert(server,roots,PrivateAuthorityName,p.AuthorityCertSHA256,x509.ExtKeyUsageServerAuth){return nil,ErrReviewTransport}
 return &tls.Config{MinVersion:tls.VersionTLS13,MaxVersion:tls.VersionTLS13,Certificates:[]tls.Certificate{server},ClientAuth:tls.RequireAndVerifyClientCert,ClientCAs:roots.Clone(),VerifyConnection:func(cs tls.ConnectionState)error{if !exactPrivatePeer(cs,PrivateRuntimeName,p.RuntimeCertSHA256){return ErrReviewTransport};return nil}},nil
}
func PrivateAuthorityClientTLS(p PrivateAuthoritySpec,roots *x509.CertPool,client tls.Certificate)(*tls.Config,error){
 if !p.Valid()||roots==nil||!exactPrivateCert(client,roots,PrivateRuntimeName,p.RuntimeCertSHA256,x509.ExtKeyUsageClientAuth){return nil,ErrReviewTransport}
 return &tls.Config{MinVersion:tls.VersionTLS13,MaxVersion:tls.VersionTLS13,Certificates:[]tls.Certificate{client},RootCAs:roots.Clone(),ServerName:PrivateAuthorityName,VerifyConnection:func(cs tls.ConnectionState)error{if !exactPrivatePeer(cs,PrivateAuthorityName,p.AuthorityCertSHA256){return ErrReviewTransport};return nil}},nil
}

// Unregistered private handler for a dedicated TLS listener bound exactly to
// the reviewed authority IP:8443; never attach to Caddy/normal app mux. Socket
// peer IP and verified client certificate are mandatory, not forwarded headers.
func PrivateAuthorityHandler(p PrivateAuthoritySpec,claim,status Exchange)(http.Handler,error){return privateAuthorityHandler(p,claim,status,nil,nil)}
// Registration and observation are separate exact private endpoints. Neither is
// registered in ordinary HTTP. Independent collector remains mandatory.
func PrivateAuthorityExtendedHandler(p PrivateAuthoritySpec,claim,status,register,observation Exchange)(http.Handler,error){if register==nil||observation==nil{return nil,ErrReviewTransport};return privateAuthorityHandler(p,claim,status,register,observation)}
func privateAuthorityHandler(p PrivateAuthoritySpec,claim,status,register,observation Exchange)(http.Handler,error){
 if !p.Valid()||claim==nil||status==nil{return nil,ErrReviewTransport}
 return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  w.Header().Set("Cache-Control","no-store")
  host,_,e:=net.SplitHostPort(r.RemoteAddr);if e!=nil||host!=p.RuntimeIPv4||r.TLS==nil||!exactPrivatePeer(*r.TLS,PrivateRuntimeName,p.RuntimeCertSHA256)||r.Host!=PrivateAuthorityName+":"+PrivateAuthorityPort||r.Method!="POST"||r.URL.RawQuery!=""||r.URL.ForceQuery||r.URL.RawPath!=""||r.RequestURI!=r.URL.Path||len(r.Header.Values("Content-Type"))!=1||r.Header.Get("Content-Type")!="application/json"{http.Error(w,"private authority unavailable",http.StatusForbidden);return}
  // No browser cookie, forwarded identity, platform gateway/service bearer or
  // arbitrary destination is an authority for these exact private requests.
  for _,h:=range []string{"Cookie","Authorization","Proxy-Authorization","X-Phara-Capability","X-Phara-Gateway-Key","X-Phara-Account","X-Forwarded-For","X-Forwarded-Host","Forwarded"}{if len(r.Header.Values(h))!=0{http.Error(w,"private authority unavailable",403);return}}
  var exchange Exchange;switch r.URL.Path{case PrivateClaimPath:exchange=claim;case PrivateStatusPath:exchange=status;case PrivateRegistrationPath:exchange=register;case PrivateObservationPath:exchange=observation;default:http.NotFound(w,r);return};if exchange==nil{http.NotFound(w,r);return}
  raw,e:=io.ReadAll(http.MaxBytesReader(w,r.Body,maxEnvelope));if e!=nil{http.Error(w,"private authority unavailable",400);return};signed,ok:=parseEnvelope(raw);if !ok{http.Error(w,"private authority unavailable",400);return}
  ctx,cancel:=context.WithTimeout(r.Context(),2*time.Second);defer cancel();out,e:=exchange(ctx,signed);if e!=nil||ctx.Err()!=nil{http.Error(w,"private authority unavailable",http.StatusServiceUnavailable);return}
  body,e:=json.Marshal(out);if e!=nil||len(body)>maxEnvelope{http.Error(w,"private authority unavailable",http.StatusServiceUnavailable);return};w.Header().Set("Content-Type","application/json");_,_=w.Write(body)
 }),nil
}

type PrivateAuthorityClient struct{client *http.Client;spec PrivateAuthoritySpec}
func NewPrivateAuthorityClient(p PrivateAuthoritySpec,roots *x509.CertPool,client tls.Certificate)(*PrivateAuthorityClient,error){
 config,e:=PrivateAuthorityClientTLS(p,roots,client);if e!=nil{return nil,e}
 // Bind exact reviewed local runtime IP and connect exact private authority
 // IP, never arbitrary DNS/host/header, redirect or environment proxy.
 dial:=&net.Dialer{Timeout:2*time.Second,LocalAddr:&net.TCPAddr{IP:net.ParseIP(p.RuntimeIPv4)}}
 tr:=&http.Transport{Proxy:nil,TLSClientConfig:config,DisableKeepAlives:true,DialContext:func(ctx context.Context,network,addr string)(net.Conn,error){if network!="tcp"||addr!=PrivateAuthorityName+":"+PrivateAuthorityPort{return nil,ErrReviewTransport};return dial.DialContext(ctx,"tcp4",net.JoinHostPort(p.AuthorityIPv4,PrivateAuthorityPort))}}
 return &PrivateAuthorityClient{client:&http.Client{Transport:tr,Timeout:2*time.Second,CheckRedirect:func(*http.Request,[]*http.Request)error{return ErrReviewTransport}},spec:p},nil
}
func(c *PrivateAuthorityClient)exchange(ctx context.Context,path string,signed Signed)(Signed,error){
 if c==nil||c.client==nil||(path!=PrivateClaimPath&&path!=PrivateStatusPath&&path!=PrivateRegistrationPath&&path!=PrivateObservationPath){return Signed{},ErrReviewTransport};raw,e:=json.Marshal(signed);if e!=nil||len(raw)>maxEnvelope{return Signed{},ErrReviewTransport}
 r,e:=http.NewRequestWithContext(ctx,"POST","https://"+PrivateAuthorityName+":"+PrivateAuthorityPort+path,bytes.NewReader(raw));if e!=nil{return Signed{},ErrReviewTransport};r.Header.Set("Content-Type","application/json")
 res,e:=c.client.Do(r);if e!=nil{return Signed{},ErrReviewTransport};defer res.Body.Close();if res.StatusCode!=200||res.Header.Get("Cache-Control")!="no-store"||res.Header.Get("Content-Type")!="application/json"{return Signed{},ErrReviewTransport};body,e:=io.ReadAll(io.LimitReader(res.Body,maxEnvelope+1));if e!=nil{return Signed{},ErrReviewTransport};out,ok:=parseEnvelope(body);if !ok{return Signed{},ErrReviewTransport};return out,nil
}
func(c *PrivateAuthorityClient)Claim(ctx context.Context,signed Signed)(Signed,error){return c.exchange(ctx,PrivateClaimPath,signed)}
func(c *PrivateAuthorityClient)Status(ctx context.Context,signed Signed)(Signed,error){return c.exchange(ctx,PrivateStatusPath,signed)}

func(c *PrivateAuthorityClient)MatchesSpec(p PrivateAuthoritySpec)bool{return c!=nil&&c.client!=nil&&p.Valid()&&c.spec==p}
func(c *PrivateAuthorityClient)Register(ctx context.Context,signed Signed)(Signed,error){return c.exchange(ctx,PrivateRegistrationPath,signed)}
func(c *PrivateAuthorityClient)Observation(ctx context.Context,signed Signed)(Signed,error){return c.exchange(ctx,PrivateObservationPath,signed)}
