package messenger

// Review-only, unregistered commit/outbox helpers. No actual owner projection
// route, dispatch worker, ordinary Store call, schema registration or delivery.
import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"phara/internal/platform"
	"phara/internal/presence"
)

const mentionReviewAudienceLifetime = 2 * time.Second

var errMentionReviewUnavailable = errors.New("channel mention review unavailable")

type mentionReviewMember = presence.ChannelMentionAudienceMember
type mentionReviewOwnerEntry = presence.ChannelMentionAudienceEntry
type mentionReviewAudienceBinding = presence.ChannelMentionAudienceBinding
type mentionReviewOwnerPayload = presence.ChannelMentionAudiencePayload
type mentionReviewSignedOwner = presence.ChannelMentionAudienceProof
type mentionReviewVerifiedOwner struct{ payload mentionReviewOwnerPayload }

func mentionReviewMembersValid(members []mentionReviewMember) bool {
	if len(members) == 0 || len(members) > maxMemberIDs {
		return false
	}
	var prior int64
	seenIntervals := map[int64]bool{}
	for _, m := range members {
		if m.Account <= prior || m.Account > maxSafeSequence || m.Membership <= 0 || m.Membership > maxSafeSequence || seenIntervals[m.Membership] {
			return false
		}
		prior = m.Account
		seenIntervals[m.Membership] = true
	}
	return true
}
func verifyMentionReviewOwner(expected mentionReviewAudienceBinding, proof mentionReviewSignedOwner, keys map[string]ed25519.PublicKey, now time.Time, needOnline bool) (mentionReviewVerifiedOwner, error) {
	var p mentionReviewOwnerPayload
	if !platform.ValidID(expected.Scope) || !platform.ValidID(expected.Incarnation) || !platform.ValidID(expected.Channel) || !platform.ValidID(expected.Session) || !platform.ValidID(expected.Challenge) || !platform.ValidID(expected.ClientMessageID) ||
		expected.ChannelVersion <= 0 || expected.ChannelVersion > maxSafeSequence || expected.Viewer <= 0 || expected.Viewer > maxSafeSequence || expected.SessionEpoch <= 0 || expected.SessionEpoch > maxSafeSequence || expected.Kinds < 1 || expected.Kinds > 3 || needOnline != (expected.Kinds&mentionReviewHere != 0) || !mentionReviewMembersValid(expected.Members) || needOnline && len(expected.Members)>presence.ChannelMentionHereMax ||
		now.IsZero() || len(proof.Body) == 0 || len(proof.Body) > 160*1024 || len(proof.Signature) != ed25519.SignatureSize ||
		!platform.DecodeStrictJSON(proof.Body, &p) {
		return mentionReviewVerifiedOwner{}, errMentionReviewUnavailable
	}
	key := keys[p.KeyID]
	canonical, err := json.Marshal(p)
	if err != nil || !bytes.Equal(canonical, proof.Body) || len(key) != ed25519.PublicKeySize || bytes.Equal(key,make([]byte,ed25519.PublicKeySize)) || !platform.ValidKeyID(p.KeyID) ||
		!ed25519.Verify(key, proof.Body, proof.Signature) ||
		p.Domain != "phara-channel-mention-audience-review-v1" || p.Scope != expected.Scope || p.Incarnation != expected.Incarnation ||
		p.Channel != expected.Channel || p.ChannelVersion != expected.ChannelVersion || p.Viewer != expected.Viewer || p.Session != expected.Session ||
		p.SessionEpoch != expected.SessionEpoch || p.Challenge != expected.Challenge || p.ClientMessageID != expected.ClientMessageID || p.Kinds != expected.Kinds ||
		p.IssuedAtMs <= 0 || p.IssuedAtMs > now.UnixMilli() || now.UnixMilli()-p.IssuedAtMs >= mentionReviewAudienceLifetime.Milliseconds() ||
		p.ExpiresAtMs <= now.UnixMilli() || p.ExpiresAtMs-p.IssuedAtMs > mentionReviewAudienceLifetime.Milliseconds() ||
		len(p.Entries) != len(expected.Members) {
		return mentionReviewVerifiedOwner{}, errMentionReviewUnavailable
	}
	foundViewer := false
	for i, entry := range p.Entries {
		m := expected.Members[i]
		if entry.Account != m.Account || entry.Membership != m.Membership {
			return mentionReviewVerifiedOwner{}, errMentionReviewUnavailable
		}
		switch entry.Status {
		case "online", "away", "dnd":
			if !entry.ActiveHuman {
				return mentionReviewVerifiedOwner{}, errMentionReviewUnavailable
			}
		case "offline":
		case "unknown":
			if needOnline && entry.ActiveHuman {
				return mentionReviewVerifiedOwner{}, errMentionReviewUnavailable
			}
		default:
			return mentionReviewVerifiedOwner{}, errMentionReviewUnavailable
		}
		if entry.Account == expected.Viewer {
			foundViewer = entry.ActiveHuman
		}
	}
	if !foundViewer {
		return mentionReviewVerifiedOwner{}, errMentionReviewUnavailable
	}
	return mentionReviewVerifiedOwner{payload: p}, nil
}

