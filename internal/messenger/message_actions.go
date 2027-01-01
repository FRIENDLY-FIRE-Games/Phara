package messenger

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
)

const maxPins = 100

var ErrMessageReference = errors.New("message-reference-invalid")

type QuoteRange struct {
	Start int `json:"start"`
	End   int `json:"end"`
}
type MessageReferenceInput struct {
	Kind      string      `json:"kind"`
	ChannelID string      `json:"channelId"`
	MessageID string      `json:"messageId"`
	Version   int64       `json:"version"`
	Quote     *QuoteRange `json:"quote,omitempty"`
}

func (r *MessageReferenceInput) valid() bool {
	if r == nil {
		return true
	}
	if !platform.ValidID(r.ChannelID) || !platform.ValidID(r.MessageID) || r.Version < 1 || r.Version > maxSafeSequence {
		return false
	}
	switch r.Kind {
	case "reply", "forward":
		return r.Quote == nil
	case "quote":
		return r.Quote != nil && r.Quote.Start >= 0 && r.Quote.End > r.Quote.Start && r.Quote.End <= MaxMessageRunes
	}
	return false
}

// Quote coordinates are Unicode code points in the canonical plain-text
// projection. They cannot cut a UTF-8/UTF-16 encoding unit. No caller-supplied
// quote is accepted or stored.
func quoteText(text string, r QuoteRange) (string, bool) {
	runes := []rune(text)
	if r.Start < 0 || r.End <= r.Start || r.End > len(runes) {
		return "", false
	}
	return string(runes[r.Start:r.End]), true
}
func messageRequestHash(body MessageBody, input MessageInput) [32]byte {
	if input.Reference == nil && input.ThreadRootID == "" {
		return body.RequestHash()
	}
	encoded, _ := json.Marshal(struct {
		Body      json.RawMessage        `json:"body"`
		Reference *MessageReferenceInput `json:"reference,omitempty"`
		Thread    string                 `json:"thread,omitempty"`
	}{body.JSON, input.Reference, input.ThreadRootID})
	return sha256.Sum256(encoded)
}

// In F every visibility decision uses the same membership interval, hide and
// deletion predicate. A thread reply is not visible to a rejoined private
// member if its root originated before their new membership.
const visibleMessage = `m.deleted_at IS NULL AND NOT EXISTS(SELECT 1 FROM messenger_message_hides h WHERE h.message_id=m.id AND h.account_id=$VIEWER)
 AND (m.thread_root_id IS NULL OR EXISTS (SELECT 1 FROM messenger_messages root WHERE root.id=m.thread_root_id
 AND (NOT $PRIVATE OR root.created_at >= $JOINED)
 AND NOT EXISTS(SELECT 1 FROM messenger_message_hides h WHERE h.message_id=root.id AND h.account_id=$VIEWER)))`

func visibleMessageSQL(viewer, private, joined string) string {
	return strings.NewReplacer("$VIEWER", viewer, "$PRIVATE", private, "$JOINED", joined).Replace(visibleMessage)
}
func actionVisible(ctx context.Context, tx pgx.Tx, account int64, channel, id string, access messageAccess, allowDeletedRoot bool) (Message, error) {
	if !platform.ValidID(id) {
		return Message{}, errChannelNotFound
	}
	row := tx.QueryRow(ctx, `SELECT `+messageColumns+` FROM messenger_messages m WHERE m.channel_id=$1::uuid AND m.id=$2::uuid
 AND (NOT $3::boolean OR m.created_at >= $4)
 AND (m.deleted_at IS NULL OR ($6::boolean AND m.thread_root_id IS NULL))
 AND NOT EXISTS(SELECT 1 FROM messenger_message_hides h WHERE h.message_id=m.id AND h.account_id=$5)
 AND (m.thread_root_id IS NULL OR EXISTS (SELECT 1 FROM messenger_messages root WHERE root.id=m.thread_root_id
 AND (NOT $3::boolean OR root.created_at >= $4) AND NOT EXISTS(SELECT 1 FROM messenger_message_hides h WHERE h.message_id=root.id AND h.account_id=$5)))`,
		channel, id, access.Visibility == "private", access.JoinedAt, account, allowDeletedRoot)
	m, err := scanMessage(row, account)
	if errors.Is(err, pgx.ErrNoRows) {
		err = errChannelNotFound
	}
	return m, err
}

