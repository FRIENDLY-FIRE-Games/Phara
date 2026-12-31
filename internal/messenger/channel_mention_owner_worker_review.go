package messenger

// Review-only worker boundary. No registered transport, preferences authority,
// recipient device key, real notification sender or positive presentation.
import (
	"context"
	"crypto/sha256"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/presence"
)

type mentionReviewOwnerRequest struct {
	q         presence.NotificationWorkerRequest
	body, mac []byte
}
type mentionReviewOwnerResponse struct {
	body, mac []byte
}

// Only a future trusted server owner can supply existing optional preference.
// Missing/unknown/deny must suppress; the synthetic tagged fixture is the only
// current caller. No client-supplied preference parameter or default allow.
type mentionReviewOptionalAuthority func(context.Context, pgx.Tx, mentionReviewDispatchBinding) (presence.Decision, error)

func mentionReviewPresenceIntent(d mentionReviewDispatchBinding) presence.NotificationIntent {
	k := d.Key
	return presence.NotificationIntent{Scope: k.Scope, Incarnation: k.Incarnation, Channel: k.Channel, Message: k.Message, MessageVersion: k.MessageVersion, Sender: k.Sender, Recipient: k.Recipient, Membership: k.Membership, DispatchID: d.DispatchID, Surface: d.Surface, Reasons: d.Reasons}
}

func (s Store) buildMentionReviewOwnerRequest(ctx context.Context, tx pgx.Tx, claim mentionReviewClaim, inc string, keys presence.NotificationWorkerKeys, op, permit string, readOptional mentionReviewOptionalAuthority) (mentionReviewOwnerRequest, error) {
	now, e := s.recheckMentionReviewClaim(ctx, tx, claim, inc)
	if e != nil || readOptional == nil {
		return mentionReviewOwnerRequest{}, errMentionReviewOwnerOracleRequired
	}
	existing, e := readOptional(ctx, tx, claim.Binding)
	if e != nil || existing != presence.Allow {
		return mentionReviewOwnerRequest{}, errMentionReviewOwnerOracleRequired
	}
	now, e = s.recheckMentionReviewClaim(ctx, tx, claim, inc)
	if e != nil {
		return mentionReviewOwnerRequest{}, e
	}
	q, body, mac, e := presence.SignNotificationWorkerRequest(keys, now, op, mentionReviewPresenceIntent(claim.Binding), claim.LeaseID, permit, presence.Allow, existing, claim.LeaseUntil)
	if e != nil {
		return mentionReviewOwnerRequest{}, e
	}
	return mentionReviewOwnerRequest{q, body, mac}, nil
}

func verifyMentionReviewReceipt(keys presence.NotificationWorkerKeys, now time.Time, claim mentionReviewClaim, op string, req mentionReviewOwnerRequest, response mentionReviewOwnerResponse) (presence.NotificationWorkerReceipt, error) {
	if !mentionReviewClaimCurrent(claim, claim.Binding, now) || req.q.Operation != op || req.q.Intent != mentionReviewPresenceIntent(claim.Binding) || req.q.WorkerLease != claim.LeaseID || req.q.ExistingNotification != presence.Allow || req.q.Access != presence.Allow || req.q.ExpiresAt > claim.LeaseUntil.UnixMilli() {
		return presence.NotificationWorkerReceipt{}, errMentionReviewOwnerOracleRequired
	}
	q, e := presence.VerifyNotificationWorkerRequest(keys, now, req.body, req.mac)
	if e != nil || q != req.q {
		return presence.NotificationWorkerReceipt{}, errMentionReviewOwnerOracleRequired
	}
	r, e := presence.VerifyNotificationWorkerReceipt(keys, now, q, req.body, response.body, response.mac)
	if e != nil || r.Permit.ExpiresAt > claim.LeaseUntil.UnixMilli() {
		return presence.NotificationWorkerReceipt{}, errMentionReviewOwnerOracleRequired
	}
	return r, nil
}

