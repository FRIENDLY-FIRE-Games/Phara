package voicepermitreview

import (
 "bytes"
 "context"
 "crypto/ed25519"
 "crypto/tls"
 "crypto/x509"
 "net/http"
 "net/http/httptest"
 "net/url"
 "strconv"
 "strings"
 "sync/atomic"
 "testing"
 "time"
)

func supervisedFixture(t *testing.T)(SupervisedChallenge,SupervisedDeviceEvidence,Signed,ed25519.PrivateKey,ed25519.PrivateKey,time.Time){
 t.Helper();now:=time.Unix(1_800_000_000,0).UTC();authority:=ed25519.NewKeyFromSeed(bytes.Repeat([]byte{91},32));device:=ed25519.NewKeyFromSeed(bytes.Repeat([]byte{92},32));pub:=device.Public().(ed25519.PublicKey)
 c:=SupervisedChallenge{Permit:"11111111-1111-4111-8111-111111111111",Scope:"22222222-2222-4222-8222-222222222222",IntentSHA256:strings.Repeat("a",64),ManifestSHA256:strings.Repeat("b",64),InstanceNonceSHA256:strings.Repeat("c",64),ChallengeNonce:strings.Repeat("d",64),DeviceKeySHA256:Digest(pub),ExpectedIPv4:"8.8.8.8",SiteName:SupervisedSiteName,TURNName:SupervisedTURNName,SiteCertSHA256:strings.Repeat("e",64),TURNCertSHA256:strings.Repeat("f",64),ListenerManifestSHA256:strings.Repeat("1",64),IssuedUnix:now.Add(-time.Second).Unix(),ExpiresUnix:now.Add(30*time.Second).Unix()}
 challenge,ok:=Sign(SupervisedChallengeDomain,authority,c);if !ok{t.Fatal("fixture challenge")}
 dns:=func(name string)DeviceDNSDiagnostic{return DeviceDNSDiagnostic{Name:name,CanonicalName:c.SiteName,Addresses:[]string{c.ExpectedIPv4},SampleUnix:now.Unix()}}
 tlsReceipt:=func(name,cert string,ready bool)DeviceTLSDiagnostic{return DeviceTLSDiagnostic{Name:name,RemoteIPv4:c.ExpectedIPv4,Port:443,LeafSHA256:cert,ChainVerified:true,Ready:ready,SampleUnix:now.Unix()}}
 e:=SupervisedDeviceEvidence{ChallengeSHA256:Digest(challenge.Payload),Permit:c.Permit,Scope:c.Scope,InstanceNonceSHA256:c.InstanceNonceSHA256,ChallengeNonce:c.ChallengeNonce,DeviceKeySHA256:c.DeviceKeySHA256,DNSKind:"device-system-resolver",SiteDNS:dns(c.SiteName),TURNDNS:dns(c.TURNName),SiteTLS:tlsReceipt(c.SiteName,c.SiteCertSHA256,true),TURNTLS:tlsReceipt(c.TURNName,c.TURNCertSHA256,false),FinishedUnix:now.Unix()}
 return c,e,challenge,authority,device,now
}

