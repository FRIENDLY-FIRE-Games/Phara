package messenger

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
)

const mentionInboxPage = 50
const mentionInboxChannels = 1000

type MentionInboxCursor struct {
	Before int64  `json:"before"`
	ID     string `json:"id"`
}
type MentionInboxRow struct {
	ChannelID      string    `json:"channelId"`
	MessageID      string    `json:"messageId"`
	ThreadRootID   string    `json:"threadRootId,omitempty"`
	ChannelVersion int64     `json:"channelVersion"`
	AuthorID       int64     `json:"authorId"`
	CreatedAt      time.Time `json:"createdAt"`
	Text           string    `json:"text"`
	Reasons        int16     `json:"reasons"`
}
type MentionInboxPage struct {
	Scope   string              `json:"serverScope"`
	Account int64               `json:"accountId"`
	Rows    []MentionInboxRow   `json:"rows"`
	More    bool                `json:"more"`
	Next    *MentionInboxCursor `json:"next,omitempty"`
}

func validMentionInboxCursor(c *MentionInboxCursor) bool {
	return c == nil || c.Before > 0 && c.Before <= maxSafeSequence && platform.ValidID(c.ID)
}
func parseMentionInboxCursor(r *http.Request) (*MentionInboxCursor, error) {
	if r.URL.RawQuery == "" && !r.URL.ForceQuery {
		return nil, nil
	}
	q := r.URL.Query()
	if len(q) != 2 || len(q["before"]) != 1 || len(q["id"]) != 1 {
		return nil, ErrMessageCursor
	}
	before, e := strconv.ParseInt(q.Get("before"), 10, 64)
	id := q.Get("id")
	c := &MentionInboxCursor{Before: before, ID: id}
	if e != nil || !validMentionInboxCursor(c) || r.URL.RawQuery != "before="+strconv.FormatInt(before, 10)+"&id="+id {
		return nil, ErrMessageCursor
	}
	return c, nil
}