func validateMessageActionInput(ctx context.Context, tx pgx.Tx, account int64, channel string, access messageAccess, input MessageInput) error {
	if input.ThreadRootID != "" {
		if _, err := actionVisible(ctx, tx, account, channel, input.ThreadRootID, access, true); err != nil {
			return err
		}
		var root bool
		if err := tx.QueryRow(ctx, `SELECT thread_root_id IS NULL FROM messenger_messages WHERE id=$1::uuid`, input.ThreadRootID).Scan(&root); err != nil {
			return err
		}
		if !root {
			return ErrMessageReference
		}
	}
	if ref := input.Reference; ref != nil {
		sourceAccess, err := messageChannelAccess(ctx, tx, account, ref.ChannelID, false)
		if err != nil {
			return err
		}
		source, err := actionVisible(ctx, tx, account, ref.ChannelID, ref.MessageID, sourceAccess, false)
		if err != nil {
			return err
		}
		if source.Version != ref.Version {
			return ErrMessageConflict
		}
		if ref.Quote != nil {
			if _, ok := quoteText(source.PlainText, *ref.Quote); !ok {
				return ErrMessageReference
			}
		}
	}
	return nil
}
func insertMessageReference(ctx context.Context, tx pgx.Tx, message string, ref *MessageReferenceInput) error {
	if ref == nil {
		return nil
	}
	var start, end *int
	if ref.Quote != nil {
		start = &ref.Quote.Start
		end = &ref.Quote.End
	}
	_, err := tx.Exec(ctx, `INSERT INTO messenger_message_refs(message_id,source_message_id,kind,source_version,quote_start,quote_end)
 VALUES($1::uuid,$2::uuid,$3,$4,$5,$6)`, message, ref.MessageID, ref.Kind, ref.Version, start, end)
	return err
}

type MessageReference struct {
	Kind        string `json:"kind,omitempty"`
	Unavailable bool   `json:"unavailable,omitempty"`
	MessageID   string `json:"messageId,omitempty"`
	ChannelID   string `json:"channelId,omitempty"`
	ChannelName string `json:"channelName,omitempty"`
	AuthorID    int64  `json:"authorId,omitempty"`
	Version     int64  `json:"version,omitempty"`
	Text        string `json:"text,omitempty"`
}
type MessageContext struct {
	MessageID            string            `json:"messageId"`
	Reference            *MessageReference `json:"reference,omitempty"`
	ThreadCount          int64             `json:"threadCount"`
	ThreadLastAt         *time.Time        `json:"threadLastAt,omitempty"`
	ThreadParticipantIDs []int64           `json:"threadParticipantIds,omitempty"`
	ThreadFollowed       *bool             `json:"threadFollowed,omitempty"`
}

