//go:build linux

package quietdelivery

import (
 "bytes"
 "context"
 "crypto/rand"
 "encoding/hex"
 "errors"
 "io"
 "os"

 "golang.org/x/sys/unix"
)

const virginSeedProvisionDirectory="phara-quiet-seed-provision"
const virginSeedProvisionFilename="seed.json"

func seedProvisionDir(fd int,uid,gid uint32)bool{
 var st unix.Stat_t
 return unix.Fstat(fd,&st)==nil&&st.Mode&unix.S_IFMT==unix.S_IFDIR&&st.Mode&07777==0700&&st.Uid==uid&&st.Gid==gid
}
func seedProvisionRegular(fd int,uid,gid uint32,size int64,mode uint32)bool{
 var st unix.Stat_t
 return unix.Fstat(fd,&st)==nil&&st.Mode&unix.S_IFMT==unix.S_IFREG&&st.Mode&07777==mode&&st.Uid==uid&&st.Gid==gid&&st.Nlink==1&&st.Size==size
}

// Existing exact canonical protected file is an idempotent success, not an
// overwrite. Any other existing object (including symlink/hardlink/other mode)
// fails closed. No file other than the exact name is inspected or removed.
func verifyProvisionedSeedAt(dir int,uid,gid uint32,raw []byte)error{
 var namedBefore unix.Stat_t;if e:=unix.Fstatat(dir,virginSeedProvisionFilename,&namedBefore,unix.AT_SYMLINK_NOFOLLOW);e!=nil{return e}
 if namedBefore.Mode&unix.S_IFMT!=unix.S_IFREG||namedBefore.Mode&07777!=0400||namedBefore.Uid!=uid||namedBefore.Gid!=gid||namedBefore.Nlink!=1||namedBefore.Size!=int64(len(raw)){return errVirginSeedProvision}
 fd,e:=unix.Openat(dir,virginSeedProvisionFilename,unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK,0);if e!=nil{return e}
 f:=os.NewFile(uintptr(fd),virginSeedProvisionFilename);if f==nil{unix.Close(fd);return errVirginSeedProvision};defer f.Close()
 if !seedProvisionRegular(fd,uid,gid,int64(len(raw)),0400){return errVirginSeedProvision}
 got,e:=io.ReadAll(io.LimitReader(f,int64(len(raw))+1));defer clear(got);if e!=nil||!bytes.Equal(got,raw)||!seedProvisionRegular(fd,uid,gid,int64(len(raw)),0400){return errVirginSeedProvision}
 var opened,named unix.Stat_t
 if unix.Fstat(fd,&opened)!=nil||unix.Fstatat(dir,virginSeedProvisionFilename,&named,unix.AT_SYMLINK_NOFOLLOW)!=nil||opened.Dev!=named.Dev||opened.Ino!=named.Ino||opened.Dev!=namedBefore.Dev||opened.Ino!=namedBefore.Ino{return errVirginSeedProvision}
 return nil
}

// A fresh role-private staging file is created exclusively in the pinned
// directory. Publish via Linux RENAME_NOREPLACE after complete write/fsync
// and read-only mode; an existing exact file may only be verified, never
// replaced. Directory fsync closes the persistence boundary. If a failure
// happens after publish, preserve the file; a later explicit repeat can verify.
func writeProvisionedSeedAt(ctx context.Context,dir int,uid,gid uint32,raw []byte)error{
 if ctx.Err()!=nil||len(raw)<1||len(raw)>virginSeedProvisionMax||!seedProvisionDir(dir,uid,gid){return errVirginSeedProvision}
 if e:=verifyProvisionedSeedAt(dir,uid,gid,raw);e==nil{if ctx.Err()!=nil||unix.Fsync(dir)!=nil{return errVirginSeedProvision};return nil}else if !errors.Is(e,unix.ENOENT){return errVirginSeedProvision}
 var rnd [16]byte;if _,e:=rand.Read(rnd[:]);e!=nil{return errVirginSeedProvision};name:=".seed-"+hex.EncodeToString(rnd[:])+".tmp"
 fd,e:=unix.Openat(dir,name,unix.O_RDWR|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC|unix.O_NOFOLLOW,0600);if e!=nil{return errVirginSeedProvision}
 f:=os.NewFile(uintptr(fd),name);if f==nil{unix.Close(fd);unix.Unlinkat(dir,name,0);return errVirginSeedProvision}
 defer f.Close();published:=false
 defer func(){if !published{var opened,named unix.Stat_t;if unix.Fstat(fd,&opened)==nil&&unix.Fstatat(dir,name,&named,unix.AT_SYMLINK_NOFOLLOW)==nil&&opened.Dev==named.Dev&&opened.Ino==named.Ino{_ =unix.Unlinkat(dir,name,0)}}}()
 if unix.Fchmod(fd,0600)!=nil||!seedProvisionRegular(fd,uid,gid,0,0600){return errVirginSeedProvision}
 n,e:=f.Write(raw);if e!=nil||n!=len(raw)||unix.Fchmod(fd,0400)!=nil||!seedProvisionRegular(fd,uid,gid,int64(len(raw)),0400)||f.Sync()!=nil{return errVirginSeedProvision}
 if ctx.Err()!=nil||!seedProvisionDir(dir,uid,gid){return errVirginSeedProvision}
 if e=unix.Renameat2(dir,name,dir,virginSeedProvisionFilename,unix.RENAME_NOREPLACE);e!=nil{return errVirginSeedProvision};published=true
 if verifyProvisionedSeedAt(dir,uid,gid,raw)!=nil||unix.Fsync(dir)!=nil||ctx.Err()!=nil{return errVirginSeedProvision};return nil
}

func writeProtectedVirginSeed(ctx context.Context,raw []byte)error{
 if os.Geteuid()!=10001||os.Getegid()!=10001{return errVirginSeedProvision}
 // Only the ordinary app role may access this separately approved preexisting
 // bind mount. Do not create a directory, traverse a symlink, or open host paths.
 run,e:=unix.Open("/run",unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC,0);if e!=nil{return errVirginSeedProvision};defer unix.Close(run)
 var parent unix.Stat_t;if unix.Fstat(run,&parent)!=nil||parent.Uid!=0||parent.Mode&0022!=0{return errVirginSeedProvision}
 dir,e:=unix.Openat(run,virginSeedProvisionDirectory,unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC,0);if e!=nil{return errVirginSeedProvision};defer unix.Close(dir)
 return writeProvisionedSeedAt(ctx,dir,10001,10001,raw)
}