package main

import (
 "context"
 "crypto/x509"
 "encoding/json"
 "errors"
 "io"
 "net"
 "os"
 "path/filepath"
 "runtime"
 "strings"
 "phara/internal/messenger"
)
const offStageProbeDir="/run/phara-voice-offstage-probe"

func offStageNetworkOnly()bool{
 if runtime.GOOS!="linux"||os.Getuid()!=10001||os.Getgid()!=10001||os.Getenv("PHARA_VOICE_OFF_STAGE_PROBE")!="1"||os.Getenv("PHARA_VOICE_CANARY_REQUESTED")!=""||os.Getenv("PHARA_VOICE_ENABLED")!=""{return false}
 expected:=map[string]bool{"172.29.244.3/29":false,"172.29.244.20/29":false,"172.29.244.27/29":false};addrs,e:=net.InterfaceAddrs();if e!=nil{return false};for _,a:=range addrs{ip,_,e:=net.ParseCIDR(a.String());if e!=nil{return false};if ip.IsLoopback(){continue};if old,ok:=expected[a.String()];!ok||old{return false};expected[a.String()]=true};for _,ok:=range expected{if !ok{return false}}
 route,e:=os.ReadFile("/proc/net/route");if e!=nil{return false};routes:=map[string]bool{"00F41DAC":false,"10F41DAC":false,"18F41DAC":false};for _,line:=range strings.Split(strings.TrimSpace(string(route)),"\n")[1:]{fields:=strings.Fields(line);if len(fields)<8||fields[2]!="00000000"||fields[7]!="F8FFFFFF"{return false};if old,ok:=routes[fields[1]];!ok||old{return false};routes[fields[1]]=true};for _,ok:=range routes{if !ok{return false}};v6,e:=os.ReadFile("/proc/net/ipv6_route");if e!=nil{return false};for _,line:=range strings.Split(string(v6),"\n"){f:=strings.Fields(line);if len(f)==0{continue};if len(f)!=10||f[9]!="lo"||f[0]==strings.Repeat("0",32)&&f[1]=="00"&&f[8]!="00200200"&&f[8]!="00200201"{return false}};status,e:=os.ReadFile("/proc/self/status");if e!=nil{return false};caps:=0;nnp:=false;for _,line:=range strings.Split(string(status),"\n"){f:=strings.Fields(line);if len(f)!=2{continue};switch f[0]{case "CapInh:","CapPrm:","CapEff:","CapBnd:","CapAmb:":if f[1]!="0000000000000000"{return false};caps++;case "NoNewPrivs:":nnp=f[1]=="1"}};if caps!=5||!nnp{return false}
 return true
}
func runVoiceOffStageProbe(ctx context.Context)error{
 failed:=errors.New("isolated voice OFF-stage readiness unavailable")
 if !offStageNetworkOnly(){return failed}
 read:=func(name string,mode os.FileMode,limit int64)([]byte,bool){p:=filepath.Join(offStageProbeDir,name);info,e:=os.Lstat(p);if e!=nil||!info.Mode().IsRegular()||info.Mode().Perm()!=mode||info.Size()<=0||info.Size()>limit{return nil,false};f,e:=os.Open(p);if e!=nil{return nil,false};defer f.Close();actual,e:=f.Stat();if e!=nil||!os.SameFile(info,actual)||actual.Mode()!=info.Mode(){return nil,false};data,e:=io.ReadAll(io.LimitReader(f,limit+1));return data,e==nil&&int64(len(data))==info.Size()}
 ca,ok:=read("ca.pem",0444,8192);if !ok{return failed};roots:=x509.NewCertPool();if !roots.AppendCertsFromPEM(ca){return failed}
 site,ok:=read("site.sha256",0444,64);if !ok||len(site)!=64{return failed};turn,ok:=read("turn.sha256",0444,64);if !ok||len(turn)!=64{return failed}
 key,ok:=read("probe.key",0400,128);if !ok{return failed};defer clear(key);secret,ok:=read("probe.secret",0400,256);if !ok{return failed};defer clear(secret)
 r,e:=messenger.ProbeVoiceOffStage(ctx,messenger.VoiceOffStageProbeInputs{Roots:roots,SiteCertSHA256:string(site),TURNCertSHA256:string(turn),SFUKey:string(key),SFUSecret:secret});if e!=nil||r.AdmissionReady{return failed}
 return json.NewEncoder(os.Stdout).Encode(r)
}
