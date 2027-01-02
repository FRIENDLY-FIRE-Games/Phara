package messenger

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/sync/errgroup"
	"phara/internal/platform"
)

const messagePageMax = 100
const maxMessagePageBytes = 512 << 10

var (
	ErrMessageConflict = errors.New("message-idempotency-conflict")
	ErrMessageCursor   = errors.New("message-cursor-invalid")
	ErrMessageMention  = errors.New("message-mention-unavailable")
	ErrMessageEmoji    = errors.New("message-emoji-unavailable")
)

type MessageInput struct {
	ClientMessageID string                 `json:"clientMessageId"`
	SchemaVersion   int                    `json:"schemaVersion"`
	Body            json.RawMessage        `json:"body"`
	Reference       *MessageReferenceInput `json:"reference,omitempty"`
	ThreadRootID    string                 `json:"threadRootId,omitempty"`
}
type Message struct {
	ID              string              `json:"id"`
	ChannelID       string              `json:"channelId"`
	Seq             int64               `json:"messageSeq"`
	AuthorID        int64               `json:"authorId"`
	ClientMessageID string              `json:"clientMessageId,omitempty"`
	CreatedAt       time.Time           `json:"createdAt"`
	Version         int64               `json:"version"`
	SchemaVersion   int                 `json:"schemaVersion"`
	Body            json.RawMessage     `json:"body"`
	ThreadRootID    string              `json:"threadRootId,omitempty"`
	PlainText       string              `json:"plainText"`
	Attachments     []MessageAttachment `json:"attachments,omitempty"`
	ReceiptToken    string              `json:"receiptToken,omitempty"`
	ReceiptSummary  *ReceiptSummary     `json:"receiptSummary,omitempty"`
}
type MessageResult struct {
	Message   Message `json:"message"`
	EventSeq  int64   `json:"eventSeq"`
	Duplicate bool    `json:"duplicate"`
}
type MessagePage struct {
	Messages     []Message `json:"messages"`
	Before       int64     `json:"before,omitempty"`
	ServerCursor int64     `json:"serverCursor"`
	More         bool      `json:"more"`
	MembershipID int64     `json:"-"`
}
type MessageEvent struct {
	Seq        int64    `json:"eventSeq"`
	Type       string   `json:"type"`
	Message    *Message `json:"message,omitempty"`
	MessageIDs []string `json:"messageIds,omitempty"`
}
type EventPage struct {
	Events       []MessageEvent `json:"events"`
	Cursor       int64          `json:"cursor"`
	More         bool           `json:"more"`
	MembershipID int64          `json:"-"`
}

type messageAccess struct {
	MembershipID   int64
	ChannelVersion int64
	Visibility     string
	JoinedAt       time.Time
}

func messageChannelAccess(ctx context.Context, tx pgx.Tx, account int64, channel string, write bool) (messageAccess, error) {
	var access messageAccess
	if !platform.ValidID(channel) || account <= 0 {
		return access, errChannelNotFound
	}
	if write {
		if err := lockChannel(ctx, tx, channel); err != nil {
			return access, err
		}
	} else {
		// C serializes archive/member changes on this row. Share locks give
		// snapshot/history/event queries a consistent membership interval and
		// stream high-water mark without letting revocation race the query.
		var id string
		err := tx.QueryRow(ctx, `SELECT id::text FROM messenger_channels WHERE id=$1::uuid AND archived_at IS NULL FOR SHARE`, channel).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return access, errChannelNotFound
		}
		if err != nil {
			return access, err
		}
	}
	err := tx.QueryRow(ctx, `SELECT m.id,c.version,c.visibility,m.joined_at FROM messenger_channels c JOIN messenger_channel_members m ON m.channel_id=c.id
 WHERE c.id=$1::uuid AND m.account_id=$2 AND m.left_at IS NULL AND c.archived_at IS NULL`, channel, account).
		Scan(&access.MembershipID, &access.ChannelVersion, &access.Visibility, &access.JoinedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return access, errChannelNotFound
	}
	return access, err
}
func (a messageAccess) allows(created time.Time) bool {
	return a.Visibility != "private" || !created.Before(a.JoinedAt)
}

