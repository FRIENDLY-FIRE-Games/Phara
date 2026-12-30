//go:build linux

package voicepermitreview

import (
 "bytes"
 "context"
 "encoding/json"
 "io"
 "os"
 "syscall"
 "golang.org/x/sys/unix"
)

// Fixed separate root-owned, read-only operator mounts for the normal auth
// and Messenger processes. File names/permissions are source-owned callers,
// never HTTP or CLI input. Secret bytes stay inside the corresponding service.
type DirectInstalledFiles struct{root *os.Root}
func OpenDirectInstalledFiles(role string)(*DirectInstalledFiles,error){
 var path string;switch role{case "authority":path="/run/phara-voice-supervised-direct/authority";case "membership":path="/run/phara-voice-supervised-direct/membership";default:return nil,ErrReviewTransport};dir,e:=os.Lstat(path);if e!=nil||!dir.IsDir()||dir.Mode().Perm()!=0555{return nil,ErrReviewTransport};st,ok:=dir.Sys().(*syscall.Stat_t);if !ok||st.Uid!=0{return nil,ErrReviewTransport};var fs unix.Statfs_t;if unix.Statfs(path,&fs)!=nil||fs.Flags&unix.ST_RDONLY==0{return nil,ErrReviewTransport};root,e:=os.OpenRoot(path);if e!=nil{return nil,ErrReviewTransport};return &DirectInstalledFiles{root},nil
}
func(f *DirectInstalledFiles)Close(){if f!=nil&&f.root!=nil{_ = f.root.Close()}}
func(f *DirectInstalledFiles)Read(ctx context.Context,name string,secret bool,limit int64)([]byte,error){
 if f==nil||f.root==nil||ctx.Err()!=nil||limit<=0||limit>16384{return nil,ErrReviewTransport};switch name{case "intent.json","owner.json","membership.json","plan.json","readiness.json","authority.pub","observer.pub","host.pub","membership.pub","ca.pem","authority.crt":if secret{return nil,ErrReviewTransport};case "authority.key","observer.key","membership.key","authority-tls.key":if !secret{return nil,ErrReviewTransport};default:return nil,ErrReviewTransport};uid:=uint32(0);mode:=os.FileMode(0444);if secret{uid=10001;mode=0400};i,e:=f.root.Lstat(name);if e!=nil||!i.Mode().IsRegular()||i.Mode().Perm()!=mode||i.Size()<=0||i.Size()>limit{return nil,ErrReviewTransport};st,ok:=i.Sys().(*syscall.Stat_t);if !ok||st.Uid!=uid||st.Nlink!=1{return nil,ErrReviewTransport};file,e:=f.root.Open(name);if e!=nil{return nil,ErrReviewTransport};defer file.Close();a,e:=file.Stat();if e!=nil||!os.SameFile(i,a)||a.Mode()!=i.Mode()||a.Size()!=i.Size(){return nil,ErrReviewTransport};b,e:=io.ReadAll(io.LimitReader(file,limit+1));if e!=nil||int64(len(b))!=i.Size()||ctx.Err()!=nil{return nil,ErrReviewTransport};return b,nil
}
func(f *DirectInstalledFiles)JSON(ctx context.Context,name string,target any)error{b,e:=f.Read(ctx,name,false,16384);if e!=nil||json.Unmarshal(b,target)!=nil{return ErrReviewTransport};canonical,e:=json.Marshal(target);if e!=nil||!bytes.Equal(b,canonical){return ErrReviewTransport};return nil}
