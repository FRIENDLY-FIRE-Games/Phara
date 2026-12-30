package messenger

// Explicit ordinary direct audio mode, separate from supervised/strict canary
// and tagged historical AV. Users join their existing authorized voice rooms;
// short per-session tokens and heartbeat/ACL revocation stay authoritative.
import (
 "bytes"
 "context"
 "encoding/json"
 "io"
 "net"
 "net/http"
 "net/netip"
 "net/url"
 "strings"
 "sync/atomic"
 "time"
 "phara/internal/platform"
)

const regularVoiceRooms=2
const regularVoiceParticipants=8
const regularVoiceMediaPolicy="direct-audio-only"
type voiceRegularAudioGate struct{closed atomic.Bool}
func (v *VoiceController) regularAudioOnly()bool{return v!=nil&&v.regular!=nil}
func (s Server) voiceSocialDisabled()bool{return s.Voice!=nil&&(s.Voice.canary!=nil||s.Voice.regular!=nil)}
func newVoiceRegularAudioController(scope,key string,secret []byte,authorize VoiceAuthorization,transport VoiceRoomTransport)(*VoiceController,error){v,e:=NewVoiceController(scope,key,secret,authorize,transport,regularVoiceRooms,regularVoiceParticipants);if e!=nil{return nil,e};v.regular=&voiceRegularAudioGate{};return v,nil}

// Private operator-installed SFU IP only. No DNS resolution, env proxy,
// arbitrary origin or redirect. The same endpoint feeds existing same-origin
// signalling reverse proxy; no public 7880 or RoomService exposure.
func newRegularDirectLiveKit(ip,key string,secret []byte)(*LiveKitVoice,error){
 a,e:=netip.ParseAddr(ip);if e!=nil||!a.Is4()||!a.IsPrivate()||a.String()!=ip||len(key)<8||len(key)>128||strings.ContainsAny(key," \r\n\t")||len(secret)<32||len(secret)>256{return nil,errVoiceUnavailable};for _,b:=range append([]byte(key),secret...){if b<0x21||b>0x7e{return nil,errVoiceUnavailable}}
 l,e:=NewLiveKitVoice("http://livekit:7880",key,secret);if e!=nil{return nil,e};addr:=net.JoinHostPort(ip,"7880");l.endpoint=&url.URL{Scheme:"http",Host:addr};tr:=&http.Transport{Proxy:nil,DisableKeepAlives:true,DialContext:func(ctx context.Context,network,destination string)(net.Conn,error){if network!="tcp"||destination!=addr{return nil,errVoiceUnavailable};c,e:=(&net.Dialer{Timeout:time.Second}).DialContext(ctx,"tcp4",addr);if e!=nil{return nil,errVoiceUnavailable};if c.RemoteAddr().String()!=addr{c.Close();return nil,errVoiceUnavailable};return c,nil}};l.client=&http.Client{Transport:tr,Timeout:2*time.Second,CheckRedirect:func(*http.Request,[]*http.Request)error{return errVoiceUnavailable}};return l,nil
}

// This is an actual authenticated local control-path health check, not a
// WAN/public-ICE test or a claim that external media is reachable. Startup
// requires an empty dedicated SFU to prevent orphaned previous participant
// state from surviving a Messenger restart. No unknown rooms are deleted.
func (l *LiveKitVoice) regularRoomList(ctx context.Context)([]byte,error){
 token,e:=offStageRoomListToken(l.key,l.secret,l.now());if e!=nil{return nil,e};u:=*l.endpoint;u.Path="/twirp/livekit.RoomService/ListRooms";req,e:=http.NewRequestWithContext(ctx,"POST",u.String(),bytes.NewReader([]byte("{}")));if e!=nil{return nil,errVoiceUnavailable};req.Header.Set("Authorization","Bearer "+token);req.Header.Set("Content-Type","application/json");res,e:=l.client.Do(req);if e!=nil{return nil,errVoiceUnavailable};defer res.Body.Close();raw,e:=io.ReadAll(io.LimitReader(res.Body,65537));if e!=nil||res.StatusCode!=200||len(raw)>65536||ctx.Err()!=nil{return nil,errVoiceUnavailable};return raw,nil
}
func regularRoomsBounded(raw []byte)bool{
 d:=json.NewDecoder(bytes.NewReader(raw));first,e:=d.Token();if e!=nil||first!=json.Delim('{'){return false};seen:=false
 for d.More(){key,e:=d.Token();if e!=nil||key!="rooms"||seen{return false};seen=true;var rooms []struct{Name string `json:"name"`};if e=d.Decode(&rooms);e!=nil||rooms==nil||len(rooms)>24{return false};names:=map[string]bool{};for _,r:=range rooms{if len(r.Name)!=38||!strings.HasPrefix(r.Name,"phara-")||!validVoiceClientID(strings.TrimPrefix(r.Name,"phara-"))||names[r.Name]{return false};names[r.Name]=true}}
 end,e:=d.Token();if e!=nil||end!=json.Delim('}'){return false};_,e=d.Token();return e==io.EOF
}
func (v *VoiceController) runRegularVoiceHealth(ctx context.Context,l *LiveKitVoice){
 ticker:=time.NewTicker(5*time.Second);defer ticker.Stop();for{select{case <-ctx.Done():return;case <-ticker.C:
  work,cancel:=context.WithTimeout(ctx,2*time.Second);raw,e:=l.regularRoomList(work);timedOut:=work.Err()!=nil;cancel();if e!=nil||timedOut||!regularRoomsBounded(raw){v.regular.closed.Store(true);v.closeAll();return}
 }}
}

func(s *Server) StartVoiceRegularDirect(ctx context.Context,sfuIPv4,key string,secret []byte)error{
 if s==nil||s.Voice!=nil||s.VoiceMedia!=nil||ctx.Err()!=nil||!platform.ValidID(s.Store.Scope)||s.Store.DB==nil||s.Identity==nil{return errVoiceUnavailable};origin,e:=url.Parse(s.PublicOrigin);if e!=nil||origin.Scheme!="https"||origin.Host==""||origin.User!=nil||origin.RawQuery!=""||origin.Fragment!=""||origin.Path!=""{return errVoiceUnavailable}
 l,e:=newRegularDirectLiveKit(sfuIPv4,key,secret);if e!=nil{return e};work,cancel:=context.WithTimeout(ctx,2*time.Second);defer cancel();raw,e:=l.regularRoomList(work);if e!=nil||work.Err()!=nil||!offStageEmptyRooms(raw){clear(l.secret);return errVoiceUnavailable};v,e:=newVoiceRegularAudioController(s.Store.Scope,key,secret,s.AuthorizeVoice,l);if e!=nil{clear(l.secret);return e};v.SetModerationStore(s.Store);if ctx.Err()!=nil{return errVoiceUnavailable};s.Voice=v;s.VoiceMedia=l;go v.Run(ctx);go v.runRegularVoiceHealth(ctx,l);return nil
}
