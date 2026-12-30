package messenger

// Explicit synthetic OFF-stage probe: fixed isolated bridge addresses, no
// user/session/token grant, no public address, no observer/admission receipt.
import (
 "bytes"
 "context"
 "crypto/hmac"
 "crypto/sha256"
 "crypto/tls"
 "crypto/x509"
 "encoding/base64"
 "encoding/json"
 "io"
 "net"
 "net/http"
 "time"
 "phara/internal/voicepermitreview"
)

type VoiceOffStageProbeInputs struct {
 Roots *x509.CertPool
 SiteCertSHA256,TURNCertSHA256 string
 SFUKey string
 SFUSecret []byte
}
type VoiceOffStageProbeResult struct {
 PrivateControlReadOnly,NoRooms,LocalICEListener,SiteTLS,SiteReadiness,TurnTLS bool
 // This is intentionally false: no real WAN, selected pair, observer or
 // actual revocation/participant removal is proved by this read-only probe.
 AdmissionReady bool
}

func offStageDial(ctx context.Context,local,remote string)(net.Conn,error){
 localIP:=net.ParseIP(local);if localIP==nil{return nil,errVoiceUnavailable};d:=net.Dialer{Timeout:time.Second,LocalAddr:&net.TCPAddr{IP:localIP}};c,e:=d.DialContext(ctx,"tcp4",remote);if e!=nil{return nil,errVoiceUnavailable}
 if c.RemoteAddr().String()!=remote||c.LocalAddr().(*net.TCPAddr).IP.String()!=local{c.Close();return nil,errVoiceUnavailable};return c,nil
}
func offStageTLS(ctx context.Context,roots *x509.CertPool,name,fingerprint string)(*tls.Conn,error){
 c,e:=offStageDial(ctx,"172.29.244.27","172.29.244.26:443");if e!=nil{return nil,e}
 t:=tls.Client(c,&tls.Config{RootCAs:roots.Clone(),ServerName:name,MinVersion:tls.VersionTLS12});if e=t.HandshakeContext(ctx);e!=nil{t.Close();return nil,errVoiceUnavailable};state:=t.ConnectionState()
 if len(state.VerifiedChains)==0||len(state.PeerCertificates)==0||voicepermitreview.Digest(state.PeerCertificates[0].Raw)!=fingerprint||state.PeerCertificates[0].VerifyHostname(name)!=nil{t.Close();return nil,errVoiceUnavailable};return t,nil
}
func offStageRoomListToken(key string,secret []byte,now time.Time)(string,error){
 if len(key)<8||len(secret)<32{return "",errVoiceUnavailable};claims:=map[string]any{"iss":key,"nbf":now.Add(-time.Second).Unix(),"exp":now.Add(15*time.Second).Unix(),"video":map[string]any{"roomList":true}}
 raw,e:=json.Marshal(claims);if e!=nil{return "",errVoiceUnavailable};part:=base64.RawURLEncoding.EncodeToString([]byte("{\"alg\":\"HS256\",\"typ\":\"JWT\"}"))+"."+base64.RawURLEncoding.EncodeToString(raw);mac:=hmac.New(sha256.New,secret);_,_=mac.Write([]byte(part));return part+"."+base64.RawURLEncoding.EncodeToString(mac.Sum(nil)),nil
}
func offStageEmptyRooms(raw []byte)bool{
 d:=json.NewDecoder(bytes.NewReader(raw));first,e:=d.Token();if e!=nil||first!=json.Delim('{'){return false};seen:=false
 for d.More(){key,e:=d.Token();if e!=nil||key!="rooms"||seen{return false};seen=true;var rooms []json.RawMessage;if e=d.Decode(&rooms);e!=nil||rooms==nil||len(rooms)!=0{return false}}
 end,e:=d.Token();if e!=nil||end!=json.Delim('}'){return false};_,e=d.Token();return e==io.EOF
}
func ProbeVoiceOffStage(ctx context.Context,in VoiceOffStageProbeInputs)(VoiceOffStageProbeResult,error){
 var zero VoiceOffStageProbeResult
 if ctx.Err()!=nil||in.Roots==nil||!voicepermitreview.ReviewHash(in.SiteCertSHA256)||!voicepermitreview.ReviewHash(in.TURNCertSHA256)||in.SiteCertSHA256==in.TURNCertSHA256||len(in.SFUKey)<8||len(in.SFUSecret)<32{return zero,errVoiceUnavailable}
 work,cancel:=context.WithTimeout(ctx,6*time.Second);defer cancel()
 // Exact actual control peer; ListRooms only under a short roomList grant.
 // No room creation, participant mutation, user token or public SFU API.
 tr:=&http.Transport{Proxy:nil,DisableKeepAlives:true,DialContext:func(ctx context.Context,n,a string)(net.Conn,error){if n!="tcp"||a!="livekit:7880"{return nil,errVoiceUnavailable};return offStageDial(ctx,"172.29.244.3","172.29.244.2:7880")}}
 defer tr.CloseIdleConnections();client:=&http.Client{Transport:tr,Timeout:2*time.Second,CheckRedirect:func(*http.Request,[]*http.Request)error{return errVoiceUnavailable}}
 token,e:=offStageRoomListToken(in.SFUKey,in.SFUSecret,time.Now().UTC());if e!=nil{return zero,e};req,e:=http.NewRequestWithContext(work,"POST","http://livekit:7880/twirp/livekit.RoomService/ListRooms",bytes.NewReader([]byte("{}")));if e!=nil{return zero,errVoiceUnavailable};req.Header.Set("Authorization","Bearer "+token);req.Header.Set("Content-Type","application/json")
 res,e:=client.Do(req);if e!=nil{return zero,errVoiceUnavailable};raw,e:=io.ReadAll(io.LimitReader(res.Body,4097));res.Body.Close();if e!=nil||res.StatusCode!=200||len(raw)>4096||!offStageEmptyRooms(raw){return zero,errVoiceUnavailable}
 // Actual private ICE TCP listener only. This is not ICE candidate/audio proof.
 ice,e:=offStageDial(work,"172.29.244.20","172.29.244.18:7881");if e!=nil{return zero,e};ice.Close()
 // Exact trusted site TLS via internal mux, synthetic stub only. It never
 // sends a bearer/cookie and never speaks HTTP to the TURN listener.
 siteTransport:=&http.Transport{Proxy:nil,DisableKeepAlives:true,DialTLSContext:func(ctx context.Context,n,a string)(net.Conn,error){if n!="tcp"||a!=voicepermitreview.SupervisedSiteName+":443"{return nil,errVoiceUnavailable};return offStageTLS(ctx,in.Roots,voicepermitreview.SupervisedSiteName,in.SiteCertSHA256)}}
 defer siteTransport.CloseIdleConnections();siteClient:=&http.Client{Transport:siteTransport,Timeout:2*time.Second,CheckRedirect:func(*http.Request,[]*http.Request)error{return errVoiceUnavailable}}
 request,e:=http.NewRequestWithContext(work,"GET","https://"+voicepermitreview.SupervisedSiteName+"/readyz",nil);if e!=nil{return zero,errVoiceUnavailable};page,e:=siteClient.Do(request);if e!=nil{return zero,errVoiceUnavailable};body,e:=io.ReadAll(io.LimitReader(page.Body,32));page.Body.Close();if e!=nil||page.StatusCode!=200||string(body)!="ready"{return zero,errVoiceUnavailable}
 turn,e:=offStageTLS(work,in.Roots,voicepermitreview.SupervisedTURNName,in.TURNCertSHA256);if e!=nil{return zero,e};turn.Close()
 if work.Err()!=nil{return zero,errVoiceUnavailable}
 return VoiceOffStageProbeResult{PrivateControlReadOnly:true,NoRooms:true,LocalICEListener:true,SiteTLS:true,SiteReadiness:true,TurnTLS:true,AdmissionReady:false},nil
}