// Context snapshots are intentionally separate from persisted content and
// realtime frames. The source join projects both active membership and
// private membership cutoff, even where recipient can read the destination.
// Return only a neutral unavailable marker when this viewer lost access.
func (s Store) MessageContexts(ctx context.Context, account int64, channel string, ids []string) ([]MessageContext, error) {
	out := []MessageContext{}
	if len(ids) < 1 || len(ids) > 100 {
		return nil, ErrMessageReference
	}
	for _, id := range ids {
		if !platform.ValidID(id) {
			return nil, ErrMessageReference
		}
	}
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		access, err := messageChannelAccess(ctx, tx, account, channel, false)
		if err != nil {
			return err
		}
		followColumn := "NULL::bool"
		if s.discussionsReview {
			if err := s.ready(ctx, tx); err != nil { return err }
			followColumn = "EXISTS(SELECT 1 FROM messenger_discussion_follows f JOIN messenger_channel_members cm ON cm.id=f.membership_id AND cm.channel_id=f.channel_id AND cm.account_id=f.account_id AND cm.left_at IS NULL WHERE f.account_id=$5 AND f.channel_id=m.channel_id AND f.root_id=m.id)"
		}
		rows, err := tx.Query(ctx, `SELECT m.id::text,COALESCE(ref.kind,''),COALESCE(s.id::text,''),COALESCE(s.channel_id::text,''),COALESCE(sc.name,''),COALESCE(s.author_id,0),COALESCE(s.version,0),COALESCE(s.plain_text,''),ref.quote_start,ref.quote_end,
  (SELECT count(*) FROM messenger_messages t WHERE t.channel_id=m.channel_id AND t.thread_root_id=m.id AND t.deleted_at IS NULL AND (NOT $3::boolean OR t.created_at >= $4) AND NOT EXISTS(SELECT 1 FROM messenger_message_hides h WHERE h.message_id=t.id AND h.account_id=$5)),
  (SELECT max(t.created_at) FROM messenger_messages t WHERE t.channel_id=m.channel_id AND t.thread_root_id=m.id AND t.deleted_at IS NULL AND (NOT $3::boolean OR t.created_at >= $4) AND NOT EXISTS(SELECT 1 FROM messenger_message_hides h WHERE h.message_id=t.id AND h.account_id=$5)),
  ARRAY(SELECT t.author_id FROM messenger_messages t WHERE t.channel_id=m.channel_id AND t.thread_root_id=m.id AND t.deleted_at IS NULL AND (NOT $3::boolean OR t.created_at >= $4) AND NOT EXISTS(SELECT 1 FROM messenger_message_hides h WHERE h.message_id=t.id AND h.account_id=$5) GROUP BY t.author_id ORDER BY min(t.message_seq),t.author_id LIMIT 3),`+followColumn+`
  FROM messenger_messages m LEFT JOIN messenger_message_refs ref ON ref.message_id=m.id
  LEFT JOIN messenger_messages s ON s.id=ref.source_message_id AND s.deleted_at IS NULL AND s.version=ref.source_version
  AND NOT EXISTS(SELECT 1 FROM messenger_message_hides h WHERE h.message_id=s.id AND h.account_id=$5)
  AND EXISTS(SELECT 1 FROM messenger_channels c JOIN messenger_channel_members cm ON cm.channel_id=c.id AND cm.account_id=$5 AND cm.left_at IS NULL
  WHERE c.id=s.channel_id AND c.archived_at IS NULL AND (c.visibility<>'private' OR s.created_at>=cm.joined_at)
  AND (s.thread_root_id IS NULL OR EXISTS(SELECT 1 FROM messenger_messages root WHERE root.id=s.thread_root_id
   AND (c.visibility<>'private' OR root.created_at>=cm.joined_at) AND NOT EXISTS(SELECT 1 FROM messenger_message_hides h WHERE h.message_id=root.id AND h.account_id=$5))))
  LEFT JOIN messenger_channels sc ON sc.id=s.channel_id
  WHERE m.channel_id=$1::uuid AND m.id=ANY($2::uuid[]) AND (NOT $3::boolean OR m.created_at >= $4)
  AND m.deleted_at IS NULL AND NOT EXISTS(SELECT 1 FROM messenger_message_hides h WHERE h.message_id=m.id AND h.account_id=$5)
  AND (m.thread_root_id IS NULL OR EXISTS(SELECT 1 FROM messenger_messages root WHERE root.id=m.thread_root_id AND (NOT $3::boolean OR root.created_at >= $4)
   AND NOT EXISTS(SELECT 1 FROM messenger_message_hides h WHERE h.message_id=root.id AND h.account_id=$5)))`,
			channel, ids, access.Visibility == "private", access.JoinedAt, account)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item MessageContext
			var ref MessageReference
			var start, end *int
			if err = rows.Scan(&item.MessageID, &ref.Kind, &ref.MessageID, &ref.ChannelID, &ref.ChannelName, &ref.AuthorID, &ref.Version, &ref.Text, &start, &end, &item.ThreadCount, &item.ThreadLastAt, &item.ThreadParticipantIDs, &item.ThreadFollowed); err != nil {
				return err
			}
			if ref.Kind != "" {
				if ref.MessageID == "" {
					ref = MessageReference{Unavailable: true}
				} else if ref.Kind == "quote" {
					if start == nil || end == nil {
						return ErrMessageReference
					}
					ref.Text, _ = quoteText(ref.Text, QuoteRange{*start, *end})
				} else if ref.Kind == "reply" {
					runes := []rune(ref.Text)
					if len(runes) > 240 {
						ref.Text = string(runes[:240]) + "…"
					}
				}
				item.Reference = &ref
			}
			out = append(out, item)
		}
		return rows.Err()
	})
	return out, err
}

