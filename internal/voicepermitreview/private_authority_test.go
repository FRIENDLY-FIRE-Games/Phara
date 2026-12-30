package voicepermitreview

import (
 "bytes"
 "context"
 "crypto/ed25519"
 "crypto/rand"
 "crypto/tls"
 "crypto/x509"
 "encoding/hex"
 "encoding/json"
 "math/big"
 "net"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
 "time"
)

func privateFixture(t *testing.T)(PrivateAuthoritySpec,*x509.CertPool,tls.Certificate,tls.Certificate,tls.Certificate){
 t.Helper();now:=time.Now();caPub,caKey,e:=ed25519.GenerateKey(rand.Reader);if e!=nil{t.Fatal(e)}
 ca:=&x509.Certificate{SerialNumber:big.NewInt(1),NotBefore:now.Add(-time.Hour),NotAfter:now.Add(time.Hour),IsCA:true,BasicConstraintsValid:true,KeyUsage:x509.KeyUsageCertSign}
 caRaw,e:=x509.CreateCertificate(rand.Reader,ca,ca,caPub,caKey);if e!=nil{t.Fatal(e)};root,e:=x509.ParseCertificate(caRaw);if e!=nil{t.Fatal(e)};roots:=x509.NewCertPool();roots.AddCert(root)
 leaf:=func(n int64,name string,usage x509.ExtKeyUsage)tls.Certificate{pub,key,e:=ed25519.GenerateKey(rand.Reader);if e!=nil{t.Fatal(e)};c:=&x509.Certificate{SerialNumber:big.NewInt(n),NotBefore:now.Add(-time.Hour),NotAfter:now.Add(time.Hour),DNSNames:[]string{name},KeyUsage:x509.KeyUsageDigitalSignature,ExtKeyUsage:[]x509.ExtKeyUsage{usage}};raw,e:=x509.CreateCertificate(rand.Reader,c,root,pub,caKey);if e!=nil{t.Fatal(e)};return tls.Certificate{Certificate:[][]byte{raw,caRaw},PrivateKey:key}}
 server:=leaf(2,PrivateAuthorityName,x509.ExtKeyUsageServerAuth);client:=leaf(3,PrivateRuntimeName,x509.ExtKeyUsageClientAuth);foreign:=leaf(4,PrivateRuntimeName,x509.ExtKeyUsageClientAuth)
 spec:=PrivateAuthoritySpec{Scope:"11111111-1111-4111-8111-111111111111",ManifestSHA256:strings.Repeat("a",64),AuthorityIPv4:"192.168.244.2",RuntimeIPv4:"192.168.244.3",AuthorityCertSHA256:Digest(server.Certificate[0]),RuntimeCertSHA256:Digest(client.Certificate[0])};return spec,roots,server,client,foreign
}

func TestPrivateAuthorityReviewStrictTLS(t *testing.T){
 spec,roots,serverCert,clientCert,foreign:=privateFixture(t)
 if !spec.Valid(){t.Fatal("valid spec denied")}
 for _,ip:=range []string{"127.0.0.1","8.8.8.8","192.168.244.2","192.168.244.0","192.168.244.7","192.168.244.10"}{bad:=spec;bad.RuntimeIPv4=ip;if bad.Valid(){t.Fatal("invalid address accepted",ip)}}
 bad:=spec;bad.RuntimeCertSHA256=bad.AuthorityCertSHA256;if bad.Valid(){t.Fatal("same TLS cert accepted")}
 sc,e:=PrivateAuthorityServerTLS(spec,roots,serverCert);if e!=nil{t.Fatal(e)};cc,e:=PrivateAuthorityClientTLS(spec,roots,clientCert);if e!=nil{t.Fatal(e)}
 if _,e=PrivateAuthorityClientTLS(spec,roots,foreign);e==nil{t.Fatal("foreign cert accepted")}
 if _,e=PrivateAuthorityClientTLS(spec,nil,clientCert);e==nil{t.Fatal("system roots accepted")}
 states:=make(chan *tls.ConnectionState,1)
 server:=httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){states<-r.TLS;w.WriteHeader(204)}));server.TLS=sc;server.StartTLS();defer server.Close()
 // Test the production TLS configs over disposable synthetic loopback only;
 // never override the real client's private-address/peer socket requirement.
 dial:=func(ctx context.Context,n,a string)(net.Conn,error){return (&net.Dialer{}).DialContext(ctx,"tcp",server.Listener.Addr().String())}
 request:=func(config *tls.Config)error{tr:=&http.Transport{TLSClientConfig:config,DialContext:dial,DisableKeepAlives:true};defer tr.CloseIdleConnections();c:=&http.Client{Transport:tr,Timeout:2*time.Second};r,e:=c.Get("https://"+PrivateAuthorityName+"/");if e==nil{r.Body.Close()};return e}
 if e=request(cc);e!=nil{t.Fatal("actual mTLS",e)};var state *tls.ConnectionState;select{case state=<-states:case <-time.After(time.Second):t.Fatal("missing verified handshake")};if !exactPrivatePeer(*state,PrivateRuntimeName,spec.RuntimeCertSHA256){t.Fatal("missing verified peer")}
 foreignTLS:=cc.Clone();foreignTLS.Certificates=[]tls.Certificate{foreign};if e=request(foreignTLS);e==nil{t.Fatal("server accepted same-CA wrong leaf")}
 noCert:=cc.Clone();noCert.Certificates=nil;if e=request(noCert);e==nil{t.Fatal("server accepted absent client cert")}
 wrongName:=cc.Clone();wrongName.ServerName="other.invalid";if e=request(wrongName);e==nil{t.Fatal("client accepted wrong server name")}
 calls:=0;exchange:=func(ctx context.Context,s Signed)(Signed,error){calls++;return s,nil};handler,e:=PrivateAuthorityHandler(spec,exchange,exchange);if e!=nil{t.Fatal(e)}
 signed:=Signed{[]byte("synthetic"),bytes.Repeat([]byte{1},64)};body,_:=json.Marshal(signed)
 invoke:=func(path string,mut func(*http.Request),b []byte)int{r:=httptest.NewRequest("POST",path,bytes.NewReader(b));r.Host=PrivateAuthorityName+":"+PrivateAuthorityPort;r.RemoteAddr=spec.RuntimeIPv4+":12345";r.TLS=state;r.Header.Set("Content-Type","application/json");if mut!=nil{mut(r)};w:=httptest.NewRecorder();handler.ServeHTTP(w,r);return w.Code}
 for _,path:=range []string{PrivateClaimPath,PrivateStatusPath}{if n:=invoke(path,nil,body);n!=200{t.Fatal("handler rejected exact synthetic peer",n)}}
 for _,tc:=range []struct{name string;mut func(*http.Request)}{{"actual loopback",func(r *http.Request){r.RemoteAddr="127.0.0.1:12345"}},{"foreign IP",func(r *http.Request){r.RemoteAddr="192.168.244.4:12345"}},{"host",func(r *http.Request){r.Host="workspace.example.invalid"}},{"missing TLS",func(r *http.Request){r.TLS=nil}},{"forwarded",func(r *http.Request){r.Header.Set("Forwarded","for=192.168.244.3")}},{"authorization",func(r *http.Request){r.Header.Set("Authorization","synthetic")}},{"duplicate content",func(r *http.Request){r.Header.Add("Content-Type","application/json")}}}{if n:=invoke(PrivateClaimPath,tc.mut,body);n!=403{t.Fatal(tc.name,n)}}
 if n:=invoke(PrivateClaimPath+"?x=1",nil,body);n!=403{t.Fatal("query accepted",n)}
 if n:=invoke(PrivateClaimPath,nil,append(body,' '));n!=400{t.Fatal("noncanonical accepted",n)}
 if calls!=2{t.Fatal("unauthenticated adapter call",calls)}
}

