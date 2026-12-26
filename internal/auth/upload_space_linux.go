//go:build linux

package auth

import (
	"errors"
	"golang.org/x/sys/unix"
)

func uploadAvailableBytes(directory string) (uint64, error) {
	if directory == "" {
		return 0, errUploadVolumeUnknown
	}
	var stat unix.Statfs_t
	if err := unix.Statfs(directory, &stat); err != nil {
		return 0, err
	}
	// Linux reports available (unprivileged) blocks in fragment-size units.
	// Older filesystems may omit Frsize; use the reported block size then.
	blockSize := stat.Frsize
	if blockSize == 0 {
		blockSize = stat.Bsize
	}
	if blockSize <= 0 {
		return 0, errUploadVolumeUnknown
	}
	available, ok := availableBlockBytes(stat.Bavail, uint64(blockSize))
	if !ok {
		return 0, errUploadVolumeUnknown
	}
	return available, nil
}

func uploadDiskFull(err error) bool {
	return errors.Is(err, unix.ENOSPC) || errors.Is(err, unix.EDQUOT)
}