func TestSupervisedDeviceReviewExactDiagnosticOnly(t *testing.T){
 c,e,challenge,authority,device,now:=supervisedFixture(t);authPub:=authority.Public().(ed25519.PublicKey);devicePub:=device.Public().(ed25519.PublicKey)
 signed,ok:=Sign(SupervisedDeviceDomain,device,e);if !ok{t.Fatal("sign fixture")};got,cc,ok:=VerifySupervisedDeviceEvidence(authPub,devicePub,signed,challenge,now);if !ok||cc!=c||got.ChallengeSHA256!=e.ChallengeSHA256{t.Fatal("valid exact diagnostic rejected")}
 // The device evidence cannot be interpreted as the existing signed observer.
 var o Observation;if VerifyCanonical(ObserverDomain,devicePub,signed,&o){t.Fatal("device diagnostic promoted to WAN observation")}
 for _,tc:=range []struct{name string;change func(*SupervisedDeviceEvidence)}{
  {"wrong-challenge",func(e *SupervisedDeviceEvidence){e.ChallengeSHA256=strings.Repeat("2",64)}},{"wrong-permit",func(e *SupervisedDeviceEvidence){e.Permit=c.Scope}},{"wrong-scope",func(e *SupervisedDeviceEvidence){e.Scope=c.Permit}},{"wrong-instance",func(e *SupervisedDeviceEvidence){e.InstanceNonceSHA256=strings.Repeat("2",64)}},{"wrong-nonce",func(e *SupervisedDeviceEvidence){e.ChallengeNonce=strings.Repeat("2",64)}},{"wrong-device",func(e *SupervisedDeviceEvidence){e.DeviceKeySHA256=strings.Repeat("2",64)}},{"claimed-independent-DNS",func(e *SupervisedDeviceEvidence){e.DNSKind="independently-authenticated"}},{"wrong-DNS-ip",func(e *SupervisedDeviceEvidence){e.SiteDNS.Addresses=[]string{"1.1.1.1"}}},{"AAAA",func(e *SupervisedDeviceEvidence){e.TURNDNS.Addresses=append(e.TURNDNS.Addresses,"::1")}},{"wrong-cname",func(e *SupervisedDeviceEvidence){e.TURNDNS.CanonicalName=c.TURNName}},{"wrong-listener-IP",func(e *SupervisedDeviceEvidence){e.SiteTLS.RemoteIPv4="1.1.1.1"}},{"wrong-TURN-cert",func(e *SupervisedDeviceEvidence){e.TURNTLS.LeafSHA256=c.SiteCertSHA256}},{"wrong-port",func(e *SupervisedDeviceEvidence){e.TURNTLS.Port=5349}},{"bad-chain",func(e *SupervisedDeviceEvidence){e.TURNTLS.ChainVerified=false}},{"app-unready",func(e *SupervisedDeviceEvidence){e.SiteTLS.Ready=false}},{"TURN-http-fallback",func(e *SupervisedDeviceEvidence){e.TURNTLS.Ready=true}},{"stale-DNS",func(e *SupervisedDeviceEvidence){e.SiteDNS.SampleUnix=c.IssuedUnix-1}},{"future-TLS",func(e *SupervisedDeviceEvidence){e.TURNTLS.SampleUnix=now.Add(time.Second).Unix()}},
 }{t.Run(tc.name,func(t *testing.T){x:=e;tc.change(&x);bad,_:=Sign(SupervisedDeviceDomain,device,x);if _,_,ok:=VerifySupervisedDeviceEvidence(authPub,devicePub,bad,challenge,now);ok{t.Fatal("bad diagnostic accepted")}})}
 if _,_,ok:=VerifySupervisedDeviceEvidence(authPub,devicePub,signed,challenge,time.Unix(c.ExpiresUnix,0));ok{t.Fatal("expired challenge accepted")}
 if _,_,ok:=VerifySupervisedDeviceEvidence(devicePub,devicePub,signed,challenge,now);ok{t.Fatal("same authority/device key accepted")}
 for _,tc:=range []struct{name string;change func(*SupervisedChallenge)}{
  {"private-IP",func(c *SupervisedChallenge){c.ExpectedIPv4="10.23.45.67"}},{"CGNAT-IP",func(c *SupervisedChallenge){c.ExpectedIPv4="100.64.1.1"}},{"arbitrary-site",func(c *SupervisedChallenge){c.SiteName="example.test"}},{"wrong-turn",func(c *SupervisedChallenge){c.TURNName=c.SiteName}},{"same-certificate",func(c *SupervisedChallenge){c.TURNCertSHA256=c.SiteCertSHA256}},{"missing-listener-manifest",func(c *SupervisedChallenge){c.ListenerManifestSHA256=""}},{"long-window",func(c *SupervisedChallenge){c.ExpiresUnix=c.IssuedUnix+61}},
 }{t.Run(tc.name,func(t *testing.T){x:=c;tc.change(&x);bad,_:=Sign(SupervisedChallengeDomain,authority,x);if _,ok:=VerifySupervisedChallenge(authPub,devicePub,bad,now);ok{t.Fatal("bad target accepted")}})}
}

func TestSupervisedDeviceReviewActualLocalTLSMeasurement(t *testing.T){
 var requests atomic.Int64
 server:=httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){requests.Add(1);if r.Method!="GET"||r.URL.Path!="/readyz"{t.Error("unexpected probe request");w.WriteHeader(400);return};_,_=w.Write([]byte("ready\n"))}));server.TLS=&tls.Config{MinVersion:tls.VersionTLS12};server.StartTLS();defer server.Close()
 u,e:=url.Parse(server.URL);if e!=nil||u.Hostname()!="127.0.0.1"{t.Fatal("not synthetic loopback")};port,e:=strconv.Atoi(u.Port());if e!=nil{t.Fatal(e)};roots:=x509.NewCertPool();roots.AddCert(server.Certificate());hash:=Digest(server.Certificate().Raw)
 ctx,cancel:=context.WithTimeout(t.Context(),5*time.Second);defer cancel()
 app,e:=measureDeviceTLS(ctx,"127.0.0.1","127.0.0.1",hash,port,roots,true);if e!=nil||!app.ChainVerified||!app.Ready||app.RemoteIPv4!="127.0.0.1"||app.LeafSHA256!=hash||requests.Load()!=1{t.Fatal("actual pinned TLS readiness diagnostic failed",e)}
 turn,e:=measureDeviceTLS(ctx,"127.0.0.1","127.0.0.1",hash,port,roots,false);if e!=nil||!turn.ChainVerified||turn.Ready||requests.Load()!=1{t.Fatal("TLS-only diagnostic sent HTTP or failed",e)}
 if _,e:=measureDeviceTLS(ctx,"127.0.0.1","127.0.0.1",strings.Repeat("a",64),port,roots,true);e==nil{t.Fatal("wrong leaf certificate accepted")}
 if _,e:=measureDeviceTLS(ctx,"127.0.0.1","invalid.example.test",hash,port,roots,true);e==nil{t.Fatal("wrong TLS hostname accepted")}
 // Neither actual local probe is accepted as public challenge evidence.
 if PublicIPv4(app.RemoteIPv4){t.Fatal("synthetic loopback promoted to public WAN")}
}