func emptyForwardBody(raw json.RawMessage) bool {
	var node bodyNode
	if !platform.DecodeStrictJSON(raw, &node) || node.Type != "doc" || node.Text != "" || len(node.Marks) > 0 || len(node.Attrs) > 0 {
		return false
	}
	return len(node.Content) == 0 || len(node.Content) == 1 && node.Content[0].Type == "paragraph" && node.Content[0].Text == "" && len(node.Content[0].Content) == 0 && len(node.Content[0].Attrs) == 0 && len(node.Content[0].Marks) == 0
}

type PinnedMessage struct {
	Message  Message   `json:"message"`
	PinnedAt time.Time `json:"pinnedAt"`
	PinnedBy int64     `json:"pinnedBy"`
}

func (s Store) ChannelPins(ctx context.Context, account int64, channel string) ([]PinnedMessage, error) {
	out := []PinnedMessage{}
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		access, err := messageChannelAccess(ctx, tx, account, channel, false)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+messageColumns+`,p.pinned_at,p.pinned_by FROM messenger_channel_pins p JOIN messenger_messages m ON m.id=p.message_id
  WHERE p.channel_id=$1::uuid AND m.deleted_at IS NULL AND (NOT $2::boolean OR m.created_at >= $3)
  AND NOT EXISTS(SELECT 1 FROM messenger_message_hides h WHERE h.message_id=m.id AND h.account_id=$4)
  AND m.thread_root_id IS NULL ORDER BY p.pinned_at DESC,p.message_id LIMIT 100`, channel, access.Visibility == "private", access.JoinedAt, account)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p PinnedMessage
			if err = rows.Scan(append(p.Message.scanFields(), &p.PinnedAt, &p.PinnedBy)...); err != nil {
				return err
			}
			p.Message.forViewer(account)
			p.Message.Body = nil
			p.Message.ClientMessageID = ""
			if text := []rune(p.Message.PlainText); len(text) > 240 {
				p.Message.PlainText = string(text[:240]) + "…"
			}
			out = append(out, p)
		}
		return rows.Err()
	})
	return out, err
}

