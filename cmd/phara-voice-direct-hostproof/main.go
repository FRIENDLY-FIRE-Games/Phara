//go:build linux

// Explicit operator-only host diagnostic. Never built/invoked by normal
// deployment. It does not create containers, firewall rules, keys or ports.
package main

import (
 "bytes"
 "context"
 "crypto/ed25519"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "net/netip"
 "os"
 "os/exec"
 "path/filepath"
 "regexp"
 "strings"
 "syscall"
 "time"
 "phara/internal/messenger"
 "phara/internal/voicepermitreview"
)

const install="/etc/phara/voice-supervised-direct"
const livekitRef="livekit/livekit-server:v1.14.1@sha256:d5156d09b1053fd51a11d4cb568031185813044ea6a93a19363705fa270b1b3c"
const index="sha256:d5156d09b1053fd51a11d4cb568031185813044ea6a93a19363705fa270b1b3c"
const child="sha256:c706987d9ce8f8259cf715c26d1ae079e9b381546a1fb3b012d363bd44ec0e8f"
var refused=errors.New("direct voice host proof refused")
var hex64=regexp.MustCompile(`^[a-f0-9]{64}$`)
var projectName=regexp.MustCompile(`^phara-voice-direct-[a-f0-9]{16}$`)
type runtime struct{ContainerID,MessengerID,Project,HostIP,ControlIP,MediaIP string}
type config struct{Runtime runtime;Intent voicepermitreview.Intent;Maintenance voicepermitreview.DirectMaintenance;HostPublicSHA256 string}
func privateIP(s string)bool{a,e:=netip.ParseAddr(s);return e==nil&&a.Is4()&&a.IsPrivate()&&a.String()==s}
func rendered(r runtime,public string)[]byte{return []byte(fmt.Sprintf("port: 7880\nbind_addresses: [\"%s\"]\nkey_file: /run/phara-voice/keys.yaml\nrtc:\n  tcp_port: 7881\n  udp_port: 7882\n  use_external_ip: false\n  advertise_internal_ip: false\n  node_ip: \"%s\"\n  ips:\n    includes: [\"%s/32\"]\n  turn_servers: []\nroom:\n  auto_create: false\n  max_participants: 2\n  empty_timeout: 60\n  departure_timeout: 15\nturn:\n  enabled: false\nlogging:\n  level: warn\n",r.ControlIP,public,r.MediaIP))}
func runtimeHash(r runtime,render []byte)string{b,_:=json.Marshal(struct{Runtime runtime;Image,Manifest,ConfigSHA256 string}{r,index,child,voicepermitreview.Digest(render)});return voicepermitreview.Digest(append([]byte("phara.voice-supervised-direct.host-runtime.v1\x00"),b...))}
func read(root *os.Root,name string,uid uint32,mode os.FileMode,limit int64)([]byte,error){i,e:=root.Lstat(name);if e!=nil||!i.Mode().IsRegular()||i.Mode().Perm()!=mode||i.Size()<1||i.Size()>limit{return nil,refused};st,ok:=i.Sys().(*syscall.Stat_t);if !ok||st.Uid!=uid||st.Nlink!=1{return nil,refused};f,e:=root.Open(name);if e!=nil{return nil,refused};defer f.Close();fi,e:=f.Stat();if e!=nil||!os.SameFile(i,fi)||fi.Mode()!=i.Mode()||fi.Size()!=i.Size(){return nil,refused};b,e:=io.ReadAll(io.LimitReader(f,limit+1));if e!=nil||int64(len(b))!=i.Size(){return nil,refused};return b,nil}
func inspect(ctx context.Context,kind,id string)([]byte,error){if kind!="container"&&kind!="network"{return nil,refused};path,e:=filepath.EvalSymlinks("/usr/bin/docker");if e!=nil||path!="/usr/bin/docker"{return nil,refused};i,e:=os.Stat(path);if e!=nil||!i.Mode().IsRegular()||i.Mode().Perm()&0022!=0{return nil,refused};st,ok:=i.Sys().(*syscall.Stat_t);if !ok||st.Uid!=0{return nil,refused};c:=exec.CommandContext(ctx,path,"--host","unix:///var/run/docker.sock",kind,"inspect",id);c.Env=[]string{"PATH=/usr/bin:/bin","HOME=/nonexistent","DOCKER_CONFIG=/nonexistent"};var b bytes.Buffer;c.Stdout=&b;if e=c.Run();e!=nil||ctx.Err()!=nil||b.Len()>131072{return nil,refused};return b.Bytes(),nil}
type port struct{HostIP,HostPort string}
type descriptor struct{Digest,MediaType string;Platform struct{OS,Architecture,Variant string}}
type inspected struct{
 ID,Image,Platform string;ImageManifestDescriptor descriptor
 State struct{Running,Restarting,Dead bool;Pid int}
 Config struct{Image,User string;Cmd,Env []string;Labels map[string]string}
 HostConfig struct{ReadonlyRootfs,Privileged,PublishAllPorts bool;CapDrop,CapAdd,SecurityOpt []string;NetworkMode,PidMode,IpcMode string;Memory,NanoCpus int64;PortBindings map[string][]port;Devices,DeviceRequests,VolumesFrom,Binds []json.RawMessage;RestartPolicy struct{Name string}}
 Mounts []struct{Type,Source,Destination string;RW bool}
 NetworkSettings struct{Networks map[string]struct{IPAddress string};Ports map[string][]port}
}
func one(a,b []string)bool{return len(a)==len(b)&&strings.Join(a,"\x00")==strings.Join(b,"\x00")}
func bindings(x map[string][]port,ip string,allowEmpty bool)bool{for k,v:=range x{if allowEmpty&&len(v)==0{continue};if k!="7881/tcp"&&k!="7882/udp"{return false};if len(v)!=1||v[0].HostIP!=ip||v[0].HostPort!=strings.Split(k,"/")[0]{return false}};return len(x["7881/tcp"])==1&&len(x["7882/udp"])==1}
func validateInspect(raw []byte,r runtime)bool{var all []inspected;if json.Unmarshal(raw,&all)!=nil||len(all)!=1{return false};x:=all[0];d:=x.ImageManifestDescriptor;h:=x.HostConfig;c:=x.Config;if x.ID!=r.ContainerID||x.Image!=index||x.Platform!="linux"||d.Digest!=child||(d.MediaType!="application/vnd.oci.image.manifest.v1+json"&&d.MediaType!="application/vnd.docker.distribution.manifest.v2+json")||d.Platform.OS!="linux"||d.Platform.Architecture!="amd64"||(d.Platform.Variant!=""&&d.Platform.Variant!="v1")||!x.State.Running||x.State.Restarting||x.State.Dead||x.State.Pid<=0||c.Image!=livekitRef||c.User!="10001:10001"||!one(c.Cmd,[]string{"--config","/run/phara-voice/livekit.yaml"})||c.Labels["com.docker.compose.project"]!=r.Project||c.Labels["com.docker.compose.service"]!="livekit"{return false};for _,v:=range c.Env{if strings.HasPrefix(v,"LIVEKIT_"){return false}}
 if !h.ReadonlyRootfs||h.Privileged||h.PublishAllPorts||!one(h.CapDrop,[]string{"ALL"})||!one(h.SecurityOpt,[]string{"no-new-privileges:true"})||len(h.CapAdd)+len(h.Devices)+len(h.DeviceRequests)+len(h.VolumesFrom)+len(h.Binds)!=0||h.NetworkMode=="host"||h.PidMode=="host"||h.IpcMode=="host"||h.Memory!=512*1024*1024||h.NanoCpus!=2_000_000_000||h.RestartPolicy.Name!="no"||!bindings(h.PortBindings,r.HostIP,false)||!bindings(x.NetworkSettings.Ports,r.HostIP,true){return false}
 if len(x.Mounts)!=2{return false};seen:=map[string]bool{};for _,m:=range x.Mounts{if m.Type!="bind"||m.RW||seen[m.Destination]||(m.Destination!="/run/phara-voice/livekit.yaml"&&m.Destination!="/run/phara-voice/keys.yaml")||m.Source!=install+"/"+filepath.Base(m.Destination){return false};seen[m.Destination]=true}
 n:=x.NetworkSettings.Networks;return len(n)==2&&n[r.Project+"_control"].IPAddress==r.ControlIP&&n[r.Project+"_media"].IPAddress==r.MediaIP
}
func networkIdentity(ctx context.Context,r runtime)bool{
 for _,role:=range []string{"control","media"}{raw,e:=inspect(ctx,"network",r.Project+"_"+role);if e!=nil{return false};var all []struct{Name,Driver string;Internal,EnableIPv6 bool;Labels,Options map[string]string;IPAM struct{Config []struct{Subnet,Gateway string}};Containers map[string]struct{IPv4Address string}};if json.Unmarshal(raw,&all)!=nil||len(all)!=1{return false};n:=all[0];ip:=r.ControlIP;if role=="media"{ip=r.MediaIP};a,e:=netip.ParseAddr(ip);if e!=nil||n.Name!=r.Project+"_"+role||n.Driver!="bridge"||n.Internal!=(role=="control")||n.EnableIPv6||n.Labels["com.docker.compose.project"]!=r.Project||n.Labels["com.docker.compose.network"]!=role||len(n.IPAM.Config)!=1||n.IPAM.Config[0].Subnet!=netip.PrefixFrom(a,29).Masked().String()||n.Containers[r.ContainerID].IPv4Address!=ip+"/29"{return false};if role=="control"{if len(n.Containers)<1||len(n.Containers)>2||(len(n.Containers)==2&&n.Containers[r.MessengerID].IPv4Address==""){return false}}else{if len(n.Containers)!=1{return false};for k,v:=range n.Options{if (k=="com.docker.network.bridge.gateway_mode_ipv4"&&v!="nat")||k=="com.docker.network.bridge.trusted_host_interfaces"{return false}}}}
 return true
}
func run(ctx context.Context)error{
 if len(os.Args)!=1||os.Geteuid()!=0{return refused};path,e:=filepath.EvalSymlinks(install);if e!=nil||path!=install{return refused};dir,e:=os.Lstat(path);if e!=nil||!dir.IsDir()||dir.Mode().Perm()!=0700{return refused};st,ok:=dir.Sys().(*syscall.Stat_t);if !ok||st.Uid!=0{return refused};root,e:=os.OpenRoot(path);if e!=nil{return refused};defer root.Close()
 raw,e:=read(root,"host.json",0,0400,8192);if e!=nil{return refused};var c config;if json.Unmarshal(raw,&c)!=nil{return refused};canonical,e:=json.Marshal(c);if e!=nil||!bytes.Equal(raw,canonical){return refused};r:=c.Runtime;m:=c.Maintenance;if !hex64.MatchString(r.ContainerID)||!hex64.MatchString(r.MessengerID)||r.ContainerID==r.MessengerID||!projectName.MatchString(r.Project)||!privateIP(r.HostIP)||!privateIP(r.ControlIP)||!privateIP(r.MediaIP)||r.HostIP==r.ControlIP||r.HostIP==r.MediaIP||r.ControlIP==r.MediaIP||!voicepermitreview.DirectMaintenanceMatches(m,c.Intent){return refused}
 render:=rendered(r,m.AdvertisedIPv4);actual,e:=read(root,"livekit.yaml",0,0444,8192);if e!=nil||!bytes.Equal(actual,render)||runtimeHash(r,render)!=m.RuntimeSHA256{return refused};seal,e:=read(root,"host.key",0,0400,ed25519.PrivateKeySize);if e!=nil||len(seal)!=ed25519.PrivateKeySize{return refused};defer clear(seal);key:=ed25519.PrivateKey(seal);if voicepermitreview.Digest(key.Public().(ed25519.PublicKey))!=c.HostPublicSHA256{return refused}
 sfuKey,e:=read(root,"sfu.key",0,0400,128);if e!=nil||len(sfuKey)<8{return refused};defer clear(sfuKey);secret,e:=read(root,"sfu.secret",0,0400,256);if e!=nil||len(secret)<32{return refused};defer clear(secret);for _,v:=range append(append([]byte(nil),sfuKey...),secret...){if !(v>='a'&&v<='z'||v>='A'&&v<='Z'||v>='0'&&v<='9'||v=='-'||v=='_'){return refused}};keys,e:=read(root,"keys.yaml",10001,0400,8192);if e!=nil||!bytes.Equal(keys,[]byte(string(sfuKey)+": "+string(secret)+"\n")){return refused};defer clear(keys)
 work,cancel:=context.WithTimeout(ctx,4*time.Second);defer cancel();before,e:=inspect(work,"container",r.ContainerID);if e!=nil||!validateInspect(before,r)||!networkIdentity(work,r){return refused};if e=messenger.ProbeDirectVoiceControl(work,r.ControlIP,string(sfuKey),secret);e!=nil{return refused};after,e:=inspect(work,"container",r.ContainerID);if e!=nil||!validateInspect(after,r)||!bytes.Equal(before,after)||!networkIdentity(work,r)||work.Err()!=nil{return refused};now:=time.Now().UTC().Unix();if now>=m.EndUnix{return refused};out,ok:=voicepermitreview.Sign(voicepermitreview.DirectHostReceiptDomain,key,voicepermitreview.DirectHostReceipt{Policy:voicepermitreview.SupervisedDirectPolicy,ManifestSHA256:c.Intent.ManifestSHA256,MaintenanceSHA256:c.Intent.MaintenanceSHA256,RecoverySHA256:m.RecoverySHA256,SchemaSHA256:m.SchemaSHA256,RuntimeSHA256:m.RuntimeSHA256,SourceSHA256:c.HostPublicSHA256,AdvertisedIPv4:m.AdvertisedIPv4,IdentityVerified:true,RevocationHealthy:true,MeasuredUnix:now});if !ok{return refused};raw,e=json.Marshal(out);if e!=nil{return refused};_,e=os.Stdout.Write(raw);return e
}
func main(){if e:=run(context.Background());e!=nil{fmt.Fprintln(os.Stderr,"direct voice host proof unavailable");os.Exit(1)}}
