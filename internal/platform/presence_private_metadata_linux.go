//go:build linux

package platform

import (
	"os"
	"path/filepath"
	"syscall"
)

// CheckPresencePrivateMetadata never opens file contents. The runtime
// scratch image needs a bounded metadata check rather than a shell/stat
// command or copying a private key to the deploy account.
func CheckPresencePrivateMetadata(role string) error {
	names, e := presenceRuntimeNames(role)
	if e != nil || os.Geteuid() != 10001 || os.Getegid() != 10001 {
		return errPresenceMetadata
	}
	for _, name := range names {
		path := filepath.Join("/run/secrets", "phara_presence_"+name)
		info, e := os.Lstat(path)
		if e != nil {
			return errPresenceMetadata
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok || !validPresencePrivateMetadata(info.Mode(), info.Size(), uint64(stat.Uid), uint64(stat.Gid), uint64(stat.Nlink)) {
			return errPresenceMetadata
		}
	}
	return nil
}
