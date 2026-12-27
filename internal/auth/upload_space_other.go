//go:build !linux && !windows

package auth

// Unknown platforms fail closed; downloads/deletes and DB-only operations are unaffected.
func uploadAvailableBytes(string) (uint64, error) { return 0, errUploadVolumeUnknown }
func uploadDiskFull(error) bool                   { return false }
