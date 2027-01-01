//go:build linux

package quietdelivery

import (
 "os"
 "syscall"
)

// Runtime admission files belong to the exact unprivileged container role.
func virginRoleFileOwner(info os.FileInfo)bool {
 st,ok:=info.Sys().(*syscall.Stat_t)
 return ok&&os.Geteuid()==10001&&os.Getegid()==10001&&st.Uid==10001&&st.Gid==10001
}
