package messenger

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
)

type ReceiptPerson struct {
	AccountID   int64     `json:"accountId"`
	DisplayName string    `json:"displayName"`
	Handle      string    `json:"handle"`
	At          time.Time `json:"at"`
	Expected    bool      `json:"expected"`
}
type ReactionPerson struct {
	AccountID   int64     `json:"accountId"`
	DisplayName string    `json:"displayName"`
	Handle      string    `json:"handle"`
	At          time.Time `json:"at"`
}
type ReactionDetails struct {
	Emoji  string           `json:"emoji"`
	People []ReactionPerson `json:"people"`
}
type MessageDetails struct {
	Delivered  []ReceiptPerson   `json:"delivered"`
	Read       []ReceiptPerson   `json:"read"`
	Reactions  []ReactionDetails `json:"reactions"`
	NextCursor int64             `json:"nextCursor,omitempty"`
}
type detailActor struct {
	AccountID       int64
	Membership      int64
	Expected        bool
	Delivered, Read *time.Time
	Reactions       []actorReaction
}
type actorReaction struct {
	Emoji string
	At    time.Time
}

func messageByID(ctx context.Context, tx pgx.Tx, account int64, id string, write bool) (Message, messageAccess, error) {
	if !platform.ValidID(id) {
		return Message{}, messageAccess{}, errChannelNotFound
	}
	var channel string
	err := tx.QueryRow(ctx, `SELECT channel_id::text FROM messenger_messages WHERE id=$1::uuid`, id).Scan(&channel)
	if errors.Is(err, pgx.ErrNoRows) {
		return Message{}, messageAccess{}, errChannelNotFound
	}
	if err != nil {
		return Message{}, messageAccess{}, err
	}
	access, err := messageChannelAccess(ctx, tx, account, channel, write)
	if err != nil {
		return Message{}, access, err
	}
	m, err := scanMessage(tx.QueryRow(ctx, `SELECT `+messageColumns+` FROM messenger_messages m WHERE m.channel_id=$1::uuid AND m.id=$2::uuid`, channel, id), account)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !access.allows(m.CreatedAt) {
		return Message{}, access, errChannelNotFound
	}
	return m, access, err
}
func (s Store) ChangeReaction(ctx context.Context, account int64, id, emoji string, add bool) (string, bool, error) {
	var channel string
	changed := false
	if emoji == "" || len(emoji) > 256 || (!customChannelEmoji.MatchString(emoji) && !channelEmoji.MatchString(emoji)) {
		return channel, false, errChannelInput
	}
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		m, access, e := messageByID(ctx, tx, account, id, true)
		if e != nil {
			return e
		}
		channel = m.ChannelID
		if add {
			var current, distinct int
			var exists, emojiExists bool
			if e = tx.QueryRow(ctx, `SELECT count(*) FILTER(WHERE x.account_id=$2 AND x.membership_id=$3),count(DISTINCT x.emoji),COALESCE(bool_or(x.account_id=$2 AND x.membership_id=$3 AND x.emoji=$4),false),COALESCE(bool_or(x.emoji=$4),false) FROM messenger_message_reactions x JOIN messenger_channel_members cm ON cm.id=x.membership_id AND cm.left_at IS NULL WHERE x.message_id=$1::uuid`, id, account, access.MembershipID, emoji).Scan(&current, &distinct, &exists, &emojiExists); e != nil {
				return e
			}
			if exists {
				return nil
			}
			if current >= 20 || distinct >= 50 && !emojiExists {
				return errChannelConflict
			}
			tag, x := tx.Exec(ctx, `INSERT INTO messenger_message_reactions(message_id,channel_id,membership_id,account_id,emoji) VALUES($1::uuid,$2::uuid,$3,$4,$5) ON CONFLICT(message_id,account_id,emoji) DO UPDATE SET membership_id=excluded.membership_id,reacted_at=clock_timestamp() WHERE messenger_message_reactions.membership_id<>excluded.membership_id`, id, channel, access.MembershipID, account, emoji)
			if x != nil {
				return x
			}
			changed = tag.RowsAffected() > 0
		} else {
			tag, x := tx.Exec(ctx, `DELETE FROM messenger_message_reactions WHERE message_id=$1::uuid AND account_id=$2 AND membership_id=$3 AND emoji=$4`, id, account, access.MembershipID, emoji)
			if x != nil {
				return x
			}
			changed = tag.RowsAffected() > 0
		}
		if !changed {
			return nil
		}
		return appendInteractionEvent(ctx, tx, channel, "reaction.changed", []string{id})
	})
	return channel, changed && err == nil, err
}
func (s Store) messageDetailActors(ctx context.Context, account int64, id string, cursor int64) (Message, int64, []detailActor, int64, error) {
	var m Message
	var membership, next int64
	out := make([]detailActor, 0, 50)
	if cursor < 0 {
		return m, 0, nil, 0, errChannelInput
	}
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		var access messageAccess
		var e error
		m, access, e = messageByID(ctx, tx, account, id, false)
		if e != nil {
			return e
		}
		membership = access.MembershipID
		rows, e := tx.Query(ctx, `SELECT cm.account_id,cm.id,cm.joined_at<=$3,
   (SELECT min(v.acknowledged_at) FROM messenger_receipt_ranges v WHERE v.membership_id=cm.id AND v.state='delivered' AND v.ranges @> $2::bigint),
   (SELECT min(v.acknowledged_at) FROM messenger_receipt_ranges v WHERE v.membership_id=cm.id AND v.state='read' AND v.ranges @> $2::bigint)
   FROM messenger_channel_members cm LEFT JOIN messenger_receipt_checkpoints r ON r.membership_id=cm.id
   WHERE cm.channel_id=$1::uuid AND cm.left_at IS NULL AND cm.account_id>$4 AND (NOT $5::boolean OR cm.joined_at<=$3)
   AND ((cm.account_id<>$7 AND r.delivered @> $2::bigint) OR EXISTS(SELECT 1 FROM messenger_message_reactions x WHERE x.message_id=$6::uuid AND x.membership_id=cm.id))
   AND NOT EXISTS(SELECT 1 FROM messenger_identity_projection p WHERE p.aggregate_id='account:'||cm.account_id::text AND p.event_type='identity.account.disabled')
   ORDER BY cm.account_id LIMIT 51`, m.ChannelID, m.Seq, m.CreatedAt, cursor, access.Visibility == "private", m.ID, m.AuthorID)
		if e != nil {
			return e
		}
		for rows.Next() {
			var a detailActor
			if e = rows.Scan(&a.AccountID, &a.Membership, &a.Expected, &a.Delivered, &a.Read); e != nil {
				rows.Close()
				return e
			}
			out = append(out, a)
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return e
		}
		if len(out) > 50 {
			out = out[:50]
			next = out[len(out)-1].AccountID
		}
		if len(out) == 0 {
			return nil
		}
		mids := make([]int64, 0, len(out))
		index := map[int64]int{}
		for i, a := range out {
			mids = append(mids, a.Membership)
			index[a.Membership] = i
		}
		rows, e = tx.Query(ctx, `SELECT membership_id,emoji,reacted_at FROM messenger_message_reactions WHERE message_id=$1::uuid AND membership_id=ANY($2::bigint[]) ORDER BY emoji,membership_id`, m.ID, mids)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var member int64
			var r actorReaction
			if e = rows.Scan(&member, &r.Emoji, &r.At); e != nil {
				return e
			}
			i, ok := index[member]
			if !ok {
				return errors.New("reaction detail scope mismatch")
			}
			out[i].Reactions = append(out[i].Reactions, r)
		}
		return rows.Err()
	})
	return m, membership, out, next, err
}
func (s Server) MessageDetails(ctx context.Context, cap platform.Capability, ticket, id string, cursor int64) (MessageDetails, error) {
	out := MessageDetails{Delivered: []ReceiptPerson{}, Read: []ReceiptPerson{}, Reactions: []ReactionDetails{}}
	m, membership, actors, next, err := s.Store.messageDetailActors(ctx, cap.Subject, id, cursor)
	if err != nil {
		return out, err
	}
	ids := make([]int64, 0, len(actors))
	for _, a := range actors {
		ids = append(ids, a.AccountID)
	}
	people, err := resolvePeople(ctx, s.channelIdentity(), ticket, ids)
	if err != nil {
		return out, err
	}
	// Recheck viewer AND actor memberships after the remote identity lookup, so
	// evictions during an identity request cannot leak a stale actor list.
	current := map[int64]bool{}
	err = pgx.BeginFunc(ctx, s.Store.DB, func(tx pgx.Tx) error {
		now, access, e := messageByID(ctx, tx, cap.Subject, m.ID, false)
		if e != nil {
			return e
		}
		if now.ChannelID != m.ChannelID || access.MembershipID != membership {
			return errChannelNotFound
		}
		members := make([]int64, 0, len(actors))
		for _, a := range actors {
			members = append(members, a.Membership)
		}
		rows, e := tx.Query(ctx, `SELECT id FROM messenger_channel_members WHERE channel_id=$1::uuid AND id=ANY($2::bigint[]) AND left_at IS NULL`, m.ChannelID, members)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var member int64
			if e = rows.Scan(&member); e != nil {
				return e
			}
			current[member] = true
		}
		return rows.Err()
	})
	if err != nil {
		return out, err
	}
	groups := map[string][]ReactionPerson{}
	for _, a := range actors {
		p, ok := people[a.AccountID]
		if !ok || !current[a.Membership] {
			continue
		}
		if a.AccountID != m.AuthorID && a.Delivered != nil {
			out.Delivered = append(out.Delivered, ReceiptPerson{p.AccountID, p.DisplayName, p.Handle, a.Delivered.UTC(), a.Expected})
		}
		if a.AccountID != m.AuthorID && a.Read != nil {
			out.Read = append(out.Read, ReceiptPerson{p.AccountID, p.DisplayName, p.Handle, a.Read.UTC(), a.Expected})
		}
		for _, r := range a.Reactions {
			groups[r.Emoji] = append(groups[r.Emoji], ReactionPerson{p.AccountID, p.DisplayName, p.Handle, r.At.UTC()})
		}
	}
	emojis := make([]string, 0, len(groups))
	for e := range groups {
		emojis = append(emojis, e)
	}
	slices.Sort(emojis)
	for _, e := range emojis {
		out.Reactions = append(out.Reactions, ReactionDetails{e, groups[e]})
	}
	out.NextCursor = next
	return out, nil
}

