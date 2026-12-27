//go:build !linux

package messenger

// Non-Linux production disk topology is not reviewed. Unit tests can inject
// a synthetic in-memory space checker, ordinary runtime stays disabled.
func AttachmentDiskSpace() bool { return false }
