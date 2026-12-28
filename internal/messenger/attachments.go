package messenger

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
)

const (
	maxAttachmentFiles         = 4
	maxAttachmentFileBytes     = 5 << 20
	maxAttachmentMessageBytes  = 8 << 20
	maxAttachmentAccountBytes  = 16 << 20
	maxAttachmentChannelBytes  = 24 << 20
	maxAttachmentTotalBytes    = 32 << 20
	maxAttachmentAccountCount  = 128
	maxAttachmentChannelCount  = 256
	maxAttachmentTotalCount    = 512
	maxAttachmentDatabaseBytes = 64 << 20
	attachmentDiskReserve      = 1 << 30
	attachmentUploadSlots      = 2
	attachmentDownloadSlots    = 4
)

var (
	ErrAttachmentInput    = errors.New("attachment-input")
	ErrAttachmentLimit    = errors.New("attachment-limit")
	ErrAttachmentStorage  = errors.New("attachment-storage-unavailable")
	ErrAttachmentDisabled = errors.New("attachment-disabled")
)

type MessageAttachment struct {
	ID           string `json:"id"`
	Filename     string `json:"filename"`
	Size         int    `json:"size"`
	ContentType  string `json:"contentType"`
	Presentation string `json:"presentation,omitempty"`
}
type attachmentUpload struct {
	Filename     string
	ContentType  string
	Data         []byte
	Presentation string
}

// Exactly one basename, never a path. Reject controls, directional formatting,
// Windows device names and trailing dot/space; retain normal Unicode names.
func validAttachmentFilename(name string) bool {
	if len(name) == 0 || len(name) > 192 || !utf8.ValidString(name) || strings.TrimSpace(name) != name || strings.HasSuffix(name, ".") || strings.ContainsAny(name, "/\\:\x00<>|?*\"") || name == "." || name == ".." {
		return false
	}
	if strings.IndexFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf) }) != -1 {
		return false
	}
	base, _, _ := strings.Cut(strings.ToUpper(name), ".")
	switch strings.TrimSpace(base) {
	case "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9", "COM\u00b9", "COM\u00b2", "COM\u00b3", "LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9", "LPT\u00b9", "LPT\u00b2", "LPT\u00b3":
		return false
	}
	return true
}

// Content type is informational only; every download is forced binary.
func attachmentContentType(data []byte) string {
	m, _, _ := mime.ParseMediaType(http.DetectContentType(data))
	if m == "text/plain" && bytes.HasPrefix(bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})), []byte("<")) {
		return "application/octet-stream"
	}
	switch m {
	case "application/pdf", "image/png", "image/jpeg", "image/gif", "image/webp", "text/plain", "audio/mpeg", "audio/ogg", "audio/wav", "video/mp4", "video/webm":
		return m
	}
	return "application/octet-stream"
}
func validateAttachmentUploads(files []attachmentUpload) (int, error) {
	if len(files) > maxAttachmentFiles {
		return 0, ErrAttachmentLimit
	}
	total := 0
	for _, f := range files {
		if len(f.Data) == 0 || !validAttachmentFilename(f.Filename) || f.ContentType != attachmentContentType(f.Data) || (f.Presentation != "" && f.Presentation != imagePresentation) {
			return 0, ErrAttachmentInput
		}
		if len(f.Data) > maxAttachmentFileBytes || len(f.Data) > maxAttachmentMessageBytes-total {
			return 0, ErrAttachmentLimit
		}
		total += len(f.Data)
	}
	return total, nil
}
func attachmentRequestHash(base [32]byte, files []attachmentUpload) [32]byte {
	if len(files) == 0 {
		return base
	}
	type fingerprint struct {
		Filename     string
		ContentType  string
		Size         int
		Hash         [32]byte
		Presentation string `json:",omitempty"`
	}
	items := make([]fingerprint, len(files))
	for i, f := range files {
		items[i] = fingerprint{f.Filename, f.ContentType, len(f.Data), sha256.Sum256(f.Data), f.Presentation}
	}
	encoded, _ := json.Marshal(struct {
		Message [32]byte
		Files   []fingerprint
	}{base, items})
	return sha256.Sum256(encoded)
}

// Store binary in the DB, never share workspace storage. Physical DB size
// and reported filesystem free space protect bounded encrypted recoveries;
// the runtime guard is opt-in only after operator validates backing disk.
type AttachmentSpace func() bool

