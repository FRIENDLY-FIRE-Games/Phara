//go:build phara_voice_legacy_media_fixture

package main

// Historical hosted synthetic media fixture ONLY, built as a separate test
// executable and mounted into the exact disposable project. Never included in
// the normal release binary. The actual canary branch cannot fall back here.
import (
 "context"
 "encoding/hex"
 "os"
 "strings"
 "phara/internal/messenger"
)
func startLegacySyntheticVoice(ctx context.Context,s *messenger.Server,getenv func(string)string)bool{
 if getenv("PHARA_MEDIA_LEGACY_SYNTHETIC")!="1"||getenv("PHARA_BASE_URL")!="http://127.0.0.1:19081"||getenv("PHARA_VOICE_SFU_ORIGIN")!="http://livekit:7880"||os.Getuid()!=10001||os.Getgid()!=10001{return false}
 status,e:=os.ReadFile("/proc/self/status");if e!=nil||!strings.Contains(string(status),"NoNewPrivs:\t1"){return false};for _,cap:=range []string{"CapInh","CapPrm","CapEff","CapBnd","CapAmb"}{if !strings.Contains(string(status),cap+":\t0000000000000000"){return false}}
 routes,e:=os.ReadFile("/proc/net/route");if e!=nil{return false};for _,line:=range strings.Split(string(routes),"\n")[1:]{fields:=strings.Fields(line);if len(fields)>1&&fields[1]=="00000000"{return false}}
 routes6,e:=os.ReadFile("/proc/net/ipv6_route");if e!=nil{return false};for _,line:=range strings.Split(string(routes6),"\n"){f:=strings.Fields(line);if len(f)==0{continue};if len(f)!=10||(f[0]==strings.Repeat("0",32)&&f[1]=="00"&&f[8]!="00200200"&&f[8]!="00200201"){return false}}
 key:=getenv("PHARA_VOICE_SFU_KEY");secret:=getenv("PHARA_VOICE_SFU_SECRET");if !strings.HasPrefix(key,"fixture")||len(key)!=31||len(secret)!=64{return false};if _,e=hex.DecodeString(strings.TrimPrefix(key,"fixture"));e!=nil{return false};if _,e=hex.DecodeString(secret);e!=nil{return false}
 media,e:=messenger.NewLiveKitVoice("http://livekit:7880",key,[]byte(secret));if e!=nil{return false}
 // This is the old synthetic eight-peer/AV matrix, not a live canary.
 controller,e:=messenger.NewVoiceController(s.Store.Scope,key,[]byte(secret),s.AuthorizeVoice,media,2,8);if e!=nil{return false};controller.SetModerationStore(s.Store);s.Voice=controller;s.VoiceMedia=media;go controller.Run(ctx);return true
}
