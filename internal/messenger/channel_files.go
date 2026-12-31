package messenger

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
)

const channelFilesCapability = "channel-files-v1"

// A complete bounded snapshot of visible metadata only. Never return bytes,
// body text, direct object URLs, membership IDs or hidden channel counts.
type ChannelFile struct {
	MessageID    string            `json:"messageId"`
	MessageSeq   int64             `json:"messageSeq"`
	Position     int               `json:"position"`
	ThreadRootID string            `json:"threadRootId,omitempty"`
	Attachment   MessageAttachment `json:"attachment"`
}
type ChannelFilesSnapshot struct {
	ChannelID      string        `json:"channelId"`
	ChannelVersion int64         `json:"channelVersion"`
	Files          []ChannelFile `json:"files"`
}

func channelFilesVersion(r *http.Request) (int64, bool) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(q) != 1 || len(q["version"]) != 1 {
		return 0, false
	}
	raw := q["version"][0]
	v, err := strconv.ParseInt(raw, 10, 64)
	return v, err == nil && v > 0 && v <= maxSafeSequence && strconv.FormatInt(v, 10) == raw
}

func validChannelFileMetadata(f ChannelFile) bool {
	a := f.Attachment
	if !platform.ValidID(f.MessageID) || f.MessageSeq < 1 || f.MessageSeq > maxSafeSequence || f.Position < 1 || f.Position > maxAttachmentFiles || f.ThreadRootID != "" && (!platform.ValidID(f.ThreadRootID) || f.ThreadRootID == f.MessageID) || !platform.ValidID(a.ID) || !validAttachmentFilename(a.Filename) || a.Size < 1 || a.Size > maxAttachmentFileBytes {
		return false
	}
	switch a.ContentType {
	case "application/octet-stream", "application/pdf", "image/png", "image/jpeg", "image/gif", "image/webp", "text/plain", "audio/mpeg", "audio/ogg", "audio/wav", "video/mp4", "video/webm":
	default:
		return false
	}
	return a.Presentation == "" || a.Presentation == imagePresentation && (a.ContentType == "image/png" || a.ContentType == "image/jpeg")
}

func (s Store) channelFiles(ctx context.Context, cap platform.Capability, channel string, admitted messageAccess) (ChannelFilesSnapshot, error) {
	out := ChannelFilesSnapshot{ChannelID: channel, ChannelVersion: admitted.ChannelVersion, Files: []ChannelFile{}}
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		access, e := messageChannelAccess(ctx, tx, cap.Subject, channel, false)
		if e != nil {
			return e
		}
		if e = s.checkActionSession(ctx, tx, cap); e != nil {
			return e
		}
		if !sameAttachmentAdmission(admitted, access) {
			return ErrAttachmentAudienceChanged
		}
		// Exact same message/root visibility as binary loadAttachment/actionVisible.
		// The channel share lock serializes membership/archive/message mutations.
		rows, e := tx.Query(ctx, `SELECT m.id::text,m.message_seq,a.position,COALESCE(m.thread_root_id::text,''),a.id::text,a.filename,a.size,a.content_type,a.presentation
 FROM messenger_message_attachments a JOIN messenger_messages m ON m.channel_id=a.channel_id AND m.id=a.message_id
 WHERE a.channel_id=$1::uuid AND (NOT $2::boolean OR m.created_at >= $3) AND `+visibleMessageSQL("$4", "$2", "$3")+`
 ORDER BY m.message_seq DESC,a.position ASC LIMIT $5`, channel, access.Visibility == "private", access.JoinedAt, cap.Subject, maxAttachmentChannelCount+1)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var f ChannelFile
			if e = rows.Scan(&f.MessageID, &f.MessageSeq, &f.Position, &f.ThreadRootID, &f.Attachment.ID, &f.Attachment.Filename, &f.Attachment.Size, &f.Attachment.ContentType, &f.Attachment.Presentation); e != nil {
				return e
			}
			if !validChannelFileMetadata(f) || len(out.Files) >= maxAttachmentChannelCount {
				return ErrAttachmentStorage
			}
			out.Files = append(out.Files, f)
		}
		return rows.Err()
	})
	if err != nil {
		return ChannelFilesSnapshot{}, err
	}
	return out, nil
}

func (s Server) listChannelFiles(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.channelRequest(w, r)
	if !ok {
		return
	}
	version, ok := channelFilesVersion(r)
	if !ok || r.Method != http.MethodGet {
		channelError(w, errChannelInput)
		return
	}
	if !s.Hub.AllowAttachmentList(cap.Subject, s.now()) {
		attachmentRate(w)
		return
	}
	channel := r.PathValue("id")
	admitted, err := s.Store.attachmentAdmission(r.Context(), cap, channel, version)
	if err != nil {
		attachmentError(w, err)
		return
	}
	// Revalidate online identity before the final metadata read, then recheck
	// exact current membership/session in the same transaction as the rows.
	allowed, err := s.Identity.Check(r.Context(), r.Header.Get("X-Phara-Capability"))
	if err != nil {
		unavailable(w)
		return
	}
	if !allowed || cap.ExpiresAt <= s.now().Unix() {
		denied(w)
		return
	}
	snapshot, err := s.Store.channelFiles(r.Context(), cap, channel, admitted)
	if err != nil {
		attachmentError(w, err)
		return
	}
	response(w, http.StatusOK, snapshot)
}
