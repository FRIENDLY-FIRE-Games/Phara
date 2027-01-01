//go:build linux

package messenger

// Fixed future read-only installed directory. No startup call, flag, route,
// host write, root installer, or service stop is registered by this source.
import (
 "io"
 "os"
 "syscall"

 "golang.org/x/sys/unix"
)
const voiceDDNSPendingFile="voice-ddns-pending.json"
const voiceDDNSPendingMount="/run/phara-voice-ddns/pending"
func ddnsRootOwner(info os.FileInfo)bool{
 st,ok:=info.Sys().(*syscall.Stat_t);return ok&&st.Uid==0
}
func ddnsPendingFileOwner(info os.FileInfo)bool{
 st,ok:=info.Sys().(*syscall.Stat_t);return ok&&st.Uid==0&&st.Nlink==1
}
func readVoiceDDNSPendingAt(root *os.Root,p voiceDDNSPendingPin)(*voiceDDNSPersistedHold,error){
 if root==nil{return nil,errVoiceUnavailable}
 info,e:=root.Lstat(voiceDDNSPendingFile)
 if e!=nil||!info.Mode().IsRegular()||info.Mode().Perm()!=0444||info.Size()<=0||info.Size()>8192||!ddnsPendingFileOwner(info){return nil,errVoiceUnavailable}
 f,e:=root.Open(voiceDDNSPendingFile);if e!=nil{return nil,errVoiceUnavailable};defer f.Close()
 actual,e:=f.Stat();if e!=nil||!os.SameFile(info,actual)||actual.Mode()!=info.Mode()||actual.Size()!=info.Size()||!ddnsPendingFileOwner(actual){return nil,errVoiceUnavailable}
 raw,e:=io.ReadAll(io.LimitReader(f,8193));if e!=nil||int64(len(raw))!=info.Size(){return nil,errVoiceUnavailable}
 record,e:=decodeVoiceDDNSPending(raw,p);if e!=nil{return nil,e}
 return &voiceDDNSPersistedHold{record:record},nil
}
func readVoiceDDNSPendingInstalled(p voiceDDNSPendingPin)(*voiceDDNSPersistedHold,error){
 info,e:=os.Lstat(voiceDDNSPendingMount);if e!=nil||!info.IsDir()||info.Mode().Perm()!=0755||!ddnsRootOwner(info){return nil,errVoiceUnavailable}
 root,e:=os.OpenRoot(voiceDDNSPendingMount);if e!=nil{return nil,errVoiceUnavailable};defer root.Close()
 d,e:=root.Open(".");if e!=nil{return nil,errVoiceUnavailable};defer d.Close()
 actual,e:=d.Stat();if e!=nil||!os.SameFile(info,actual)||actual.Mode()!=info.Mode()||!ddnsRootOwner(actual){return nil,errVoiceUnavailable}
 var st unix.Statfs_t
 if unix.Fstatfs(int(d.Fd()),&st)!=nil||st.Flags&unix.ST_RDONLY==0{return nil,errVoiceUnavailable}
 return readVoiceDDNSPendingAt(root,p)
}
// Future exact root coordinator only, on its already-protected persistent
// directory handle. Exclusive create: never overwrite, remove or replace.
// Failure produces no stop authorization; partial/absent markers fail closed.
func persistVoiceDDNSPendingAt(root *os.Root,p voiceDDNSPendingPin,raw []byte)error{
 if root==nil||os.Geteuid()!=0{return errVoiceUnavailable}
 if _,e:=decodeVoiceDDNSPending(raw,p);e!=nil{return e}
 d,e:=root.Open(".");if e!=nil{return errVoiceUnavailable};defer d.Close()
 info,e:=d.Stat();if e!=nil||!info.IsDir()||info.Mode().Perm()!=0755||!ddnsRootOwner(info){return errVoiceUnavailable}
 f,e:=root.OpenFile(voiceDDNSPendingFile,os.O_WRONLY|os.O_CREATE|os.O_EXCL,0600);if e!=nil{return errVoiceUnavailable}
 defer f.Close()
 if n,e:=f.Write(raw);e!=nil||n!=len(raw){return errVoiceUnavailable}
 if e=f.Sync();e!=nil{return errVoiceUnavailable}
 if e=f.Chmod(0444);e!=nil{return errVoiceUnavailable}
 if e=f.Sync();e!=nil{return errVoiceUnavailable}
 if e=f.Close();e!=nil{return errVoiceUnavailable}
 if e=d.Sync();e!=nil{return errVoiceUnavailable}
 // Reopen the exact file and verify its canonical signature; no result
 // authorizes stopping SFU, and any uncertain state remains pending.
 if _,e=readVoiceDDNSPendingAt(root,p);e!=nil{return errVoiceUnavailable}
 return nil
}
