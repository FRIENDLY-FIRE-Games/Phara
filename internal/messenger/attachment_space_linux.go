//go:build linux

package messenger

import (
	"golang.org/x/sys/unix"
	"os"
	"strings"
)

// Probe a distinct, empty read-only local volume which verified deployment
// ensures is on the SAME backing filesystem as the messenger DB volume.
func AttachmentDiskSpace() bool {
	mounts, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil || len(mounts) > 1<<20 {
		return false
	}
	mounted := false
	for _, line := range strings.Split(string(mounts), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 6 && fields[4] == "/run/phara-messenger-space" && strings.Contains(","+fields[5]+",", ",ro,") {
			mounted = true
			break
		}
	}
	if !mounted {
		return false
	}
	var stat unix.Statfs_t
	if unix.Statfs("/run/phara-messenger-space", &stat) != nil {
		return false
	}
	block := stat.Frsize
	if block == 0 {
		block = stat.Bsize
	}
	if block <= 0 || stat.Bavail > ^uint64(0)/uint64(block) {
		return false
	}
	return attachmentSpaceEnough(stat.Bavail * uint64(block))
}