const (
	mentionReviewAll    int16 = presence.MentionReasonAll
	mentionReviewHere   int16 = presence.MentionReasonHere
	mentionReviewPerson int16 = presence.MentionReasonPerson
)

type mentionReviewIntentKey struct {
	Scope, Incarnation, Channel, Message          string
	MessageVersion, Sender, Recipient, Membership int64
}
type mentionReviewIntent struct {
	Key        mentionReviewIntentKey
	Reasons    int16
	DispatchID string
}

func mentionReviewKinds(body MessageBody) (all, here bool, err error) {
	if !body.channelMentionReview || len(body.ChannelMentions) == 0 {
		return false, false, errMentionReviewUnavailable
	}
	for _, ref := range body.ChannelMentions {
		if ref.Scope != body.scope {
			return false, false, errMentionReviewUnavailable
		}
		switch ref.Kind {
		case "all":
			all = true
		case "here":
			here = true
		default:
			return false, false, errMentionReviewUnavailable
		}
	}
	return all, here, nil
}
func buildMentionReviewIntents(body MessageBody, owner mentionReviewVerifiedOwner, message Message, visible []mentionReviewMember) ([]mentionReviewIntent, error) {
	p := owner.payload
	all, here, err := mentionReviewKinds(body)
	if err != nil || p.Scope != body.scope || p.Channel != message.ChannelID || p.Viewer != message.AuthorID || p.ClientMessageID != message.ClientMessageID ||
		!platform.ValidID(message.ID) || message.Version != 1 || len(visible) > maxMemberIDs {
		return nil, errMentionReviewUnavailable
	}
	var kinds int16
	if all {
		kinds |= mentionReviewAll
	}
	if here {
		kinds |= mentionReviewHere
	}
	if kinds != p.Kinds {
		return nil, errMentionReviewUnavailable
	}
	entries := make(map[int64]mentionReviewOwnerEntry, len(p.Entries))
	for _, e := range p.Entries {
		entries[e.Account] = e
	}
	explicit := map[int64]bool{}
	for _, ref := range body.Mentions {
		if ref.Scope != p.Scope {
			return nil, errMentionReviewUnavailable
		}
		explicit[ref.AccountID] = true
	}
	var result []mentionReviewIntent
	var previous int64
	for _, m := range visible {
		e, ok := entries[m.Account]
		if !ok || m.Account <= previous || e.Membership != m.Membership {
			return nil, errMentionReviewUnavailable
		}
		previous = m.Account
		if m.Account == p.Viewer || !e.ActiveHuman {
			continue
		}
		var reasons int16
		if all {
			reasons |= mentionReviewAll
		}
		if here && e.Status == "online" {
			reasons |= mentionReviewHere
		}
		if explicit[m.Account] {
			reasons |= mentionReviewPerson
		}
		if reasons != 0 {
			result = append(result, mentionReviewIntent{Key: mentionReviewIntentKey{
				Scope: p.Scope, Incarnation: p.Incarnation, Channel: p.Channel, Message: message.ID,
				MessageVersion: message.Version, Sender: message.AuthorID, Recipient: m.Account, Membership: m.Membership,
			}, Reasons: reasons, DispatchID: platform.RandomID()})
		}
	}
	return result, nil
}