// Event payloads contain destination message IDs only, no source metadata.
// Hides produce account-targeted invalidation, other users receive no event.
func appendActionEvent(ctx context.Context, tx pgx.Tx, channel, id, kind string, viewer *int64) error {
	var seq int64
	if err := tx.QueryRow(ctx, `UPDATE messenger_channel_streams SET event_seq=event_seq+1 WHERE channel_id=$1::uuid RETURNING event_seq`, channel).Scan(&seq); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO messenger_channel_event_log(channel_id,event_seq,event_type,message_id,viewer_account_id) VALUES($1::uuid,$2,$3,$4::uuid,$5)`, channel, seq, kind, id, viewer); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `SELECT pg_notify('messenger_channel_events',$1)`, channel)
	return err
}
func (s Store) checkActionSession(ctx context.Context, tx pgx.Tx, cap platform.Capability) error {
	if cap.ServerScope != s.Scope || cap.Subject <= 0 || cap.ExpiresAt <= time.Now().Unix() {
		return errIdentityDenied
	}
	revoked, err := s.revoked(ctx, tx, cap)
	if err != nil {
		return err
	}
	if revoked {
		return errIdentityDenied
	}
	return nil
}
func (s Store) SetMessagePin(ctx context.Context, cap platform.Capability, channel, id string, put bool) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		access, err := messageChannelAccess(ctx, tx, cap.Subject, channel, true)
		if err != nil {
			return err
		}
		if err = s.checkActionSession(ctx, tx, cap); err != nil {
			return err
		}
		c, err := memberChannel(ctx, tx, cap.Subject, channel)
		if err != nil {
			return err
		}
		if !c.CanManage && c.Kind != "direct" {
			return errChannelForbidden
		}
		m, err := actionVisible(ctx, tx, cap.Subject, channel, id, access, false)
		if err != nil {
			return err
		}
		if m.ThreadRootID != "" {
			return ErrMessageReference
		}
		changed := false
		action := "unpin"
		if put {
			action = "pin"
			var count int
			var exists bool
			if err = tx.QueryRow(ctx, `SELECT count(*),COALESCE(bool_or(message_id=$2::uuid),false) FROM messenger_channel_pins WHERE channel_id=$1::uuid`, channel, id).Scan(&count, &exists); err != nil {
				return err
			}
			if exists {
				return nil
			}
			if count >= maxPins {
				return errChannelConflict
			}
			tag, err := tx.Exec(ctx, `INSERT INTO messenger_channel_pins(channel_id,message_id,pinned_by) VALUES($1::uuid,$2::uuid,$3) ON CONFLICT DO NOTHING`, channel, id, cap.Subject)
			if err != nil {
				return err
			}
			changed = tag.RowsAffected() > 0
		} else {
			tag, err := tx.Exec(ctx, `DELETE FROM messenger_channel_pins WHERE channel_id=$1::uuid AND message_id=$2::uuid`, channel, id)
			if err != nil {
				return err
			}
			changed = tag.RowsAffected() > 0
		}
		if !changed {
			return nil
		}
		if _, err = tx.Exec(ctx, `INSERT INTO messenger_message_action_audit(channel_id,message_id,actor_id,action,message_version) VALUES($1::uuid,$2::uuid,$3,$4,$5)`, channel, id, cap.Subject, action, m.Version); err != nil {
			return err
		}
		return appendActionEvent(ctx, tx, channel, id, "pin.changed", nil)
	})
}
func (s Store) HideMessage(ctx context.Context, cap platform.Capability, channel, id string) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		access, err := messageChannelAccess(ctx, tx, cap.Subject, channel, true)
		if err != nil {
			return err
		}
		if err = s.checkActionSession(ctx, tx, cap); err != nil {
			return err
		}
		if !platform.ValidID(id) {
			return errChannelNotFound
		}
		var ownHidden bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM messenger_message_hides h JOIN messenger_messages m ON m.id=h.message_id WHERE h.message_id=$1::uuid AND m.channel_id=$2::uuid AND h.account_id=$3 AND (NOT $4 OR m.created_at >= $5))`, id, channel, cap.Subject, access.Visibility == "private", access.JoinedAt).Scan(&ownHidden); err != nil {
			return err
		}
		if ownHidden {
			return nil
		}
		if _, err = actionVisible(ctx, tx, cap.Subject, channel, id, access, true); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO messenger_message_hides(message_id,account_id) VALUES($1::uuid,$2) ON CONFLICT DO NOTHING`, id, cap.Subject)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return nil
		}
		return appendActionEvent(ctx, tx, channel, id, "message.hidden", &cap.Subject)
	})
}
func (s Store) DeleteMessage(ctx context.Context, cap platform.Capability, channel, id string, version int64) error {
	if !cap.Has("platform:admin") {
		return errChannelForbidden
	}
	if version <= 0 || version > maxSafeSequence {
		return ErrMessageReference
	}
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		access, err := messageChannelAccess(ctx, tx, cap.Subject, channel, true)
		if err != nil {
			return err
		}
		if err = s.checkActionSession(ctx, tx, cap); err != nil {
			return err
		}
		if !platform.ValidID(id) {
			return errChannelNotFound
		}
		var deleted bool
		var current int64
		err = tx.QueryRow(ctx, `SELECT deleted_at IS NOT NULL,version FROM messenger_messages m WHERE m.channel_id=$1::uuid AND m.id=$2::uuid AND (NOT $3 OR m.created_at >= $4)
  AND NOT EXISTS(SELECT 1 FROM messenger_message_hides h WHERE h.message_id=m.id AND h.account_id=$5)
  AND (m.thread_root_id IS NULL OR EXISTS(SELECT 1 FROM messenger_messages root WHERE root.id=m.thread_root_id AND (NOT $3 OR root.created_at >= $4)
  AND NOT EXISTS(SELECT 1 FROM messenger_message_hides h WHERE h.message_id=root.id AND h.account_id=$5)))`, channel, id, access.Visibility == "private", access.JoinedAt, cap.Subject).Scan(&deleted, &current)
		if errors.Is(err, pgx.ErrNoRows) {
			return errChannelNotFound
		}
		if err != nil {
			return err
		}
		if deleted && current == version+1 {
			return nil
		}
		if deleted || current != version {
			return ErrMessageConflict
		}
		if _, err = tx.Exec(ctx, `UPDATE messenger_messages SET deleted_at=clock_timestamp(),deleted_by=$2,version=version+1,body_json='{"type":"doc","content":[{"type":"paragraph"}]}'::jsonb,plain_text='' WHERE id=$1::uuid`, id, cap.Subject); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `DELETE FROM messenger_channel_pins WHERE channel_id=$1::uuid AND message_id=$2::uuid`, channel, id); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO messenger_message_action_audit(channel_id,message_id,actor_id,action,message_version) VALUES($1::uuid,$2::uuid,$3,'delete',$4)`, channel, id, cap.Subject, version+1); err != nil {
			return err
		}
		return appendActionEvent(ctx, tx, channel, id, "message.deleted", nil)
	})
}