// Durable local consumed state can only follow exact signed owner reserve
// AND consume responses, same permit/revisions and current local ACL/lease.
// This is not a final presentation decision. No user/transport side effect.
func (s Store) consumeMentionReviewClaim(ctx context.Context, tx pgx.Tx, claim mentionReviewClaim, inc string, keys presence.NotificationWorkerKeys, reserveReq mentionReviewOwnerRequest, reserveRes mentionReviewOwnerResponse, consumeReq mentionReviewOwnerRequest, consumeRes mentionReviewOwnerResponse, readOptional mentionReviewOptionalAuthority) ([32]byte, error) {
	var zero [32]byte
	now, e := s.recheckMentionReviewClaim(ctx, tx, claim, inc)
	if e != nil || readOptional == nil {
		return zero, errMentionReviewOwnerOracleRequired
	}
	existing, e := readOptional(ctx, tx, claim.Binding)
	if e != nil || existing != presence.Allow {
		return zero, errMentionReviewOwnerOracleRequired
	}
	now, e = s.recheckMentionReviewClaim(ctx, tx, claim, inc)
	if e != nil {
		return zero, e
	}
	r, e := verifyMentionReviewReceipt(keys, now, claim, presence.NotificationReserve, reserveReq, reserveRes)
	if e != nil {
		return zero, e
	}
	c, e := verifyMentionReviewReceipt(keys, now, claim, presence.NotificationConsume, consumeReq, consumeRes)
	if e != nil || c.Permit != r.Permit || consumeReq.q.PermitID != r.Permit.ID || consumeReq.q.ID == reserveReq.q.ID {
		return zero, errMentionReviewOwnerOracleRequired
	}
	// Bind both exact signed response bytes to stored digest; no request body,
	// user content, account policy or secret is persisted.
	h := sha256.New()
	h.Write([]byte("phara-mention-review-consumed-owner-v1\x00"))
	h.Write(consumeRes.mac)
	h.Write(consumeRes.body)
	var digest [32]byte
	copy(digest[:], h.Sum(nil))
	tag, e := tx.Exec(ctx, "UPDATE messenger_channel_mention_review_dispatch SET state='consumed',permit_digest=$5 WHERE dispatch_id=$1::uuid AND surface=$2 AND lease_id=$3::uuid AND lease_until=$4 AND lease_until>clock_timestamp() AND state='pending' AND permit_digest IS NULL", claim.Binding.DispatchID, claim.Binding.Surface, claim.LeaseID, claim.LeaseUntil, digest[:])
	if e != nil || tag.RowsAffected() != 1 {
		return zero, errMentionReviewOwnerOracleRequired
	}
	return digest, nil
}

// Until the required post-consume owner/device final authority exists, even
// authentic consumption is terminally closed without presentation. A raw
// client ACK cannot turn this state into presented or a delivered receipt.
func (s Store) closeMentionReviewConsumed(ctx context.Context, tx pgx.Tx, claim mentionReviewClaim, inc string, digest [32]byte) error {
	d, _, _, e := s.readMentionReviewDispatchBinding(ctx, tx, claim.Binding.DispatchID, claim.Binding.Surface, inc)
	if e != nil || !mentionReviewAckMatches(d, claim.Binding) {
		return errMentionReviewOwnerOracleRequired
	}
	tag, e := tx.Exec(ctx, "UPDATE messenger_channel_mention_review_dispatch SET state='suppressed' WHERE dispatch_id=$1::uuid AND surface=$2 AND lease_id=$3::uuid AND lease_until=$4 AND permit_digest=$5 AND state='consumed'", d.DispatchID, d.Surface, claim.LeaseID, claim.LeaseUntil, digest[:])
	if e != nil || tag.RowsAffected() != 1 {
		return errMentionReviewOwnerOracleRequired
	}
	return nil
}
