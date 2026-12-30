package voicepermitreview

// Fixed read-only public measurement adapters for a future independent
// observer process. Not used by ordinary startup; no actual requests or
// keys are configured by this source. These facts alone never authorize or
// sign voice observations.
import (
 "bytes"
 "context"
 "crypto/tls"
 "encoding/json"
 "io"
 "net/http"
 "net/url"
 "strings"
 "time"
)

const privateDDNSName="workspace-ddns.example.invalid"
const privateIpifyURL="https://api.ipify.org"
const privateCloudflareTraceURL="https://www.cloudflare.com/cdn-cgi/trace"
const privateGoogleDNSURL="https://dns.google/resolve"
const privateCloudflareDNSURL="https://cloudflare-dns.com/dns-query"

type PrivatePublicMeasurement struct {
 ExternalIPv4 [2]string
 SiteIPv4 [2]string
 TURNIPv4 [2]string
 SiteNoAAAA [2]bool
 TURNNoAAAA [2]bool
 ExternalUnix,SiteUnix,TURNUnix int64
}

// The proposed exact chain is the directly observed current site's DDNS
// target and the future reviewed dedicated TURN CNAME to the site. No TURN
// DNS record is currently deployed; missing/different chain denies.
func privateExpectedDNSChain(name string)[]string{switch name{case SupervisedSiteName:return []string{SupervisedSiteName,privateDDNSName};case SupervisedTURNName:return []string{SupervisedTURNName,SupervisedSiteName,privateDDNSName};default:return nil}}

func privatePlainIPv4(body []byte)(string,bool){s:=strings.TrimSpace(string(body));return s,PublicIPv4(s)}
func privateTraceIPv4(body []byte)(string,bool){if bytes.ContainsRune(body,'\r'){return "",false};var ip string;for _,line:=range strings.Split(strings.TrimSpace(string(body)),"\n"){if strings.ContainsRune(line,'\r'){return "",false};if strings.HasPrefix(line,"ip="){if ip!=""{return "",false};ip=strings.TrimPrefix(line,"ip=");if !PublicIPv4(ip){return "",false}}};return ip,PublicIPv4(ip)}

// Reject duplicate object keys before typed decode (encoding/json alone takes
// last occurrence). Bounded response and depth, no raw response logging.
func privateDNSUniqueJSON(raw []byte)bool{
 d:=json.NewDecoder(bytes.NewReader(raw));var scan func(int)bool
 scan=func(depth int)bool{if depth>12{return false};token,e:=d.Token();if e!=nil{return false};if delim,ok:=token.(json.Delim);ok{switch delim{case '{':seen:=map[string]bool{};for d.More(){key,e:=d.Token();s,ok:=key.(string);s=strings.ToLower(s);if e!=nil||!ok||seen[s]{return false};seen[s]=true;if !scan(depth+1){return false}};end,e:=d.Token();return e==nil&&end==json.Delim('}');case '[':for d.More(){if !scan(depth+1){return false}};end,e:=d.Token();return e==nil&&end==json.Delim(']');default:return false}};return true};if !scan(0){return false};_,e:=d.Token();return e==io.EOF
}
type privateDNSRecord struct{Name string `json:"name"`;Type int `json:"type"`;Data string `json:"data"`}
type privateDNSResponse struct{Status *int `json:"Status"`;TC bool `json:"TC"`;Question []privateDNSRecord `json:"Question"`;Answer []privateDNSRecord `json:"Answer"`}
func privateDNSName(s string)string{return strings.TrimSuffix(strings.ToLower(s),".")}

func privateDNSResult(raw []byte,name string,typ int)(string,bool){
 return privateDNSResultForChain(raw,name,typ,privateExpectedDNSChain(name))
}
func privateDNSResultForChain(raw []byte,name string,typ int,chain []string)(string,bool){
 if len(chain)==0||chain[0]!=name||(typ!=1&&typ!=28)||len(raw)==0||len(raw)>8192||!privateDNSUniqueJSON(raw){return "",false}
 var r privateDNSResponse;if json.Unmarshal(raw,&r)!=nil||r.Status==nil||*r.Status!=0||r.TC||len(r.Question)!=1||privateDNSName(r.Question[0].Name)!=name||r.Question[0].Type!=typ{return "",false}
 links:=map[string]string{};ip:=""
 for _,a:=range r.Answer{n:=privateDNSName(a.Name);switch a.Type{
 case 5:if _,ok:=links[n];ok{return "",false};links[n]=privateDNSName(a.Data)
 case 1:if typ!=1||n!=chain[len(chain)-1]||ip!=""||!PublicIPv4(a.Data){return "",false};ip=a.Data
 default:return "",false
 }}
 if len(links)!=len(chain)-1{return "",false};for i:=0;i<len(chain)-1;i++{if links[chain[i]]!=chain[i+1]{return "",false}}
 if typ==1{return ip,PublicIPv4(ip)};return "",ip==""
}