func readMentionReviewMembers(ctx context.Context, tx pgx.Tx, channel, message string) ([]mentionReviewMember, error) {
	query := "SELECT cm.account_id,cm.id FROM messenger_channel_members cm WHERE cm.channel_id=$1::uuid AND cm.left_at IS NULL ORDER BY cm.account_id LIMIT 1001"
	args := []any{channel}
	if message != "" {
		// Exact actual existing message visibility predicate, including private
		// join cutoff and reader/root hides, not just channel membership.
		query = "SELECT cm.account_id,cm.id FROM messenger_channel_members cm JOIN messenger_channels c ON c.id=cm.channel_id JOIN messenger_messages m ON m.channel_id=c.id AND m.id=$2::uuid WHERE cm.channel_id=$1::uuid AND cm.left_at IS NULL AND c.archived_at IS NULL AND (c.visibility<>'private' OR m.created_at>=cm.joined_at) AND " +
			visibleMessageSQL("cm.account_id", "(c.visibility='private')", "cm.joined_at") + " ORDER BY cm.account_id LIMIT 1001"
		args = append(args, message)
	}
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []mentionReviewMember
	for rows.Next() {
		var m mentionReviewMember
		if err = rows.Scan(&m.Account, &m.Membership); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if len(out) > maxMemberIDs || len(out) > 0 && !mentionReviewMembersValid(out) {
		return nil, errMentionReviewUnavailable
	}
	return out, nil
}

// Review-only actual transaction seam. The caller must be an eventual server
// path that already returned existingMessage on exact idempotent retry, then
// inserted the new message and event in the same tx. Never register until
// separate owner authority + delivery ACK gates have passed.
func (s Store) commitChannelMentionReview(ctx context.Context, tx pgx.Tx, cap platform.Capability, message Message, body MessageBody, composedBody bool,
	expected mentionReviewAudienceBinding, proof mentionReviewSignedOwner, keys map[string]ed25519.PublicKey) error {
	access, err := messageChannelAccess(ctx, tx, cap.Subject, message.ChannelID, true)
	if err != nil {
		return err
	}
	if err = s.checkActionSession(ctx, tx, cap); err != nil {
		return err
	}
	channel, err := memberChannel(ctx, tx, cap.Subject, message.ChannelID)
	if err != nil {
		return err
	}
	if !cap.Has("messenger:access") || !channelMentionReviewEligible(body, channel, s.Scope, true, composedBody) ||
		expected.Scope != s.Scope || expected.Channel != channel.ID || expected.ChannelVersion != channel.Version ||
		expected.Viewer != cap.Subject || expected.Session != cap.SessionID || expected.SessionEpoch != cap.SessionEpoch || expected.ClientMessageID != message.ClientMessageID ||
		channel.Version != access.ChannelVersion {
		return errMentionReviewUnavailable
	}
	actual, err := actionVisible(ctx, tx, cap.Subject, channel.ID, message.ID, access, false)
	if err != nil {
		return err
	}
	actualBody, err := normalizeChannelMentionReviewBody(actual.Body, s.Scope)
	if err != nil || actualBody.RequestHash() != body.RequestHash() || actual.AuthorID != cap.Subject ||
		actual.Version != 1 || actual.Version != message.Version || actual.ClientMessageID != message.ClientMessageID {
		return errMentionReviewUnavailable
	}
	members, err := readMentionReviewMembers(ctx, tx, channel.ID, "")
	if err != nil || !slices.Equal(members, expected.Members) {
		return errMentionReviewUnavailable
	}
	all, here, err := mentionReviewKinds(body)
	if err != nil {
		return err
	}
	var now time.Time
	if err = tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&now); err != nil {
		return err
	}
	var kinds int16
	if all {
		kinds |= mentionReviewAll
	}
	if here {
		kinds |= mentionReviewHere
	}
	if kinds != expected.Kinds {
		return errMentionReviewUnavailable
	}
	owner, err := verifyMentionReviewOwner(expected, proof, keys, now, here)
	if err != nil {
		return err
	}
	visible, err := readMentionReviewMembers(ctx, tx, channel.ID, actual.ID)
	if err != nil {
		return err
	}
	intents, err := buildMentionReviewIntents(body, owner, actual, visible)
	if err != nil {
		return err
	}
	// Rate reservation and intent rows are deliberately in the same tx. Only
	// The durable review tables were registered by M010; ordinary callers never write them.
	if err = reserveMentionReviewRate(ctx, tx, expected, now); err != nil {
		return err
	}
	if err = insertMentionReviewIntents(ctx, tx, intents); err != nil {
		return err
	}
	// Recheck bounded current proof after writing; expiry rolls back.
	var after time.Time
	if err = tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&after); err != nil {
		return err
	}
	if _, err = verifyMentionReviewOwner(expected, proof, keys, after, here); err != nil {
		return err
	}
	return s.checkActionSession(ctx, tx, cap)
}

