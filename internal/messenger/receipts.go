package messenger

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
)

const receiptBatchMax = 100

var ErrReceiptProof = errors.New("receipt-proof-invalid")

type ReceiptProof struct {
	MessageID string `json:"messageId"`
	Token     string `json:"token"`
}
type receiptInput struct {
	Receipts []ReceiptProof `json:"receipts"`
}
type ReactionSummary struct {
	Emoji   string `json:"emoji"`
	Count   int64  `json:"count"`
	Reacted bool   `json:"reacted"`
}
type ReceiptSummary struct {
	ExpectedRecipientCount int64             `json:"expectedRecipientCount"`
	DeliveredCount         int64             `json:"deliveredCount"`
	ReadCount              int64             `json:"readCount"`
	Reactions              []ReactionSummary `json:"reactions"`
}
type MessageStatus struct {
	MessageID      string         `json:"messageId"`
	ReceiptSummary ReceiptSummary `json:"receiptSummary"`
	ReceiptToken   string         `json:"receiptToken,omitempty"`
	sequence       int64
	authorID       int64
}

// Derive a separate domain key from the existing private service credential.
// This key is never shared with the browser, and tokens are proof of issuance,
// not authorization. They remain valid across capability renewals for the same
// live session/epoch, but cannot cross account, server or rejoined membership.
func ReceiptKey(serviceSecret []byte) []byte {
	if len(serviceSecret) != 32 {
		return nil
	}
	m := hmac.New(sha256.New, serviceSecret)
	m.Write([]byte("phara-messenger-message-receipt-proof-v1"))
	return m.Sum(nil)
}
func receiptToken(key []byte, cap platform.Capability, membership int64, channel, id string, seq int64) string {
	if len(key) != 32 || membership <= 0 || seq <= 0 {
		return ""
	}
	m := hmac.New(sha256.New, key)
	payload, _ := json.Marshal([]any{"receipt-v1", cap.ServerScope, cap.Subject, cap.SessionID, cap.SessionEpoch, membership, channel, id, seq})
	m.Write(payload)
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}
func validReceiptToken(key []byte, cap platform.Capability, membership int64, m Message, proof string) bool {
	expected := receiptToken(key, cap, membership, m.ChannelID, m.ID, m.Seq)
	if expected == "" || len(proof) != len(expected) {
		return false
	}
	return hmac.Equal([]byte(expected), []byte(proof))
}
func canonicalProofs(in []ReceiptProof) (map[string]string, error) {
	if len(in) == 0 || len(in) > receiptBatchMax {
		return nil, ErrReceiptProof
	}
	out := make(map[string]string, len(in))
	for _, p := range in {
		if !platform.ValidID(p.MessageID) || len(p.Token) != 43 {
			return nil, ErrReceiptProof
		}
		if prior, exists := out[p.MessageID]; exists && prior != p.Token {
			return nil, ErrReceiptProof
		}
		out[p.MessageID] = p.Token
	}
	return out, nil
}
func sequenceRanges(seqs []int64) string {
	if len(seqs) == 0 {
		return "{}"
	}
	sort.Slice(seqs, func(i, j int) bool { return seqs[i] < seqs[j] })
	parts := make([]string, 0)
	lo, hi := seqs[0], seqs[0]
	for _, seq := range seqs[1:] {
		if seq <= hi+1 {
			hi = max(hi, seq)
			continue
		}
		parts = append(parts, fmt.Sprintf("[%d,%d)", lo, hi+1))
		lo, hi = seq, seq
	}
	parts = append(parts, fmt.Sprintf("[%d,%d)", lo, hi+1))
	return "{" + strings.Join(parts, ",") + "}"
}
func validMessageIDs(ids []string) bool {
	if len(ids) == 0 || len(ids) > receiptBatchMax {
		return false
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if !platform.ValidID(id) || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

// All receipt/reaction changes use the channel lock shared with message send
// and membership revocation. Event sequence increments only if state changes.
func appendInteractionEvent(ctx context.Context, tx pgx.Tx, channel, kind string, ids []string) error {
	if !validMessageIDs(ids) || (kind != "receipt.advanced" && kind != "reaction.changed") {
		return ErrMessageCursor
	}
	var seq int64
	if err := tx.QueryRow(ctx, `UPDATE messenger_channel_streams SET event_seq=event_seq+1 WHERE channel_id=$1::uuid RETURNING event_seq`, channel).Scan(&seq); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO messenger_channel_event_log(channel_id,event_seq,event_type,message_ids) VALUES($1::uuid,$2,$3,$4::uuid[])`, channel, seq, kind, ids); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `SELECT pg_notify('messenger_channel_events',$1)`, channel)
	return err
}
func (s Store) RecordReceipts(ctx context.Context, cap platform.Capability, key []byte, channel string, proofs []ReceiptProof, read bool) (bool, error) {
	if cap.ServerScope != s.Scope || cap.Subject <= 0 || len(key) != 32 {
		return false, ErrReceiptProof
	}
	byID, err := canonicalProofs(proofs)
	if err != nil {
		return false, err
	}
	ids := make([]string, 0, len(byID))
	for id := range byID {
		ids = append(ids, id)
	}
	changed := false
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		access, e := messageChannelAccess(ctx, tx, cap.Subject, channel, true)
		if e != nil {
			return e
		}
		rows, e := tx.Query(ctx, `SELECT `+messageColumns+` FROM messenger_messages m WHERE m.channel_id=$1::uuid AND m.id=ANY($2::uuid[]) AND (NOT $3::boolean OR m.created_at >= $4) AND `+visibleMessageSQL("$5", "$3::boolean", "$4"), channel, ids, access.Visibility == "private", access.JoinedAt, cap.Subject)
		if e != nil {
			return e
		}
		seqs := make([]int64, 0, len(ids))
		for rows.Next() {
			m, x := scanMessage(rows, cap.Subject)
			if x != nil {
				rows.Close()
				return x
			}
			if m.AuthorID == cap.Subject || !validReceiptToken(key, cap, access.MembershipID, m, byID[m.ID]) {
				rows.Close()
				return ErrReceiptProof
			}
			seqs = append(seqs, m.Seq)
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return e
		}
		if len(seqs) != len(ids) {
			return errChannelNotFound
		}
		requested := sequenceRanges(seqs)
		if _, e = tx.Exec(ctx, `INSERT INTO messenger_receipt_checkpoints(membership_id,channel_id,account_id) VALUES($1,$2::uuid,$3) ON CONFLICT DO NOTHING`, access.MembershipID, channel, cap.Subject); e != nil {
			return e
		}
		var newDelivery, newRead string
		var at time.Time
		if e = tx.QueryRow(ctx, `SELECT ($2::int8multirange-delivered)::text,CASE WHEN $3::boolean THEN ($2::int8multirange-read_ranges)::text ELSE '{}' END,clock_timestamp() FROM messenger_receipt_checkpoints WHERE membership_id=$1 FOR UPDATE`, access.MembershipID, requested, read).Scan(&newDelivery, &newRead, &at); e != nil {
			return e
		}
		if newDelivery == "{}" && newRead == "{}" {
			return nil
		}
		if _, e = tx.Exec(ctx, `UPDATE messenger_receipt_checkpoints SET delivered=delivered+$2::int8multirange,read_ranges=read_ranges+$3::int8multirange WHERE membership_id=$1`, access.MembershipID, newDelivery, newRead); e != nil {
			return e
		}
		for _, change := range []struct{ state, ranges string }{{"delivered", newDelivery}, {"read", newRead}} {
			if change.ranges != "{}" {
				if _, e = tx.Exec(ctx, `INSERT INTO messenger_receipt_ranges(membership_id,state,ranges,acknowledged_at) VALUES($1,$2,$3::int8multirange,$4)`, access.MembershipID, change.state, change.ranges, at); e != nil {
					return e
				}
			}
		}
		changed = true
		return appendInteractionEvent(ctx, tx, channel, "receipt.advanced", ids)
	})
	return changed && err == nil, err
}

// A current member at send time is an expected recipient; a newly joined
// public member may later acknowledge old history but never changes the old
// expected denominator. Removed/disabled members do not prevent full status.
func (s Store) ReceiptStatus(ctx context.Context, account int64, channel string, ids []string, expectedMembership int64) ([]MessageStatus, int64, error) {
	out := make([]MessageStatus, 0, len(ids))
	if len(ids) == 0 {
		return out, expectedMembership, nil
	}
	if !validMessageIDs(ids) {
		return nil, 0, errChannelInput
	}
	var membership int64
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		access, e := messageChannelAccess(ctx, tx, account, channel, false)
		if e != nil {
			return e
		}
		membership = access.MembershipID
		if expectedMembership != 0 && expectedMembership != membership {
			return errChannelNotFound
		}
		rows, e := tx.Query(ctx, `SELECT m.id::text,m.message_seq,m.author_id,
   count(cm.id),count(cm.id) FILTER(WHERE r.delivered @> m.message_seq),count(cm.id) FILTER(WHERE r.read_ranges @> m.message_seq)
   FROM messenger_messages m
   LEFT JOIN messenger_channel_members cm ON cm.channel_id=m.channel_id AND cm.left_at IS NULL AND cm.account_id<>m.author_id AND cm.joined_at<=m.created_at AND (NOT $3::boolean OR m.thread_root_id IS NULL OR EXISTS(SELECT 1 FROM messenger_messages root WHERE root.id=m.thread_root_id AND root.created_at>=cm.joined_at))
    AND NOT EXISTS(SELECT 1 FROM messenger_identity_projection p WHERE p.aggregate_id='account:'||cm.account_id::text AND p.event_type='identity.account.disabled')
   LEFT JOIN messenger_receipt_checkpoints r ON r.membership_id=cm.id
   WHERE m.channel_id=$1::uuid AND m.id=ANY($2::uuid[]) AND (NOT $3::boolean OR m.created_at >= $4) AND `+visibleMessageSQL("$5", "$3::boolean", "$4")+` GROUP BY m.id`, channel, ids, access.Visibility == "private", access.JoinedAt, account)
		if e != nil {
			return e
		}
		index := map[string]int{}
		for rows.Next() {
			v := MessageStatus{ReceiptSummary: ReceiptSummary{Reactions: []ReactionSummary{}}}
			if e = rows.Scan(&v.MessageID, &v.sequence, &v.authorID, &v.ReceiptSummary.ExpectedRecipientCount, &v.ReceiptSummary.DeliveredCount, &v.ReceiptSummary.ReadCount); e != nil {
				rows.Close()
				return e
			}
			index[v.MessageID] = len(out)
			out = append(out, v)
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return e
		}
		if len(out) != len(ids) {
			return errChannelNotFound
		}
		rows, e = tx.Query(ctx, `SELECT x.message_id::text,x.emoji,count(*),bool_or(x.account_id=$3) FROM messenger_message_reactions x
   JOIN messenger_channel_members cm ON cm.id=x.membership_id AND cm.left_at IS NULL
   JOIN messenger_messages m ON m.id=x.message_id
   WHERE x.channel_id=$1::uuid AND x.message_id=ANY($2::uuid[]) AND (NOT $4::boolean OR m.created_at>=cm.joined_at)
   AND NOT EXISTS(SELECT 1 FROM messenger_identity_projection p WHERE p.aggregate_id='account:'||cm.account_id::text AND p.event_type='identity.account.disabled')
   GROUP BY x.message_id,x.emoji ORDER BY x.message_id,x.emoji`, channel, ids, account, access.Visibility == "private")
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			var r ReactionSummary
			if e = rows.Scan(&id, &r.Emoji, &r.Count, &r.Reacted); e != nil {
				return e
			}
			i, ok := index[id]
			if !ok {
				return errors.New("reaction scope mismatch")
			}
			out[i].ReceiptSummary.Reactions = append(out[i].ReceiptSummary.Reactions, r)
		}
		return rows.Err()
	})
	return out, membership, err
}
func (s Server) decorateMessages(ctx context.Context, cap platform.Capability, channel string, membership int64, messages []Message) error {
	if len(messages) == 0 {
		return nil
	}
	ids := make([]string, 0, len(messages))
	for _, m := range messages {
		ids = append(ids, m.ID)
	}
	statuses, member, err := s.Store.ReceiptStatus(ctx, cap.Subject, channel, ids, membership)
	if err != nil {
		return err
	}
	byID := map[string]ReceiptSummary{}
	for _, v := range statuses {
		byID[v.MessageID] = v.ReceiptSummary
	}
	for i := range messages {
		m := &messages[i]
		if err=projectChannelMentionRead(m,s.Store.Scope,false);err!=nil{return err}
		summary := byID[m.ID]
		m.ReceiptSummary = &summary
		if m.AuthorID != cap.Subject {
			m.ReceiptToken = receiptToken(s.ReceiptKey, cap, member, channel, m.ID, m.Seq)
		}
	}
	return nil
}