const messageColumnsBase = `m.id::text,m.channel_id::text,m.message_seq,m.author_id,m.client_message_id::text,m.created_at,m.version,m.schema_version,m.body_json,m.plain_text,COALESCE(m.thread_root_id::text,'')`
const messageColumns = messageColumnsBase + `,COALESCE((SELECT jsonb_agg(jsonb_build_object('id',a.id::text,'filename',a.filename,'size',a.size,'contentType',a.content_type,'presentation',a.presentation) ORDER BY a.position) FROM messenger_message_attachments a WHERE a.channel_id=m.channel_id AND a.message_id=m.id),'[]'::jsonb)`

type messageScanner interface{ Scan(...any) error }

func (m *Message) scanFields() []any {
	return []any{&m.ID, &m.ChannelID, &m.Seq, &m.AuthorID, &m.ClientMessageID, &m.CreatedAt, &m.Version, &m.SchemaVersion, &m.Body, &m.PlainText, &m.ThreadRootID, &m.Attachments}
}
func (m *Message) forViewer(viewer int64) {
	m.CreatedAt = m.CreatedAt.UTC()
	if m.AuthorID != viewer {
		m.ClientMessageID = ""
	}
}
func scanMessage(row messageScanner, viewer int64) (Message, error) {
	var m Message
	err := row.Scan(m.scanFields()...)
	m.forViewer(viewer)
	return m, err
}
func existingMessage(ctx context.Context, tx pgx.Tx, account int64, channel, clientID string, access messageAccess, hash [32]byte) (MessageResult, bool, error) {
	var result MessageResult
	var storedHash []byte
	row := tx.QueryRow(ctx, `SELECT `+messageColumns+`,m.request_hash,e.event_seq FROM messenger_messages m
 JOIN messenger_channel_event_log e ON e.channel_id=m.channel_id AND e.message_id=m.id AND e.event_type='message.created'
 WHERE m.author_id=$1 AND m.client_message_id=$2::uuid`, account, clientID)
	err := row.Scan(append(result.Message.scanFields(), &storedHash, &result.EventSeq)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return result, false, nil
	}
	if err != nil {
		return result, false, err
	}
	if result.Message.ChannelID != channel || !bytes.Equal(storedHash, hash[:]) || !access.allows(result.Message.CreatedAt) {
		return MessageResult{}, false, ErrMessageConflict
	}
	result.Duplicate = true
	result.Message.forViewer(account)
	if _, err := actionVisible(ctx, tx, account, channel, result.Message.ID, access, false); err != nil {
		return MessageResult{}, false, err
	}
	return result, true, nil
}
func mentionIDs(body MessageBody) []int64 {
	ids := make([]int64, 0, len(body.Mentions))
	seen := map[int64]bool{}
	for _, mention := range body.Mentions {
		if !seen[mention.AccountID] {
			seen[mention.AccountID] = true
			ids = append(ids, mention.AccountID)
		}
	}
	return ids
}
func validateMemberIDs(ctx context.Context, tx pgx.Tx, channel string, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	var count int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM messenger_channel_members WHERE channel_id=$1::uuid AND left_at IS NULL AND account_id=ANY($2::bigint[])`, channel, ids).Scan(&count)
	if err != nil {
		return err
	}
	if count != len(ids) {
		return ErrMessageMention
	}
	return nil
}
func resolveMessageBody(ctx context.Context, identity ChannelIdentity, ticket string, body MessageBody, ids []int64) (MessageBody, error) {
	if len(ids) == 0 && len(body.EmojiIDs) == 0 {
		return body, nil
	}
	if identity == nil {
		return MessageBody{}, errors.New("identity facade unavailable")
	}
	// Resolve the stable human IDs and bounded emoji references before taking
	// the channel write lock; never hold a transaction over network I/O.
	if len(ids) > 0 {
		people, err := resolvePeople(ctx, identity, ticket, ids)
		if err != nil {
			return MessageBody{}, err
		}
		handles := map[int64]string{}
		for id, person := range people {
			handles[id] = person.Handle
		}
		if len(handles) != len(ids) {
			return MessageBody{}, ErrMessageMention
		}
		bound, err := body.BindHandles(handles)
		if err != nil {
			return MessageBody{}, ErrMessageMention
		}
		body = bound
	}
	group, gctx := errgroup.WithContext(ctx)
	group.SetLimit(4)
	for _, id := range body.EmojiIDs {
		id := id
		group.Go(func() error {
			ok, err := identity.EmojiAvailable(gctx, id)
			if err != nil {
				return err
			}
			if !ok {
				return ErrMessageEmoji
			}
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return MessageBody{}, err
	}
	return body, nil
}
func (s Store) SendMessage(ctx context.Context, cap platform.Capability, ticket, channel string, input MessageInput, identity ChannelIdentity, recheck Introspector) (MessageResult, error) {
	return s.sendMessageWithAttachments(ctx, cap, ticket, channel, input, identity, recheck, nil, nil, nil)
}
func (s Store) sendMessageWithAttachments(ctx context.Context, cap platform.Capability, ticket, channel string, input MessageInput, identity ChannelIdentity, recheck Introspector, files []attachmentUpload, space AttachmentSpace, admitted *messageAccess) (MessageResult, error) {
	return s.sendMessageWithAttachmentsReview(ctx, cap, ticket, channel, input, identity, recheck, files, space, admitted, nil)
}

// Default-off callers pass nil. The explicit current ordinary runtime and
// isolated review callers share the actual transaction; neither may invent
// a separate synthetic sender or commit optional dispatch before the message.
func (s Store) sendMessageWithAttachmentsReview(ctx context.Context, cap platform.Capability, ticket, channel string, input MessageInput, identity ChannelIdentity, recheck Introspector, files []attachmentUpload, space AttachmentSpace, admitted *messageAccess, mentionReview *mentionReviewSendComposition) (MessageResult, error) {
	var result MessageResult
	if cap.ExpiresAt <= time.Now().Unix() {
		return result, errIdentityDenied
	}
	if cap.ServerScope != s.Scope || cap.Subject <= 0 || !platform.ValidID(channel) || !platform.ValidID(input.ClientMessageID) || input.SchemaVersion != MessageSchemaVersion {
		return result, ErrMessageBody
	}
	if !input.Reference.valid() || (input.ThreadRootID != "" && !platform.ValidID(input.ThreadRootID)) {
		return result, ErrMessageReference
	}
	_, err := validateAttachmentUploads(files)
	if err != nil {
		return result, err
	}
	if len(files) > 0 {
		if space == nil {
			return result, ErrAttachmentDisabled
		}
		if admitted == nil {
			return result, ErrAttachmentInput
		}
	}
	body, err := NormalizeMessageBody(input.Body, s.Scope)
	if err != nil && mentionReview.valid() {
		reviewBody, reviewErr := normalizeChannelMentionReviewBody(input.Body, s.Scope)
		if reviewErr == nil && len(reviewBody.ChannelMentions) > 0 {
			body, err = reviewBody, nil
		}
	}
	if err != nil && (len(files) > 0 || input.Reference != nil && input.Reference.Kind == "forward") && emptyForwardBody(input.Body) {
		body = MessageBody{JSON: json.RawMessage(`{"type":"doc","content":[{"type":"paragraph"}]}`)}
		err = nil
	}
	if err != nil {
		return result, err
	}
	hash := attachmentRequestHash(messageRequestHash(body, input), files)
	// Hash original wire bytes and presentation, not a lossy output. This
	// keeps exact retry semantics and existing raw M008 fingerprints.
	files, total, err := canonicalizeAttachmentImages(ctx, files)
	if err != nil {
		return result, err
	}
	// Image processing may take longer than raw upload validation; recheck
	// online revocation after transforming pixels as well as inside the tx.
	for _, file := range files {
		if file.Presentation == imagePresentation {
			if recheck == nil {
				return result, errors.New("identity facade unavailable")
			}
			allowed, err := recheck.Check(ctx, ticket)
			if err != nil {
				return result, err
			}
			if !allowed || cap.ExpiresAt <= time.Now().Unix() {
				return result, errIdentityDenied
			}
			break
		}
	}
	ids := mentionIDs(body)
	special := len(body.ChannelMentions) > 0
	var mentionBinding mentionReviewAudienceBinding
	var mentionProof mentionReviewSignedOwner
	var committedMentionTargets []mentionCommittedTarget
	var found bool
	if recheck == nil {
		return result, errors.New("identity facade unavailable")
	}
	if special {
		allowed, e := recheck.Check(ctx, ticket)
		if e != nil {
			return result, e
		}
		if !allowed || cap.ExpiresAt <= time.Now().Unix() {
			return result, errIdentityDenied
		}
	}
	if len(ids) > 0 || len(body.EmojiIDs) > 0 || input.Reference != nil || special {
		// Resolve an idempotent retry before any mention/emoji network lookups.
		// Authorization is required even for the retry.
		err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
			access, err := messageChannelAccess(ctx, tx, cap.Subject, channel, false)
			if err != nil {
				return err
			}
			if err = s.checkActionSession(ctx, tx, cap); err != nil {
				return err
			}
			if len(files) > 0 && !sameAttachmentAdmission(*admitted, access) {
				return ErrAttachmentAudienceChanged
			}
			result, found, err = existingMessage(ctx, tx, cap.Subject, channel, input.ClientMessageID, access, hash)
			if err != nil || found {
				return err
			}
			if err = validateMemberIDs(ctx, tx, channel, ids); err != nil {
				return err
			}
			if special {
				mentionBinding, err = mentionReview.snapshot(ctx, tx, s, cap, channel, input, body, access)
				return err
			}
			return nil
		})
		if err != nil || found {
			return result, err
		}
		body, err = resolveMessageBody(ctx, identity, ticket, body, ids)
		if err != nil {
			return result, err
		}
		allowed, err := recheck.Check(ctx, ticket)
		if err != nil {
			return result, err
		}
		if !allowed || cap.ExpiresAt <= time.Now().Unix() {
			return result, errIdentityDenied
		}
	}
	if special {
		// Network I/O is outside the transaction; exact complete member
		// snapshot and proof are rechecked under the final write lock.
		proofCtx, cancel := context.WithTimeout(ctx, mentionReviewAudienceLifetime)
		mentionProof, err = mentionReview.audience(proofCtx, ticket, mentionBinding)
		cancel()
		if err != nil {
			return result, errMentionReviewUnavailable
		}
		allowed, e := recheck.Check(ctx, ticket)
		if e != nil {
			return result, e
		}
		if !allowed || cap.ExpiresAt <= time.Now().Unix() {
			return result, errIdentityDenied
		}
	}
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if input.Reference != nil && input.Reference.ChannelID != channel {
			first, second := channel, input.Reference.ChannelID
			if second < first {
				first, second = second, first
			}
			if err := lockChannel(ctx, tx, first); err != nil {
				return err
			}
			if err := lockChannel(ctx, tx, second); err != nil {
				return err
			}
		}
		access, err := messageChannelAccess(ctx, tx, cap.Subject, channel, true)
		if err != nil {
			return err
		}
		if cap.ExpiresAt <= time.Now().Unix() {
			return errIdentityDenied
		}
		revoked, err := s.revoked(ctx, tx, cap)
		if err != nil {
			return err
		}
		if revoked {
			return errIdentityDenied
		}
		if len(files) > 0 && !sameAttachmentAdmission(*admitted, access) {
			return ErrAttachmentAudienceChanged
		}
		result, found, err = existingMessage(ctx, tx, cap.Subject, channel, input.ClientMessageID, access, hash)
		if err != nil || found {
			return err
		}
		if err = validateMemberIDs(ctx, tx, channel, ids); err != nil {
			return err
		}
		if err = validateMessageActionInput(ctx, tx, cap.Subject, channel, access, input); err != nil {
			return err
		}
		if len(files) > 0 {
			if err = reserveAttachmentQuota(ctx, tx, cap.Subject, channel, len(files), total, space); err != nil {
				return err
			}
		}
		if _, err = tx.Exec(ctx, `INSERT INTO messenger_channel_streams(channel_id) VALUES($1::uuid) ON CONFLICT DO NOTHING`, channel); err != nil {
			return err
		}
		var seq, event int64
		if err = tx.QueryRow(ctx, `UPDATE messenger_channel_streams SET message_seq=message_seq+1,event_seq=event_seq+1 WHERE channel_id=$1::uuid RETURNING message_seq,event_seq`, channel).Scan(&seq, &event); err != nil {
			return err
		}
		row := tx.QueryRow(ctx, `INSERT INTO messenger_messages AS m(channel_id,message_seq,author_id,client_message_id,schema_version,body_json,plain_text,request_hash,thread_root_id)
    VALUES($1::uuid,$2,$3,$4::uuid,$5,$6,$7,$8,NULLIF($9,'')::uuid) ON CONFLICT(author_id,client_message_id) DO NOTHING RETURNING `+messageColumnsBase+`,'[]'::jsonb`,
			channel, seq, cap.Subject, input.ClientMessageID, input.SchemaVersion, body.JSON, body.PlainText, hash[:], input.ThreadRootID)
		result.Message, err = scanMessage(row, cap.Subject)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrMessageConflict
		}
		if err != nil {
			return err
		}
		result.EventSeq = event
		if len(files) > 0 {
			result.Message.Attachments, err = insertAttachments(ctx, tx, channel, result.Message.ID, files)
			if err != nil {
				return err
			}
		}
		if s.discussionsReview && input.ThreadRootID != "" {
			if err = s.ready(ctx, tx); err != nil { return err }
			if err = discussionFollowTx(ctx, tx, access, cap.Subject, channel, input.ThreadRootID, true); err != nil {
				return err
			}
		}
		if err = insertMessageReference(ctx, tx, result.Message.ID, input.Reference); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO messenger_channel_event_log(channel_id,event_seq,event_type,message_id) VALUES($1::uuid,$2,'message.created',$3::uuid)`, channel, event, result.Message.ID); err != nil {
			return err
		}
		if special {
			if err = s.commitChannelMentionReview(ctx, tx, cap, result.Message, body, true, mentionBinding, mentionProof, mentionReview.audienceKeys); err != nil {
				return err
			}
			if mentionReview.inboxOnly { if _, e := tx.Exec(ctx, `INSERT INTO messenger_channel_mention_review_dispatch(dispatch_id,surface,state) SELECT dispatch_id,'in-app','suppressed' FROM messenger_channel_mention_review_intent WHERE message_id=$1::uuid AND sender_id=$2 AND scope=$3::uuid AND incarnation=$4::uuid`,result.Message.ID,cap.Subject,s.Scope,mentionReview.incarnation); e != nil {return e} }
			if mentionReview.committed!=nil{rows,e:=tx.Query(ctx,"SELECT dispatch_id::text,recipient_id FROM messenger_channel_mention_review_intent WHERE message_id=$1::uuid AND sender_id=$2 AND scope=$3::uuid AND incarnation=$4::uuid ORDER BY recipient_id LIMIT $5",result.Message.ID,cap.Subject,s.Scope,mentionReview.incarnation,maxMemberIDs+1);if e!=nil{return e};defer rows.Close();for rows.Next(){var t mentionCommittedTarget;if e=rows.Scan(&t.Dispatch,&t.Recipient);e!=nil{return e};committedMentionTargets=append(committedMentionTargets,t)};if e=rows.Err();e!=nil{return e};if len(committedMentionTargets)>maxMemberIDs{return errMentionReviewUnavailable}}
		}
		// Notification is an id-only hint delivered by Postgres after commit.
		// channel_event_log is the durable replay/outbox, never an in-memory queue.
		_, err = tx.Exec(ctx, `SELECT pg_notify('messenger_channel_events',$1)`, channel)
		return err
	})
	if err != nil {
		return MessageResult{}, err
	}
	if special&&!result.Duplicate&&mentionReview.committed!=nil&&len(committedMentionTargets)>0{mentionReview.committed(ticket,mentionBinding,committedMentionTargets)}
	return result, nil
}
func streamCursor(ctx context.Context, tx pgx.Tx, channel string) (int64, error) {
	var cursor int64
	err := tx.QueryRow(ctx, `SELECT event_seq FROM messenger_channel_streams WHERE channel_id=$1::uuid`, channel).Scan(&cursor)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return cursor, err
}
func validPage(limit int, cursor int64) bool {
	return limit >= 1 && limit <= messagePageMax && cursor >= 0 && cursor <= maxSafeSequence
}
func (s Store) MessageHistory(ctx context.Context, account int64, channel string, before int64, limit int) (MessagePage, error) {
	page := MessagePage{Messages: []Message{}}
	if !validPage(limit, before) {
		return page, ErrMessageCursor
	}
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		access, err := messageChannelAccess(ctx, tx, account, channel, false)
		if err != nil {
			return err
		}
		page.MembershipID = access.MembershipID
		page.ServerCursor, err = streamCursor(ctx, tx, channel)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+messageColumns+` FROM messenger_messages m
    WHERE m.channel_id=$1::uuid AND ($2::bigint=0 OR m.message_seq<$2) AND (NOT $3::boolean OR m.created_at >= $4)
    AND m.thread_root_id IS NULL AND `+visibleMessageSQL("$6", "$3::boolean", "$4")+` ORDER BY m.message_seq DESC LIMIT $5`, channel, before, access.Visibility == "private", access.JoinedAt, limit+1, account)
		if err != nil {
			return err
		}
		defer rows.Close()
		pageBytes := 0
		for rows.Next() {
			message, err := scanMessage(rows, account)
			if err != nil {
				return err
			}
			size := len(message.Body) + len(message.PlainText) + 8192
			if len(page.Messages) > 0 && pageBytes+size > maxMessagePageBytes {
				page.More = true
				break
			}
			pageBytes += size
			page.Messages = append(page.Messages, message)
		}
		if err = rows.Err(); err != nil {
			return err
		}
		if len(page.Messages) > limit {
			page.More = true
			page.Messages = page.Messages[:limit]
		}
		if page.More && len(page.Messages) > 0 {
			page.Before = page.Messages[len(page.Messages)-1].Seq
		}
		slices.Reverse(page.Messages)
		return nil
	})
	return page, err
}
func (s Store) MessageReplay(ctx context.Context, account int64, channel string, after int64, limit int, sessionMembership int64) (EventPage, error) {
	page := EventPage{Events: []MessageEvent{}}
	if !validPage(limit, after) {
		return page, ErrMessageCursor
	}
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		access, err := messageChannelAccess(ctx, tx, account, channel, false)
		if err != nil {
			return err
		}
		if sessionMembership != 0 && sessionMembership != access.MembershipID {
			return errChannelNotFound
		}
		page.MembershipID = access.MembershipID
		head, err := streamCursor(ctx, tx, channel)
		if err != nil {
			return err
		}
		if after > head {
			return ErrMessageCursor
		}
		if after < head {
			var first int64
			if err = tx.QueryRow(ctx, `SELECT COALESCE(min(event_seq),0) FROM messenger_channel_event_log WHERE channel_id=$1::uuid`, channel).Scan(&first); err != nil {
				return err
			}
			if first == 0 || after < first-1 {
				return ErrMessageCursor
			}
		}
		// Select only events with at least one currently visible message. Batch
		// interaction IDs are individually filtered for the active private
		// membership interval; the omitted IDs and actors never leave storage.
		visible := visibleMessageSQL("$6", "$3::boolean", "$4")
		rows, err := tx.Query(ctx, `SELECT e.event_seq,e.event_type,e.message_id::text,
 CASE WHEN e.event_type IN ('pin.changed','message.deleted','message.hidden') THEN ARRAY[e.message_id::text]
 ELSE ARRAY(SELECT m.id::text FROM unnest(e.message_ids) WITH ORDINALITY AS x(id,position)
 JOIN messenger_messages m ON m.id=x.id AND m.channel_id=e.channel_id WHERE (NOT $3::boolean OR m.created_at >= $4) AND `+visible+` ORDER BY x.position) END
 FROM messenger_channel_event_log e WHERE e.channel_id=$1::uuid AND e.event_seq>$2 AND
 (e.viewer_account_id IS NULL OR e.viewer_account_id=$6) AND
 ((e.event_type IN ('message.created','pin.changed') AND EXISTS(SELECT 1 FROM messenger_messages m WHERE m.channel_id=e.channel_id AND m.id=e.message_id AND (NOT $3::boolean OR m.created_at >= $4) AND `+visible+`))
 OR (e.event_type IN ('receipt.advanced','reaction.changed') AND EXISTS(SELECT 1 FROM messenger_messages m WHERE m.channel_id=e.channel_id AND m.id=ANY(e.message_ids) AND (NOT $3::boolean OR m.created_at >= $4) AND `+visible+`))
 OR (e.event_type='message.deleted' AND EXISTS(SELECT 1 FROM messenger_messages m WHERE m.channel_id=e.channel_id AND m.id=e.message_id AND (NOT $3::boolean OR m.created_at >= $4)
 AND NOT EXISTS(SELECT 1 FROM messenger_message_hides h WHERE h.message_id=m.id AND h.account_id=$6)
 AND (m.thread_root_id IS NULL OR EXISTS(SELECT 1 FROM messenger_messages root WHERE root.id=m.thread_root_id AND (NOT $3::boolean OR root.created_at >= $4) AND NOT EXISTS(SELECT 1 FROM messenger_message_hides h WHERE h.message_id=root.id AND h.account_id=$6)))))
 OR (e.event_type='message.hidden' AND e.viewer_account_id=$6 AND EXISTS(SELECT 1 FROM messenger_messages m WHERE m.channel_id=e.channel_id AND m.id=e.message_id AND (NOT $3::boolean OR m.created_at >= $4))))
 ORDER BY e.event_seq LIMIT $5`, channel, after, access.Visibility == "private", access.JoinedAt, limit+1, account)
		if err != nil {
			return err
		}
		type replayRow struct {
			event     MessageEvent
			messageID *string
		}
		pending := make([]replayRow, 0, limit+1)
		createdIDs := make([]string, 0, limit+1)
		for rows.Next() {
			var r replayRow
			if err = rows.Scan(&r.event.Seq, &r.event.Type, &r.messageID, &r.event.MessageIDs); err != nil {
				rows.Close()
				return err
			}
			pending = append(pending, r)
			if r.messageID != nil && r.event.Type == "message.created" {
				createdIDs = append(createdIDs, *r.messageID)
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		byID := map[string]Message{}
		if len(createdIDs) > 0 {
			rows, err = tx.Query(ctx, `SELECT `+messageColumns+` FROM messenger_messages m WHERE m.channel_id=$1::uuid AND m.id=ANY($2::uuid[])`, channel, createdIDs)
			if err != nil {
				return err
			}
			for rows.Next() {
				m, x := scanMessage(rows, account)
				if x != nil {
					rows.Close()
					return x
				}
				byID[m.ID] = m
			}
			err = rows.Err()
			rows.Close()
			if err != nil {
				return err
			}
		}
		pageBytes := 0
		for _, r := range pending {
			event := r.event
			size := 256 + len(event.MessageIDs)*48
			if event.Type == "message.created" {
				if r.messageID == nil {
					return ErrMessageCursor
				}
				m, ok := byID[*r.messageID]
				if !ok {
					return ErrMessageCursor
				}
				event.Message = &m
				size += len(m.Body) + len(m.PlainText) + 8192
			}
			if len(page.Events) > 0 && pageBytes+size > maxMessagePageBytes {
				page.More = true
				break
			}
			pageBytes += size
			page.Events = append(page.Events, event)
		}
		page.Cursor = head
		if len(page.Events) > limit {
			page.More = true
			page.Events = page.Events[:limit]
		}
		if page.More && len(page.Events) > 0 {
			page.Cursor = page.Events[len(page.Events)-1].Seq
		}
		return nil
	})
	return page, err
}
func (s Store) AckMessageStream(ctx context.Context, account int64, channel string, membership, cursor int64) error {
	if membership <= 0 || cursor < 0 || cursor > maxSafeSequence {
		return ErrMessageCursor
	}
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		access, err := messageChannelAccess(ctx, tx, account, channel, false)
		if err != nil {
			return err
		}
		if access.MembershipID != membership {
			return errChannelNotFound
		}
		head, err := streamCursor(ctx, tx, channel)
		if err != nil {
			return err
		}
		if cursor > head {
			return ErrMessageCursor
		}
		_, err = tx.Exec(ctx, `INSERT INTO messenger_stream_acknowledgements(membership_id,channel_id,account_id,event_seq)
   VALUES($1,$2::uuid,$3,$4) ON CONFLICT(membership_id) DO UPDATE SET event_seq=excluded.event_seq,acknowledged_at=clock_timestamp()
   WHERE messenger_stream_acknowledgements.event_seq<excluded.event_seq`, membership, channel, account, cursor)
		return err
	})
}
