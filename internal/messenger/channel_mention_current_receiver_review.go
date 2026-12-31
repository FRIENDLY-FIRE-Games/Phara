package messenger

// Review-only actual local current receiver lease. The signed owner socket
// proof is a prerequisite, never a delivery/ACK or app acceptance itself.
// This helper is not registered, invoked by ordinary startup, or exposed to
// the browser. The prior fixture uses the same local consumed check unchanged.
import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
	"phara/internal/presence"
	"phara/internal/quietdelivery"
	"time"
)

func (s Store) checkMentionReviewConsumed(ctx context.Context, tx pgx.Tx, claim mentionReviewClaim, inc string, digest [32]byte, optional mentionReviewOptionalAuthority) (time.Time, error) {
	d, created, now, e := s.readMentionReviewDispatchBinding(ctx, tx, claim.Binding.DispatchID, claim.Binding.Surface, inc)
	if e != nil || !mentionReviewClaimCurrent(claim, d, now) || !mentionReviewFreshIntent(created, now) || optional == nil {
		return time.Time{}, errMentionReviewOwnerOracleRequired
	}
	var found bool
	e = tx.QueryRow(ctx, "SELECT true FROM messenger_channel_mention_review_dispatch WHERE dispatch_id=$1::uuid AND surface=$2 AND state='consumed' AND lease_id=$3::uuid AND lease_until=$4 AND permit_digest=$5 AND lease_until>clock_timestamp() FOR UPDATE", d.DispatchID, d.Surface, claim.LeaseID, claim.LeaseUntil, digest[:]).Scan(&found)
	if e != nil || !found || s.validateMentionReviewDispatchVisibility(ctx, tx, d.Key, inc) != nil {
		return time.Time{}, errMentionReviewOwnerOracleRequired
	}
	decision, e := optional(ctx, tx, d)
	if e != nil || decision != presence.Allow {
		return time.Time{}, errMentionReviewOwnerOracleRequired
	}
	if e = tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&now); e != nil || !mentionReviewClaimCurrent(claim, d, now) || !mentionReviewFreshIntent(created, now) {
		return time.Time{}, errMentionReviewOwnerOracleRequired
	}
	return now, nil
}

type mentionEffectiveReceiverReview struct {
	store    Store
	receiver quietdelivery.Messenger
	lease    quietdelivery.ReceiverLease
	cap      platform.Capability
	snapshot quietdelivery.OwnerFenceSnapshot
	permit   quietdelivery.ConsumedPermitFence
	handoff  mentionReviewConsumedHandoff
	proof    presence.MentionCurrentSocketProof
}

func mentionCurrentSocketHandoffMatches(h mentionReviewConsumedHandoff, q presence.MentionCurrentSocketRequest, cap platform.Capability) bool {
	r := h.Receipt
	return q.Intent == mentionReviewPresenceIntent(h.Claim.Binding) && q.Permit == r.Permit && r.Operation == presence.NotificationConsume && q.WorkerLease == h.Claim.LeaseID && r.WorkerLease == h.Claim.LeaseID && q.ConsumeRequestID == r.RequestID && q.Intent.Surface == "in-app" && q.Permit.Revision.EffectiveGlobal > 0 && q.Permit.Revision.EffectiveRecipient > 0 && q.Matches(cap)
}

// Future actual socket adapter supplies the ordinary current ticket verifier
// and signed ticket, exact locally verified consumed worker receipt and
// owner-authenticated current socket proof. No independent caller-ready bool.
func (s Store) registerMentionEffectiveReceiverReview(ctx context.Context, h mentionReviewConsumedHandoff, keys presence.NotificationWorkerKeys, verifier platform.Verifier, ticket string, q presence.MentionCurrentSocketRequest, request, body, mac []byte, optional mentionReviewOptionalAuthority) (*mentionEffectiveReceiverReview, error) {
	now := time.Now()
	cap, e := verifier.Verify(ticket, now)
	ticketHash := sha256.Sum256([]byte(ticket))
	if e != nil || verifier.Scope != s.Scope || verifier.Audience != "messenger" || q.TicketDigest != hex.EncodeToString(ticketHash[:]) || s.DB == nil || s.Scope != q.Intent.Scope || !mentionCurrentSocketHandoffMatches(h, q, cap) || optional == nil {
		return nil, errMentionReviewOwnerOracleRequired
	}
	proof, e := presence.VerifyMentionCurrentSocketProof(keys, now, q, request, body, mac)
	if e != nil {
		return nil, e
	}
	if e = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		_, e := s.checkMentionReviewConsumed(ctx, tx, h.Claim, q.Intent.Incarnation, h.Digest, optional)
		return e
	}); e != nil {
		return nil, e
	}
	fc := quietdelivery.FenceContext{Scope: s.Scope, Incarnation: q.Intent.Incarnation}
	versions := quietdelivery.FenceVersions{Global: proof.EffectiveGlobal, Own: proof.EffectiveRecipient}
	out := &mentionEffectiveReceiverReview{store: s, receiver: quietdelivery.Messenger{DB: s.DB, Context: fc}, cap: cap, proof: proof, handoff: h, snapshot: quietdelivery.OwnerFenceSnapshot{Context: fc, RecipientID: cap.Subject, SessionID: cap.SessionID, SessionEpoch: cap.SessionEpoch, Versions: versions, ObservedAt: time.UnixMilli(proof.ObservedAt)}, permit: quietdelivery.ConsumedPermitFence{Context: fc, DispatchID: q.Intent.DispatchID, RecipientID: cap.Subject, SessionID: cap.SessionID, SessionEpoch: cap.SessionEpoch, Versions: versions, AuthorizedAt: time.UnixMilli(q.Permit.IssuedAt)}}
	out.lease, e = out.receiver.RegisterReceiver(ctx, cap, platform.RandomID(), proof.SocketBinding, out.snapshot, time.Now())
	if e != nil {
		return nil, e
	}
	if e = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error { return out.check(ctx, tx, optional) }); e != nil {
		_ = out.close(context.WithoutCancel(ctx))
		return nil, e
	}
	return out, nil
}

// Use the SAME local transaction before final acceptance CAS; its held
// receiver/context locks serialize with received durable cancellation. Actual
// owner-signed admit/ACK and same socket app callback still mandatory.
func (r *mentionEffectiveReceiverReview) check(ctx context.Context, tx pgx.Tx, optional mentionReviewOptionalAuthority) error {
	if r == nil || tx == nil || r.lease.ConnectionID != r.proof.SocketBinding {
		return errMentionReviewOwnerOracleRequired
	}
	now, e := r.store.checkMentionReviewConsumed(ctx, tx, r.handoff.Claim, r.proof.Incarnation, r.handoff.Digest, optional)
	if e != nil {
		return e
	}
	return r.receiver.CheckActivityFenceTx(ctx, tx, r.lease, r.cap, r.snapshot, r.permit, now)
}
func (r *mentionEffectiveReceiverReview) close(parent context.Context) error {
	if r == nil {
		return errMentionReviewOwnerOracleRequired
	}
	ctx, cancel := context.WithTimeout(parent, time.Second)
	defer cancel()
	return r.receiver.CloseReceiver(ctx, r.lease)
}