func attachmentSpaceEnough(available uint64) bool {
	return available >= attachmentDiskReserve+attachmentUploadSlots*maxAttachmentMessageBytes*4
}
func attachmentQuotaFits(count, total, accountCount, accountBytes, channelCount, channelBytes, dbBytes int64, n, bytes int) bool {
	if n <= 0 || n > maxAttachmentFiles || bytes <= 0 || bytes > maxAttachmentMessageBytes {
		return false
	}
	for _, v := range []int64{count, total, accountCount, accountBytes, channelCount, channelBytes, dbBytes} {
		if v < 0 {
			return false
		}
	}
	return count <= maxAttachmentTotalCount-int64(n) && total <= maxAttachmentTotalBytes-int64(bytes) && accountCount <= maxAttachmentAccountCount-int64(n) && accountBytes <= maxAttachmentAccountBytes-int64(bytes) && channelCount <= maxAttachmentChannelCount-int64(n) && channelBytes <= maxAttachmentChannelBytes-int64(bytes) && dbBytes <= maxAttachmentDatabaseBytes-int64(bytes)*4
}
func reserveAttachmentQuota(ctx context.Context, tx pgx.Tx, account int64, channel string, n, bytes int, space AttachmentSpace) error {
	if space == nil {
		return ErrAttachmentDisabled
	}
	// Serialize quota across all channels/tabs/processes, inside message tx.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(719780326240992)`); err != nil {
		return err
	}
	if !space() {
		return ErrAttachmentStorage
	}
	var count, total, accountCount, accountBytes, channelCount, channelBytes, dbBytes int64
	err := tx.QueryRow(ctx, `SELECT count(*),COALESCE(sum(a.size),0),count(*) FILTER(WHERE m.author_id=$1),COALESCE(sum(a.size) FILTER(WHERE m.author_id=$1),0),count(*) FILTER(WHERE a.channel_id=$2::uuid),COALESCE(sum(a.size) FILTER(WHERE a.channel_id=$2::uuid),0),pg_database_size(current_database()) FROM messenger_message_attachments a JOIN messenger_messages m ON m.id=a.message_id AND m.channel_id=a.channel_id`, account, channel).Scan(&count, &total, &accountCount, &accountBytes, &channelCount, &channelBytes, &dbBytes)
	if err != nil {
		return err
	}
	if !attachmentQuotaFits(count, total, accountCount, accountBytes, channelCount, channelBytes, dbBytes, n, bytes) {
		return ErrAttachmentStorage
	}
	return nil
}
func insertAttachments(ctx context.Context, tx pgx.Tx, channel, message string, files []attachmentUpload) ([]MessageAttachment, error) {
	out := make([]MessageAttachment, 0, len(files))
	for i, f := range files {
		item := MessageAttachment{platform.RandomID(), f.Filename, len(f.Data), f.ContentType, f.Presentation}
		if _, err := tx.Exec(ctx, `INSERT INTO messenger_message_attachments(id,channel_id,message_id,position,filename,content_type,size,data,presentation) VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5,$6,$7,$8,$9)`, item.ID, channel, message, i+1, item.Filename, item.ContentType, item.Size, f.Data, item.Presentation); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

// A caller-selected channel revision is checked before reading any body and
// exact membership lineage is retained across the bounded slow upload. A
// leave/rejoin or metadata audience change must never replay old file bytes.
var ErrAttachmentAudienceChanged = errors.New("attachment-audience-changed")

func sameAttachmentAdmission(a, b messageAccess) bool {
	return a.MembershipID > 0 && a.ChannelVersion > 0 && a.MembershipID == b.MembershipID && a.ChannelVersion == b.ChannelVersion && a.Visibility == b.Visibility && a.JoinedAt.Equal(b.JoinedAt)
}
func (s Store) attachmentAdmission(ctx context.Context, cap platform.Capability, channel string, expectedVersion int64) (messageAccess, error) {
	var admitted messageAccess
	e := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		access, err := messageChannelAccess(ctx, tx, cap.Subject, channel, false)
		if err != nil {
			return err
		}
		if err = s.checkActionSession(ctx, tx, cap); err != nil {
			return err
		}
		if expectedVersion < 1 || expectedVersion != access.ChannelVersion {
			return ErrAttachmentAudienceChanged
		}
		admitted = access
		return nil
	})
	return admitted, e
}
func (s Store) loadAttachment(ctx context.Context, cap platform.Capability, channel, message, id string) (MessageAttachment, []byte, messageAccess, error) {
	var item MessageAttachment
	var data []byte
	var admitted messageAccess
	if !platform.ValidID(id) || cap.ExpiresAt <= time.Now().Unix() {
		return item, nil, messageAccess{}, errChannelNotFound
	}
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		access, err := messageChannelAccess(ctx, tx, cap.Subject, channel, false)
		if err != nil {
			return err
		}
		if err = s.checkActionSession(ctx, tx, cap); err != nil {
			return err
		}
		if _, err = actionVisible(ctx, tx, cap.Subject, channel, message, access, false); err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `SELECT id::text,filename,size,content_type,data,presentation FROM messenger_message_attachments WHERE channel_id=$1::uuid AND message_id=$2::uuid AND id=$3::uuid`, channel, message, id).Scan(&item.ID, &item.Filename, &item.Size, &item.ContentType, &data, &item.Presentation)
		if errors.Is(err, pgx.ErrNoRows) {
			return errChannelNotFound
		}
		if err == nil {
			admitted = access
		}
		return err
	})
	if err != nil {
		return MessageAttachment{}, nil, messageAccess{}, err
	}
	if item.Size < 1 || item.Size > maxAttachmentFileBytes || len(data) != item.Size || !validAttachmentFilename(item.Filename) || item.ContentType != attachmentContentType(data) || (item.Presentation != "" && (item.Presentation != imagePresentation || (item.ContentType != "image/png" && item.ContentType != "image/jpeg"))) {
		return MessageAttachment{}, nil, messageAccess{}, ErrAttachmentStorage
	}
	return item, data, admitted, nil
}

// Complete the binary-read decision after online identity revalidation. Avoid
// re-reading payload bytes or retaining a DB lock during network transfer.
// A hide/delete/rejoin between the first read and this final read is denied.
func (s Store) confirmAttachmentDelivery(ctx context.Context, cap platform.Capability, channel, message, id string, admitted messageAccess) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		access, e := messageChannelAccess(ctx, tx, cap.Subject, channel, false)
		if e != nil {
			return e
		}
		if e = s.checkActionSession(ctx, tx, cap); e != nil {
			return e
		}
		if !sameAttachmentAdmission(admitted, access) {
			return errChannelNotFound
		}
		if _, e = actionVisible(ctx, tx, cap.Subject, channel, message, access, false); e != nil {
			return e
		}
		var present bool
		if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM messenger_message_attachments WHERE channel_id=$1::uuid AND message_id=$2::uuid AND id=$3::uuid)`, channel, message, id).Scan(&present); e != nil {
			return e
		}
		if !present {
			return errChannelNotFound
		}
		return nil
	})
}
