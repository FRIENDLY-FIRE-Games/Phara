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

const directHostReceiptPath="/run/phara-voice-supervised-direct/host-proof"

// Host verifier writes atomically outside the application. This root-owned
// directory is mounted read-only in the authority process. The application
// has no Docker socket or host network namespace access. Never accept a
// symlink, executable, alternate path, writable mount, or stale signed proof.
func ReadInstalledDirectHostReceipt(ctx context.Context)(Signed,error){
 if ctx.Err()!=nil{return Signed{},ErrReviewTransport};dir,e:=os.Lstat(directHostReceiptPath);if e!=nil||!dir.IsDir()||dir.Mode().Perm()!=0555{return Signed{},ErrReviewTransport};owner,ok:=dir.Sys().(*syscall.Stat_t);if !ok||owner.Uid!=0{return Signed{},ErrReviewTransport};var fs unix.Statfs_t;if unix.Statfs(directHostReceiptPath,&fs)!=nil||fs.Flags&unix.ST_RDONLY==0{return Signed{},ErrReviewTransport}
 root,e:=os.OpenRoot(directHostReceiptPath);if e!=nil{return Signed{},ErrReviewTransport};defer root.Close();name:="host-receipt.json";info,e:=root.Lstat(name);if e!=nil||!info.Mode().IsRegular()||info.Mode().Perm()!=0444||info.Size()<=0||info.Size()>8192{return Signed{},ErrReviewTransport};owner,ok=info.Sys().(*syscall.Stat_t);if !ok||owner.Uid!=0||owner.Nlink!=1{return Signed{},ErrReviewTransport};f,e:=root.Open(name);if e!=nil{return Signed{},ErrReviewTransport};defer f.Close();actual,e:=f.Stat();if e!=nil||!os.SameFile(info,actual)||actual.Mode()!=info.Mode()||actual.Size()!=info.Size(){return Signed{},ErrReviewTransport};raw,e:=io.ReadAll(io.LimitReader(f,8193));if e!=nil||int64(len(raw))!=info.Size()||ctx.Err()!=nil{return Signed{},ErrReviewTransport};var out Signed;if json.Unmarshal(raw,&out)!=nil{return Signed{},ErrReviewTransport};canonical,e:=json.Marshal(out);if e!=nil||!bytes.Equal(raw,canonical){return Signed{},ErrReviewTransport};return out,nil
}
