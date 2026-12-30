//go:build linux

package main
import("bytes";"context";"encoding/json";"io";"net/netip";"os";"syscall";"golang.org/x/sys/unix";"phara/internal/messenger")
const regularDirectInstallPath="/run/phara-voice-regular-direct/runtime"
// Exact root-owned read-only deployment mount. No browser/ENV key or SFU URL,
// no pilot signing material, and no broad legacy fallback.
func readInstalledRegularDirectProvider()regularDirectProvider{
 dir,e:=os.Lstat(regularDirectInstallPath);if e!=nil||!dir.IsDir()||dir.Mode().Perm()!=0555{return nil};st,ok:=dir.Sys().(*syscall.Stat_t);if !ok||st.Uid!=0{return nil};var fs unix.Statfs_t;if unix.Statfs(regularDirectInstallPath,&fs)!=nil||fs.Flags&unix.ST_RDONLY==0{return nil};root,e:=os.OpenRoot(regularDirectInstallPath);if e!=nil{return nil};defer root.Close()
 read:=func(name string,uid uint32,mode os.FileMode,limit int64)([]byte,bool){i,e:=root.Lstat(name);if e!=nil||!i.Mode().IsRegular()||i.Mode().Perm()!=mode||i.Size()<=0||i.Size()>limit{return nil,false};st,ok:=i.Sys().(*syscall.Stat_t);if !ok||st.Uid!=uid||st.Nlink!=1{return nil,false};f,e:=root.Open(name);if e!=nil{return nil,false};defer f.Close();a,e:=f.Stat();if e!=nil||!os.SameFile(i,a)||a.Mode()!=i.Mode()||a.Size()!=i.Size(){return nil,false};b,e:=io.ReadAll(io.LimitReader(f,limit+1));return b,e==nil&&int64(len(b))==i.Size()}
 raw,ok:=read("settings.json",0,0444,256);var settings struct{SFUIPv4 string `json:"sfuIPv4"`};if !ok||json.Unmarshal(raw,&settings)!=nil{return nil};canonical,e:=json.Marshal(settings);if e!=nil||!bytes.Equal(raw,canonical){return nil};a,e:=netip.ParseAddr(settings.SFUIPv4);if e!=nil||!a.Is4()||!a.IsPrivate()||a.String()!=settings.SFUIPv4{return nil}
 key,ok:=read("sfu.key",10001,0400,128);if !ok{return nil};secret,ok:=read("sfu.secret",10001,0400,256);if !ok{clear(key);return nil};if len(key)<8||len(secret)<32{clear(key);clear(secret);return nil};for _,t:=range [][]byte{key,secret}{for _,b:=range t{if b<0x21||b>0x7e{clear(key);clear(secret);return nil}}};return func(ctx context.Context,s *messenger.Server)error{defer clear(key);defer clear(secret);return s.StartVoiceRegularDirect(ctx,settings.SFUIPv4,string(key),secret)}
}