func reserveMentionReviewRate(ctx context.Context, tx pgx.Tx, b mentionReviewAudienceBinding, now time.Time) error {
	// Provisional review bounds: global five/5 min and channel one/30 sec.
	// Fixed lock order global then specific. Not a user permission or setting.
	for _, bucket := range []struct {
		key            string
		seconds, limit int
	}{{"global", 300, 5}, {b.Channel, 30, 1}} {
		var count int
		err := tx.QueryRow(ctx, "INSERT INTO messenger_channel_mention_review_rate(scope,incarnation,author_id,bucket,window_started,last_at,count) VALUES($1::uuid,$2::uuid,$3,$4,$5,$5,1) ON CONFLICT(scope,incarnation,author_id,bucket) DO UPDATE SET window_started=CASE WHEN messenger_channel_mention_review_rate.window_started+make_interval(secs=>$6)<=$5 THEN $5 ELSE messenger_channel_mention_review_rate.window_started END,last_at=$5,count=CASE WHEN messenger_channel_mention_review_rate.window_started+make_interval(secs=>$6)<=$5 THEN 1 ELSE messenger_channel_mention_review_rate.count+1 END WHERE messenger_channel_mention_review_rate.last_at<=$5 AND (messenger_channel_mention_review_rate.window_started+make_interval(secs=>$6)<=$5 OR messenger_channel_mention_review_rate.count<$7) RETURNING count",
			b.Scope, b.Incarnation, b.Viewer, bucket.key, now, float64(bucket.seconds), bucket.limit).Scan(&count)
		if err != nil || count < 1 || count > bucket.limit {
			return errMentionReviewUnavailable
		}
	}
	return nil
}
func insertMentionReviewIntents(ctx context.Context, tx pgx.Tx, intents []mentionReviewIntent) error {
	if len(intents) > maxMemberIDs {
		return errMentionReviewUnavailable
	}
	if len(intents) == 0 {
		return nil
	}
	rows := make([][]any, 0, len(intents))
	for _, i := range intents {
		k := i.Key
		var scope, incarnation, channel, message, dispatch pgtype.UUID
		targets := []*pgtype.UUID{&scope, &incarnation, &channel, &message, &dispatch}
		for j, value := range []string{k.Scope, k.Incarnation, k.Channel, k.Message, i.DispatchID} {
			if !platform.ValidID(value) || targets[j].Scan(value) != nil {
				return errMentionReviewUnavailable
			}
		}
		rows = append(rows, []any{scope, incarnation, channel, message, k.MessageVersion, k.Sender, k.Recipient, k.Membership, i.Reasons, dispatch})
	}
	n, err := tx.CopyFrom(ctx, pgx.Identifier{"messenger_channel_mention_review_intent"}, []string{"scope", "incarnation", "channel_id", "message_id", "message_version", "sender_id", "recipient_id", "membership_id", "reasons", "dispatch_id"}, pgx.CopyFromRows(rows))
	if err != nil || n != int64(len(rows)) {
		return errMentionReviewUnavailable
	}
	return nil
}

// Delivery worker may only recheck the immutable selected recipient. This is
// insufficient to notify: current signed owner permit/consume/ACK still required.
func (s Store) validateMentionReviewDispatchVisibility(ctx context.Context, tx pgx.Tx, key mentionReviewIntentKey, currentIncarnation string) error {
	if key.Scope != s.Scope || key.Incarnation != currentIncarnation || !platform.ValidID(currentIncarnation) || key.Sender <= 0 || key.Recipient <= 0 || key.Recipient == key.Sender || key.Membership <= 0 || key.MessageVersion != 1 {
		return errMentionReviewUnavailable
	}
	access, err := messageChannelAccess(ctx, tx, key.Recipient, key.Channel, false)
	if err != nil || access.MembershipID != key.Membership {
		return errMentionReviewUnavailable
	}
	message, err := actionVisible(ctx, tx, key.Recipient, key.Channel, key.Message, access, false)
	if err != nil || message.Version != key.MessageVersion || message.AuthorID != key.Sender {
		return errMentionReviewUnavailable
	}
	return nil
}

type mentionReviewDispatchBinding struct {
	Key                 mentionReviewIntentKey
	DispatchID, Surface string
	Reasons             int16
}

// Exact comparison only, not a trusted ACK/authentication. The separate owner
// permit adapter must authenticate current revisions and recipient before any CAS.
func mentionReviewAckMatches(expected, observed mentionReviewDispatchBinding) bool {
	k := expected.Key
	return expected == observed && platform.ValidID(expected.DispatchID) && expected.Reasons >= 1 && expected.Reasons <= 7 && platform.ValidID(k.Scope) && platform.ValidID(k.Incarnation) && platform.ValidID(k.Channel) && platform.ValidID(k.Message) && k.MessageVersion == 1 && k.Sender > 0 && k.Recipient > 0 && k.Recipient != k.Sender && k.Membership > 0 &&
		expected.Surface == "in-app"
}