type PrivatePublicMeasurer struct {client *http.Client}
func NewPrivatePublicMeasurer()*PrivatePublicMeasurer{
 transport:=&http.Transport{Proxy:nil,TLSClientConfig:&tls.Config{MinVersion:tls.VersionTLS12},MaxIdleConnsPerHost:2,IdleConnTimeout:5*time.Second}
 return &PrivatePublicMeasurer{client:&http.Client{Transport:transport,Timeout:1500*time.Millisecond,CheckRedirect:func(*http.Request,[]*http.Request)error{return ErrReviewTransport}}}
}
func(m *PrivatePublicMeasurer)Close(){if m!=nil&&m.client!=nil{m.client.CloseIdleConnections()}}
func(m *PrivatePublicMeasurer)get(ctx context.Context,origin,name string,typ int)([]byte,error){
 return m.getForChain(ctx,origin,name,typ,privateExpectedDNSChain(name))
}
func(m *PrivatePublicMeasurer)getForChain(ctx context.Context,origin,name string,typ int,chain []string)([]byte,error){
 if m==nil||m.client==nil||ctx.Err()!=nil{return nil,ErrReviewTransport}
 endpoint:=origin
 switch origin{case privateIpifyURL,privateCloudflareTraceURL:if name!=""||typ!=0{return nil,ErrReviewTransport}
 case privateGoogleDNSURL,privateCloudflareDNSURL:if len(chain)==0||chain[0]!=name||(typ!=1&&typ!=28){return nil,ErrReviewTransport};record:="A";if typ==28{record="AAAA"};q:=url.Values{"name":{name},"type":{record}};endpoint=origin+"?"+q.Encode()
 default:return nil,ErrReviewTransport}
 req,e:=http.NewRequestWithContext(ctx,"GET",endpoint,nil);if e!=nil{return nil,ErrReviewTransport};if typ!=0{req.Header.Set("Accept","application/dns-json")};res,e:=m.client.Do(req);if e!=nil{return nil,ErrReviewTransport};defer res.Body.Close();if res.StatusCode!=200||res.TLS==nil||len(res.TLS.VerifiedChains)==0{return nil,ErrReviewTransport}
 raw,e:=io.ReadAll(io.LimitReader(res.Body,8193));if e!=nil||len(raw)==0||len(raw)>8192||ctx.Err()!=nil{return nil,ErrReviewTransport};return raw,nil
}

// Obtain a complete bounded read-only sample in parallel (all-or-nothing).
// Missing TURN record or any source mismatch is a denial, not a fallback. A
// separately reviewed observer may retain a sample only within original
// measured timestamps/freshness; this code never rewrites those timestamps.
func(m *PrivatePublicMeasurer)Measure(ctx context.Context)(PrivatePublicMeasurement,error){
 type task struct{origin,name string;typ int};type result struct{index int;value string;unix int64;ok bool}
 tasks:=[]task{{privateIpifyURL,"",0},{privateCloudflareTraceURL,"",0}}
 for _,name:=range []string{SupervisedSiteName,SupervisedTURNName}{for _,origin:=range []string{privateGoogleDNSURL,privateCloudflareDNSURL}{tasks=append(tasks,task{origin,name,1},task{origin,name,28})}}
 work,cancel:=context.WithTimeout(ctx,1500*time.Millisecond);defer cancel();out:=make(chan result,len(tasks));for i,job:=range tasks{go func(i int,j task){raw,e:=m.get(work,j.origin,j.name,j.typ);r:=result{index:i,unix:time.Now().UTC().Unix()};if e==nil{switch j.origin{case privateIpifyURL:r.value,r.ok=privatePlainIPv4(raw);case privateCloudflareTraceURL:r.value,r.ok=privateTraceIPv4(raw);default:r.value,r.ok=privateDNSResult(raw,j.name,j.typ)}};out<-r}(i,job)}
 var values [10]result;for range tasks{select{case r:=<-out:if !r.ok{return PrivatePublicMeasurement{},ErrReviewTransport};values[r.index]=r;case <-work.Done():return PrivatePublicMeasurement{},ErrReviewTransport}}
 earliest:=func(a,b int)int64{v:=values[a].unix;for i:=a+1;i<=b;i++{if values[i].unix<v{v=values[i].unix}};return v}
 p:=PrivatePublicMeasurement{ExternalIPv4:[2]string{values[0].value,values[1].value},SiteIPv4:[2]string{values[2].value,values[4].value},TURNIPv4:[2]string{values[6].value,values[8].value},SiteNoAAAA:[2]bool{values[3].ok,values[5].ok},TURNNoAAAA:[2]bool{values[7].ok,values[9].ok},ExternalUnix:earliest(0,1),SiteUnix:earliest(2,5),TURNUnix:earliest(6,9)}
 if !PublicIPv4(p.ExternalIPv4[0])||p.ExternalIPv4[0]!=p.ExternalIPv4[1]||p.SiteIPv4!=p.ExternalIPv4||p.TURNIPv4!=p.ExternalIPv4{return PrivatePublicMeasurement{},ErrReviewTransport};return p,nil
}