// Ordinary own unread history only. No permit/dispatch lookup, no receipt
// mutation, no notification, no global presence/user enumeration. Current
// membership identity, source message version, visibility/hide and the exact
// receipt multirange define rows. Historic intent survives presence incarnation
// rotation; it can never revive optional delivery.
func (s Store) mentionInbox(ctx context.Context, cap platform.Capability, cursor *MentionInboxCursor) (MentionInboxPage, error) {
	out := MentionInboxPage{Scope: s.Scope, Account: cap.Subject, Rows: []MentionInboxRow{}}
	if s.DB == nil || !cap.Has("messenger:access") || cap.ServerScope != s.Scope || cap.Subject <= 0 || cap.Subject > maxSafeSequence || !validMentionInboxCursor(cursor) {
		return out, ErrMessageCursor
	}
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if e := s.ready(ctx, tx); e != nil {
			return e
		}
		if e := s.checkActionSession(ctx, tx, cap); e != nil {
			return e
		}
		// Serialize all currently relevant membership/archive changes using the
		// same per-channel SHARE lock as ordinary history. Never silently truncate
		// the authority snapshot and never scan a foreign user's rows.
		locks, e := tx.Query(ctx, `SELECT c.id::text FROM messenger_channels c WHERE c.archived_at IS NULL AND EXISTS(
 SELECT 1 FROM messenger_channel_mention_review_intent i JOIN messenger_channel_members cm
 ON cm.id=i.membership_id AND cm.channel_id=i.channel_id AND cm.account_id=i.recipient_id AND cm.left_at IS NULL
 WHERE i.scope=$1::uuid AND i.recipient_id=$2 AND i.channel_id=c.id AND (i.reasons & 3)<>0)
 ORDER BY c.id LIMIT $3 FOR SHARE`, s.Scope, cap.Subject, mentionInboxChannels+1)
		if e != nil {
			return e
		}
		channels := []string{}
		for locks.Next() {
			var id string
			if e = locks.Scan(&id); e != nil {
				locks.Close()
				return e
			}
			channels = append(channels, id)
		}
		e = locks.Err()
		locks.Close()
		if e != nil {
			return e
		}
		if len(channels) > mentionInboxChannels {
			return errMentionReviewUnavailable
		}
		var before *time.Time
		var beforeID any
		if cursor != nil {
			at := time.UnixMicro(cursor.Before).UTC()
			before = &at
			beforeID = cursor.ID
		}
		q := `SELECT i.channel_id::text,m.id::text,COALESCE(m.thread_root_id::text,''),c.version,m.author_id,m.created_at,left(m.plain_text,160),(i.reasons & 3)::smallint
 FROM messenger_channel_mention_review_intent i
 JOIN messenger_channel_members cm ON cm.id=i.membership_id AND cm.channel_id=i.channel_id AND cm.account_id=i.recipient_id AND cm.left_at IS NULL
 JOIN messenger_channels c ON c.id=i.channel_id AND c.archived_at IS NULL
 JOIN messenger_messages m ON m.channel_id=i.channel_id AND m.id=i.message_id AND m.version=i.message_version AND m.author_id=i.sender_id
 LEFT JOIN messenger_receipt_checkpoints r ON r.membership_id=cm.id AND r.channel_id=cm.channel_id AND r.account_id=cm.account_id
 WHERE i.scope=$1::uuid AND i.recipient_id=$2 AND i.channel_id=ANY($3::uuid[]) AND (i.reasons & 3)<>0
 AND i.sender_id<>$2 AND (c.visibility<>'private' OR m.created_at>=cm.joined_at)
 AND cm.joined_at<=m.created_at AND NOT COALESCE(r.read_ranges @> m.message_seq,false)
 AND ($4::timestamptz IS NULL OR (m.created_at,m.id)<($4::timestamptz,$5::uuid))
 AND ` + visibleMessageSQL("$2", "(c.visibility='private')", "cm.joined_at") + `
 ORDER BY m.created_at DESC,m.id DESC LIMIT $6`
		rows, e := tx.Query(ctx, q, s.Scope, cap.Subject, channels, before, beforeID, mentionInboxPage+1)
		if e != nil {
			return e
		}
		for rows.Next() {
			var row MentionInboxRow
			if e = rows.Scan(&row.ChannelID, &row.MessageID, &row.ThreadRootID, &row.ChannelVersion, &row.AuthorID, &row.CreatedAt, &row.Text, &row.Reasons); e != nil {
				rows.Close()
				return e
			}
			if len(out.Rows) == mentionInboxPage {
				out.More = true
				break
			}
			row.CreatedAt = row.CreatedAt.UTC()
			if !platform.ValidID(row.ChannelID) || !platform.ValidID(row.MessageID) || row.ThreadRootID != "" && !platform.ValidID(row.ThreadRootID) || row.ChannelVersion <= 0 || row.ChannelVersion > maxSafeSequence || row.AuthorID <= 0 || row.AuthorID > maxSafeSequence || row.Reasons < 1 || row.Reasons > 3 || row.CreatedAt.UnixMicro() <= 0 || row.CreatedAt.UnixMicro() > maxSafeSequence {
				rows.Close()
				return errMentionReviewUnavailable
			}
			out.Rows = append(out.Rows, row)
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return e
		}
		if out.More {
			last := out.Rows[len(out.Rows)-1]
			out.Next = &MentionInboxCursor{Before: last.CreatedAt.UnixMicro(), ID: last.MessageID}
		}
		return s.checkActionSession(ctx, tx, cap)
	})
	if err != nil {
		return MentionInboxPage{}, err
	}
	return out, nil
}
func (s Server) ordinaryMentionInboxHTTP(w http.ResponseWriter, r *http.Request) {
	if s.mentionSource == nil {
		http.NotFound(w, r)
		return
	}
	cap, ok := s.interactionRequest(w, r)
	if !ok {
		return
	}
	cursor, e := parseMentionInboxCursor(r)
	if e != nil {
		messageError(w, e)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	page, e := s.Store.mentionInbox(ctx, cap, cursor)
	if e != nil {
		messageError(w, e)
		return
	}
	response(w, http.StatusOK, page)
}