func TestPrivateRuntimeBindingReviewExactReceipt(t *testing.T){
 spec,_,_,_,_:=privateFixture(t);now:=time.Now().UTC();runtime:=ed25519.NewKeyFromSeed(bytes.Repeat([]byte{91},32));authority:=ed25519.NewKeyFromSeed(bytes.Repeat([]byte{92},32));pub:=runtime.Public().(ed25519.PublicKey);auth:=authority.Public().(ed25519.PublicKey)
 id:="22222222-2222-4222-8222-222222222222";nonce:=strings.Repeat("b",64);intent:=Intent{Scope:spec.Scope,Channel:"33333333-3333-4333-8333-333333333333",Accounts:[2]int64{1,2},ManifestSHA256:spec.ManifestSHA256,MembershipSHA256:strings.Repeat("c",64),MaintenanceSHA256:strings.Repeat("d",64),StartUnix:now.Unix()-1,EndUnix:now.Unix()+60};d,ok:=IntentDigest(intent);if !ok{t.Fatal("fixture intent")}
 b:=PrivateRuntimeBinding{id,spec.Scope,hex.EncodeToString(d[:]),spec.ManifestSHA256,nonce,Digest(pub),spec.AuthorityIPv4,spec.RuntimeIPv4,spec.AuthorityCertSHA256,spec.RuntimeCertSHA256,now.Unix(),now.Unix()+30};signed,_:=Sign(PrivateRuntimeBindingDomain,authority,b)
 if _,ok:=VerifyPrivateRuntimeBinding(auth,pub,signed,spec,intent,id,nonce,now);!ok{t.Fatal("exact receipt denied")}
 for _,mut:=range []func(*PrivateRuntimeBinding){func(b *PrivateRuntimeBinding){b.RuntimeKeySHA256=Digest(auth)},func(b *PrivateRuntimeBinding){b.InstanceNonceSHA256=strings.Repeat("e",64)},func(b *PrivateRuntimeBinding){b.RuntimeCertSHA256=b.AuthorityCertSHA256},func(b *PrivateRuntimeBinding){b.IntentSHA256=strings.Repeat("f",64)},func(b *PrivateRuntimeBinding){b.ExpiresUnix=now.Unix()},func(b *PrivateRuntimeBinding){b.IssuedUnix=now.Unix()+1}}{bad:=b;mut(&bad);s,_:=Sign(PrivateRuntimeBindingDomain,authority,bad);if _,ok:=VerifyPrivateRuntimeBinding(auth,pub,s,spec,intent,id,nonce,now);ok{t.Fatal("invalid receipt accepted")}}
 if _,ok:=VerifyPrivateRuntimeBinding(auth,pub,signed,spec,intent,id,nonce,now.Add(time.Second*30));ok{t.Fatal("expired accepted")}
 request:=StatusRequest{Permit:id,InstanceNonceSHA256:nonce};forged,_:=Sign(StatusRequestDomain,authority,request)
 if got,n,ok:=PrivateBindingSelector(forged,true);!ok||got!=id||n!=nonce{t.Fatal("bounded selector failed")}
 var out StatusRequest;if VerifyCanonical(StatusRequestDomain,pub,forged,&out){t.Fatal("selector promoted forged signature")}
 forged.Payload=append(forged.Payload,' ');if _,_,ok:=PrivateBindingSelector(forged,true);ok{t.Fatal("noncanonical selector accepted")}
}
