package voicepermitreview

// Deliberately loopback-only review transport. Ordinary auth/messenger startup
// never registers these paths or constructs this client. No real listener,
// DNS, provider, credentials, certificate issuance or production config.
import (
 "bytes"
 "context"
 "crypto/tls"
 "crypto/x509"
 "encoding/json"
 "errors"
 "io"
 "net"
 "net/http"
 "net/url"
 "strconv"
 "time"
)
const ClaimPath="/internal/review/voice-permit/claim"
const StatusPath="/internal/review/voice-permit/status"
const maxEnvelope=8192
var ErrReviewTransport=errors.New("voice permit review transport unavailable")
type Exchange func(context.Context,Signed)(Signed,error)

func parseEnvelope(raw []byte)(Signed,bool){
 var s Signed
 if len(raw)==0||len(raw)>maxEnvelope||json.Unmarshal(raw,&s)!=nil{return Signed{},false}
 canonical,e:=json.Marshal(s);return s,e==nil&&bytes.Equal(canonical,raw)
}
func LoopbackHandler(claim,status Exchange)http.Handler{
 return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  w.Header().Set("Cache-Control","no-store")
  host,_,e:=net.SplitHostPort(r.RemoteAddr);if e!=nil||host!="127.0.0.1"||r.TLS==nil||r.Method!="POST"||r.URL.RawQuery!=""||r.URL.ForceQuery||r.Header.Get("Content-Type")!="application/json"{http.Error(w,"review unavailable",http.StatusForbidden);return}
  var exchange Exchange;switch r.URL.Path{case ClaimPath:exchange=claim;case StatusPath:exchange=status;default:http.NotFound(w,r);return}
  if exchange==nil{http.Error(w,"review unavailable",http.StatusServiceUnavailable);return}
  raw,e:=io.ReadAll(http.MaxBytesReader(w,r.Body,maxEnvelope));if e!=nil{http.Error(w,"review unavailable",400);return};signed,ok:=parseEnvelope(raw);if !ok{http.Error(w,"review unavailable",400);return}
  ctx,cancel:=context.WithTimeout(r.Context(),2*time.Second);defer cancel()
  out,e:=exchange(ctx,signed);if e!=nil{http.Error(w,"review unavailable",http.StatusServiceUnavailable);return}
  body,e:=json.Marshal(out);if e!=nil||len(body)>maxEnvelope{http.Error(w,"review unavailable",http.StatusServiceUnavailable);return};w.Header().Set("Content-Type","application/json");_,_=w.Write(body)
 })
}

// Synthetic-only client: exact loopback HTTPS and explicitly provided trust
// roots. No proxies, redirects, credential headers or configurable URL paths.
// A real private deployment needs distinct reviewed identities/mTLS and a
// separately approved non-loopback transport; never loosen this constructor.
type LoopbackClient struct{ origin string; client *http.Client }
func NewLoopbackClient(origin string,roots *x509.CertPool)(*LoopbackClient,error){
 u,e:=url.Parse(origin);if e!=nil||u==nil||u.Scheme!="https"||u.Hostname()!="127.0.0.1"||u.User!=nil||u.Path!=""||u.RawQuery!=""||u.ForceQuery||u.Fragment!=""||roots==nil{return nil,ErrReviewTransport}
 port,e:=strconv.Atoi(u.Port());if e!=nil||port<1024||port>65535||origin!="https://127.0.0.1:"+strconv.Itoa(port){return nil,ErrReviewTransport}
 tr:=&http.Transport{Proxy:nil,TLSClientConfig:&tls.Config{RootCAs:roots.Clone(),ServerName:"127.0.0.1",MinVersion:tls.VersionTLS13},DisableKeepAlives:true}
 return &LoopbackClient{origin,&http.Client{Transport:tr,Timeout:2*time.Second,CheckRedirect:func(*http.Request,[]*http.Request)error{return ErrReviewTransport}}},nil
}
func(c *LoopbackClient)exchange(ctx context.Context,path string,signed Signed)(Signed,error){
 if c==nil||c.client==nil||(path!=ClaimPath&&path!=StatusPath){return Signed{},ErrReviewTransport};raw,e:=json.Marshal(signed);if e!=nil||len(raw)>maxEnvelope{return Signed{},ErrReviewTransport}
 r,e:=http.NewRequestWithContext(ctx,"POST",c.origin+path,bytes.NewReader(raw));if e!=nil{return Signed{},ErrReviewTransport};r.Header.Set("Content-Type","application/json")
 res,e:=c.client.Do(r);if e!=nil{return Signed{},ErrReviewTransport};defer res.Body.Close();if res.StatusCode!=200||res.Header.Get("Cache-Control")!="no-store"||res.Header.Get("Content-Type")!="application/json"{return Signed{},ErrReviewTransport};body,e:=io.ReadAll(io.LimitReader(res.Body,maxEnvelope+1));if e!=nil{return Signed{},ErrReviewTransport};out,ok:=parseEnvelope(body);if !ok{return Signed{},ErrReviewTransport};return out,nil
}
func(c *LoopbackClient)Claim(ctx context.Context,signed Signed)(Signed,error){return c.exchange(ctx,ClaimPath,signed)}
func(c *LoopbackClient)Status(ctx context.Context,signed Signed)(Signed,error){return c.exchange(ctx,StatusPath,signed)}
