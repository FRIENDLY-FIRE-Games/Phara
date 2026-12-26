//go:build windows

package auth

import (
	"errors"
	"golang.org/x/sys/windows"
	"path/filepath"
)

func uploadAvailableBytes(directory string) (uint64, error) {
	if directory == "" {
		return 0, errUploadVolumeUnknown
	}
	absolute, err := filepath.Abs(directory)
	if err != nil {
		return 0, err
	}
	name, err := windows.UTF16PtrFromString(absolute)
	if err != nil {
		return 0, err
	}
	var available uint64
	if err := windows.GetDiskFreeSpaceEx(name, &available, nil, nil); err != nil {
		return 0, err
	}
	return available, nil
}

func uploadDiskFull(err error) bool {
	return errors.Is(err, windows.ERROR_DISK_FULL) || errors.Is(err, windows.ERROR_HANDLE_DISK_FULL) || errors.Is(err, windows.ERROR_DISK_QUOTA_EXCEEDED)
}