// The simple-language phrase index works for mixed-language text; tokenless
// emoji/punctuation queries use a literal match inside the authorized channel.
// Cursor is the immutable message sequence, not an offset over global results.
func (s Store) SearchMessages(ctx context.Context, account int64, channel, query string, before int64, limit int) (MessagePage, error) {
	page := MessagePage{Messages: []Message{}}
	query = strings.TrimSpace(query)
	if !validPage(limit, before) || !plainText(query, 100, false) {
		return page, ErrMessageCursor
	}
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		a, e := messageChannelAccess(ctx, tx, account, channel, false)
		if e != nil {
			return e
		}
		page.MembershipID = a.MembershipID
		page.ServerCursor, e = streamCursor(ctx, tx, channel)
		if e != nil {
			return e
		}
		var nodes int
		if e = tx.QueryRow(ctx, `SELECT numnode(phraseto_tsquery('simple'::regconfig,$1))`, query).Scan(&nodes); e != nil {
			return e
		}
		predicate := `to_tsvector('simple'::regconfig,m.plain_text) @@ phraseto_tsquery('simple'::regconfig,$5)`
		if nodes == 0 {
			predicate = `strpos(lower(m.plain_text),lower($5))>0`
		}
		rows, e := tx.Query(ctx, `SELECT `+messageColumns+` FROM messenger_messages m WHERE m.channel_id=$1::uuid AND ($2::bigint=0 OR m.message_seq<$2) AND (NOT $3::boolean OR m.created_at >= $4) AND `+predicate+` ORDER BY m.message_seq DESC LIMIT $6`, channel, before, a.Visibility == "private", a.JoinedAt, query, limit+1)
		if e != nil {
			return e
		}
		defer rows.Close()
		size := 0
		for rows.Next() {
			m, x := scanMessage(rows, account)
			if x != nil {
				return x
			}
			n := len(m.Body) + len(m.PlainText) + 8192
			if len(page.Messages) > 0 && size+n > maxMessagePageBytes {
				page.More = true
				break
			}
			size += n
			page.Messages = append(page.Messages, m)
		}
		if e = rows.Err(); e != nil {
			return e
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

type ChannelUnread struct {
	ChannelID string `json:"channelId"`
	Unread    int64  `json:"unread"`
}
type UnreadCounts struct {
	Channels []ChannelUnread `json:"channels"`
	Unread   int64           `json:"unread"`
}

func (s Store) UnreadCounts(ctx context.Context, account int64) (UnreadCounts, error) {
	out := UnreadCounts{Channels: []ChannelUnread{}}
	rows, err := s.DB.Query(ctx, `SELECT cm.channel_id::text,count(m.id) FROM messenger_channel_members cm JOIN messenger_channels c ON c.id=cm.channel_id AND c.archived_at IS NULL
  LEFT JOIN messenger_receipt_checkpoints r ON r.membership_id=cm.id
  LEFT JOIN messenger_messages m ON m.channel_id=cm.channel_id AND m.created_at>=cm.joined_at AND m.author_id<>cm.account_id AND NOT COALESCE(r.read_ranges @> m.message_seq,false)
  WHERE cm.account_id=$1 AND cm.left_at IS NULL GROUP BY cm.channel_id ORDER BY cm.channel_id`, account)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var u ChannelUnread
		if err = rows.Scan(&u.ChannelID, &u.Unread); err != nil {
			return out, err
		}
		out.Channels = append(out.Channels, u)
		out.Unread += u.Unread
	}
	return out, rows.Err()
}
