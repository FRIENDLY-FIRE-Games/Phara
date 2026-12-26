package auth

import (
	"errors"
	"net/http"
)

const (
	// Keep at least this much usable space free outside all in-flight uploads.
	DefaultUploadDiskReserveBytes  int64 = 1 << 30
	MaxUploadDiskReserveBytes      int64 = 1 << 40
	maxConcurrentAttachmentUploads       = 8
	maxConcurrentDocumentUploads         = 8
)

var errUploadVolumeUnknown = errors.New("upload filesystem space unavailable")

// SetUploadDiskReserve configures the minimum free space. Call before registering
// HTTP handlers. Zero and sub-minimum values are rejected, not a way to disable it.
func (s *Service) SetUploadDiskReserve(bytes int64) error {
	if bytes < DefaultUploadDiskReserveBytes || bytes > MaxUploadDiskReserveBytes {
		return errors.New("PHARA_UPLOAD_DISK_RESERVE_BYTES must be between 1073741824 and 1099511627776")
	}
	s.uploadDiskReserve = uint64(bytes)
	return nil
}

// requiredUploadSpace conservatively reserves every currently admissible upload
// at its full write limit, including the document oversize sentinel byte. This
// avoids a concurrent check-then-write race without guessing Content-Length.
// A smaller limit or a separate volume can make it conservative by design.
func requiredUploadSpace(reserve uint64, attachmentLimit int64) (uint64, bool) {
	if reserve < uint64(DefaultUploadDiskReserveBytes) || reserve > uint64(MaxUploadDiskReserveBytes) || attachmentLimit < 0 {
		return 0, false
	}
	docs := uint64(maxConcurrentDocumentUploads) * uint64(maxDocumentImageBytes+1)
	max := ^uint64(0)
	if reserve > max-docs {
		return 0, false
	}
	required := reserve + docs
	if uint64(attachmentLimit) > (max-required)/uint64(maxConcurrentAttachmentUploads) {
		return 0, false
	}
	return required + uint64(attachmentLimit)*uint64(maxConcurrentAttachmentUploads), true
}

func availableBlockBytes(blocks, blockSize uint64) (uint64, bool) {
	if blockSize == 0 || blocks > ^uint64(0)/blockSize {
		return 0, false
	}
	return blocks * blockSize, true
}

func hasUploadSpace(available, reserve uint64, attachmentLimit int64) bool {
	required, ok := requiredUploadSpace(reserve, attachmentLimit)
	return ok && available >= required
}

func (s *Service) allowDiskUpload(w http.ResponseWriter, directory string, currentAttachmentLimit int64) bool {
	reserve := s.uploadDiskReserve
	if reserve == 0 { // Default for services constructed outside cmd/phara.
		reserve = uint64(DefaultUploadDiskReserveBytes)
	}
	limit := s.taskAttachmentLimit
	if currentAttachmentLimit > limit {
		limit = currentAttachmentLimit
	}
	available, err := uploadAvailableBytes(directory)
	if err != nil || !hasUploadSpace(available, reserve, limit) {
		uploadStorageUnavailable(w)
		return false
	}
	return true
}

func uploadStorageUnavailable(w http.ResponseWriter) {
	respond(w, http.StatusInsufficientStorage, map[string]string{"error": "upload-storage-unavailable"})
}

// External writers or filesystem quotas can still consume capacity after the
// preflight. Existing failure cleanup remains in force; report a clear 507.
func respondUploadDiskFull(w http.ResponseWriter, err error) bool {
	if !uploadDiskFull(err) {
		return false
	}
	uploadStorageUnavailable(w)
	return true
}
