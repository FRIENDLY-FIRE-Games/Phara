package messenger

import (
 "context"
 "crypto/rand"
 "encoding/hex"
 "net"
 "net/http"
 "net/netip"
 "time"
)

// Host-only control-path probe: fixed review-private IP, no DNS/redirect,
// no user room, no media/user grant. A random nonexistent room/participant
// checks authenticated ListParticipants and RemoveParticipant reachability.
// This does not claim that actual user removal occurred; that is independently
// enforced by the tested watchdog/controller at runtime.
func ProbeDirectVoiceControl(ctx context.Context,ip,key string,secret []byte)error{
 a,e:=netip.ParseAddr(ip);if e!=nil||!a.Is4()||!a.IsPrivate()||a.String()!=ip{return errVoiceUnavailable};voice,e:=NewLiveKitVoice("http://livekit:7880",key,secret);if e!=nil{return e};defer clear(voice.secret)
 tr:=&http.Transport{Proxy:nil,DisableKeepAlives:true,DialContext:func(ctx context.Context,network,addr string)(net.Conn,error){if network!="tcp"||addr!="livekit:7880"{return nil,errVoiceUnavailable};return (&net.Dialer{Timeout:time.Second}).DialContext(ctx,"tcp4",net.JoinHostPort(ip,"7880"))}};defer tr.CloseIdleConnections();voice.client=&http.Client{Transport:tr,Timeout:1500*time.Millisecond,CheckRedirect:func(*http.Request,[]*http.Request)error{return errVoiceUnavailable}}
 var roomBytes,participantBytes [16]byte;if _,e=rand.Read(roomBytes[:]);e!=nil{return errVoiceUnavailable};if _,e=rand.Read(participantBytes[:]);e!=nil{return errVoiceUnavailable};room:="phara-"+hex.EncodeToString(roomBytes[:]);participant:="p-"+hex.EncodeToString(participantBytes[:]);active,e:=voice.ActiveParticipants(ctx,room);if e!=nil||len(active)!=0{return errVoiceUnavailable};return voice.RemoveParticipant(ctx,room,participant)
}
