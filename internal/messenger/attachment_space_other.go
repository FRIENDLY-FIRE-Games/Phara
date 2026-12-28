//go:build !linux

package messenger

// Non-Linux production disk topology is not reviewed. Unit tests can inject
// a synthetic in-memory space checker, ordinary runtime stays disabled.
func AttachmentDiskSpace() bool { return false }

func AttachmentSpaceMetadata() (uint64, uint64, bool) { return 0, 0, false }
