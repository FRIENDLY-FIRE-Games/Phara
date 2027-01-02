//go:build linux

package quietdelivery

import (
 "bytes"
 "context"
 "os"
 "path/filepath"
 "testing"
 "golang.org/x/sys/unix"
)
func provisionTestDir(t *testing.T)(string,int,uint32,uint32){
 t.Helper();dir:=t.TempDir();if e:=os.Chmod(dir,0700);e!=nil{t.Fatal(e)};fd,e:=unix.Open(dir,unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC,0);if e!=nil{t.Fatal(e)};t.Cleanup(func(){unix.Close(fd)});return dir,fd,uint32(os.Geteuid()),uint32(os.Getegid())
}
func TestVirginSeedProvisionAtomicNoReplace(t *testing.T){
 dir,fd,uid,gid:=provisionTestDir(t);p,s,d:=syntheticProvisionSeed(t);raw,e:=canonicalCommittedVirginSeed(p,d,s);if e!=nil{t.Fatal(e)}
 if e=writeProvisionedSeedAt(context.Background(),fd,uid,gid,raw);e!=nil{t.Fatal("initial atomic write",e)};name:=filepath.Join(dir,virginSeedProvisionFilename)
 got,e:=os.ReadFile(name);if e!=nil||!bytes.Equal(got,raw){t.Fatal("wrong seed bytes",e)};info,e:=os.Lstat(name);if e!=nil||info.Mode().Perm()!=0400{t.Fatal("wrong mode",e)}
 if e=writeProvisionedSeedAt(context.Background(),fd,uid,gid,raw);e!=nil{t.Fatal("same-byte explicit repeat",e)};after,_:=os.Lstat(name);if !os.SameFile(info,after){t.Fatal("idempotent repeat replaced inode")}
 wrong:=append([]byte(nil),raw...);wrong[0]^=1;if e=writeProvisionedSeedAt(context.Background(),fd,uid,gid,wrong);e==nil{t.Fatal("mismatched content overwritten")};got,_=os.ReadFile(name);if !bytes.Equal(got,raw){t.Fatal("existing committed bytes changed")}
 entries,e:=os.ReadDir(dir);if e!=nil||len(entries)!=1||entries[0].Name()!=virginSeedProvisionFilename{t.Fatal("staging residue",e)}
}
func TestVirginSeedProvisionRejectsUnsafeObjects(t *testing.T){
 raw:=[]byte(`{"synthetic":true}`)
 for _,kind:=range []string{"symlink","hardlink","wrong-mode","directory"}{t.Run(kind,func(t *testing.T){
  dir,fd,uid,gid:=provisionTestDir(t);target:=filepath.Join(dir,virginSeedProvisionFilename);sentinel:=filepath.Join(dir,"sentinel");if e:=os.WriteFile(sentinel,raw,0400);e!=nil{t.Fatal(e)}
  var e error;switch kind{case "symlink":e=os.Symlink(sentinel,target);case "hardlink":e=os.Link(sentinel,target);case "wrong-mode":e=os.WriteFile(target,raw,0600);case "directory":e=os.Mkdir(target,0700)};if e!=nil{t.Fatal(e)}
  if e=writeProvisionedSeedAt(context.Background(),fd,uid,gid,raw);e==nil{t.Fatal("unsafe object accepted",kind)};got,e:=os.ReadFile(sentinel);if e!=nil||!bytes.Equal(got,raw){t.Fatal("sentinel changed",e)}
 })}
 dir,fd,uid,gid:=provisionTestDir(t);ctx,cancel:=context.WithCancel(context.Background());cancel();if e:=writeProvisionedSeedAt(ctx,fd,uid,gid,raw);e==nil{t.Fatal("cancelled provisioning")};if _,e:=os.Lstat(filepath.Join(dir,virginSeedProvisionFilename));!os.IsNotExist(e){t.Fatal("cancelled file exists")}
 if e:=os.Chmod(dir,0755);e!=nil{t.Fatal(e)};if e:=writeProvisionedSeedAt(context.Background(),fd,uid,gid,raw);e==nil{t.Fatal("nonprivate directory accepted")}
}