type ThreadPage struct {
	RootID      string   `json:"rootId"`
	RootDeleted bool     `json:"rootDeleted"`
	Root        *Message `json:"root,omitempty"`
	MessagePage
}

func (s Store) ThreadHistory(ctx context.Context, account int64, channel, root string, before int64, limit int) (ThreadPage, error) {
	page := ThreadPage{RootID: root, MessagePage: MessagePage{Messages: []Message{}}}
	if !validPage(limit, before) {
		return page, ErrMessageCursor
	}
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		access, err := messageChannelAccess(ctx, tx, account, channel, false)
		if err != nil {
			return err
		}
		message, err := actionVisible(ctx, tx, account, channel, root, access, true)
		if err != nil {
			return err
		}
		if message.ThreadRootID != "" {
			return ErrMessageReference
		}
		if err = tx.QueryRow(ctx, `SELECT deleted_at IS NOT NULL FROM messenger_messages WHERE id=$1::uuid`, root).Scan(&page.RootDeleted); err != nil {
			return err
		}
		if !page.RootDeleted {
			page.Root = &message
		}
		page.MembershipID = access.MembershipID
		page.ServerCursor, err = streamCursor(ctx, tx, channel)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+messageColumns+` FROM messenger_messages m WHERE m.channel_id=$1::uuid AND m.thread_root_id=$2::uuid
   AND ($3::bigint=0 OR m.message_seq<$3) AND (NOT $4::boolean OR m.created_at >= $5) AND m.deleted_at IS NULL
   AND NOT EXISTS(SELECT 1 FROM messenger_message_hides h WHERE h.message_id=m.id AND h.account_id=$6)
   ORDER BY m.message_seq DESC LIMIT $7`, channel, root, before, access.Visibility == "private", access.JoinedAt, account, limit+1)
		if err != nil {
			return err
		}
		defer rows.Close()
		bytes := 0
		for rows.Next() {
			m, e := scanMessage(rows, account)
			if e != nil {
				return e
			}
			size := len(m.Body) + len(m.PlainText) + 512
			if len(page.Messages) > 0 && (bytes+size > maxMessagePageBytes || len(page.Messages) >= limit) {
				page.More = true
				break
			}
			bytes += size
			page.Messages = append(page.Messages, m)
		}
		if err = rows.Err(); err != nil {
			return err
		}
		if page.More && len(page.Messages) > 0 {
			page.Before = page.Messages[len(page.Messages)-1].Seq
		}
		for i, j := 0, len(page.Messages)-1; i < j; i, j = i+1, j-1 {
			page.Messages[i], page.Messages[j] = page.Messages[j], page.Messages[i]
		}
		return nil
	})
	return page, err
}

// ContextRevision is a generic account-scoped invalidation watermark. It
// includes only changes in the viewer's own membership/content; no channel,
// message, author, or other user's activity is exposed by this signal.
func (s Store) ContextRevision(ctx context.Context, account int64) (int64, error) {
	var rev int64
	err := s.DB.QueryRow(ctx, `SELECT COALESCE((SELECT revision FROM messenger_context_revisions WHERE account_id=$1),0)`, account).Scan(&rev)
	return rev, err
}

func (s Store) MessageByID(ctx context.Context, account int64, channel, id string) (Message, error) {
	var m Message
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		access, err := messageChannelAccess(ctx, tx, account, channel, false)
		if err != nil {
			return err
		}
		m, err = actionVisible(ctx, tx, account, channel, id, access, false)
		return err
	})
	return m, err
}
