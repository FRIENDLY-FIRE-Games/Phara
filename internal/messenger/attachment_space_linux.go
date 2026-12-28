//go:build linux

package messenger

import (
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

const attachmentProbePath = "/run/phara-messenger-space"

// AttachmentSpaceMetadata reads only the fixed existing read-only probe mount's
// root metadata. It never traverses that directory or opens a payload file.
// Deployment compares its device with the existing Messenger PostgreSQL mount.
func AttachmentSpaceMetadata() (device, available uint64, ok bool) {
	file, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return 0, 0, false
	}
	defer file.Close()
	mounts, err := io.ReadAll(io.LimitReader(file, (1<<20)+1))
	if err != nil || len(mounts) > 1<<20 {
		return 0, 0, false
	}
	var root unix.Stat_t
	if unix.Lstat(attachmentProbePath, &root) != nil || root.Mode&unix.S_IFMT != unix.S_IFDIR {
		return 0, 0, false
	}
	deviceField := fmt.Sprintf("%d:%d", unix.Major(root.Dev), unix.Minor(root.Dev))
	if !attachmentProbeMountVerified(string(mounts), deviceField) {
		return 0, 0, false
	}
	var fs unix.Statfs_t
	if unix.Statfs(attachmentProbePath, &fs) != nil || fs.Flags&unix.ST_RDONLY == 0 {
		return 0, 0, false
	}
	block := fs.Frsize
	if block == 0 {
		block = fs.Bsize
	}
	if block <= 0 || fs.Bavail > ^uint64(0)/uint64(block) {
		return 0, 0, false
	}
	return root.Dev, fs.Bavail * uint64(block), true
}

func attachmentProbeMountVerified(mounts, device string) bool {
	found := false
	for _, line := range strings.Split(mounts, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 6 {
			continue
		}
		if strings.HasPrefix(fields[4], attachmentProbePath+"/") {
			return false
		}
		if fields[4] == attachmentProbePath {
			if found || fields[2] != device || !strings.Contains(","+fields[5]+",", ",ro,") {
				return false
			}
			found = true
		}
	}
	return found
}

// Runtime continues to check the actual private probe mount and free-space
// reserve at startup and again before each admitted upload.
func AttachmentDiskSpace() bool {
	_, available, ok := AttachmentSpaceMetadata()
	return ok && attachmentSpaceEnough(available)
}
