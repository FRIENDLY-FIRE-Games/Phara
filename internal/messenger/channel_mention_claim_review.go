package messenger

// Review-only durable local dispatch admission. A claim is NOT permission to
// present a notification. No worker registers this code or sends any alert.
import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
)

const mentionReviewClaimTTL = 2 * time.Second
const mentionReviewIntentMaxAge = 5 * time.Second

type mentionReviewClaim struct {
	Binding    mentionReviewDispatchBinding
	LeaseID    string
	LeaseUntil time.Time
}

// readMentionReviewDispatchBinding accepts no caller-supplied recipient list.
// The caller is a future authenticated worker, not a browser or sender.
// Lock exact immutable intent and read DB clock; no re-enumeration.
func (s Store) readMentionReviewDispatchBinding(ctx context.Context, tx pgx.Tx, dispatchID, surface, currentIncarnation string) (mentionReviewDispatchBinding, time.Time, time.Time, error) {
	var d mentionReviewDispatchBinding
	var created, now time.Time
	d.DispatchID, d.Surface = dispatchID, surface
	if !platform.ValidID(dispatchID) || !platform.ValidID(currentIncarnation) || !platform.ValidID(s.Scope) || surface != "in-app" {
		return d, created, now, errMentionReviewUnavailable
	}
	k := &d.Key
	if e := tx.QueryRow(ctx, "SELECT scope::text,incarnation::text,channel_id::text,message_id::text,message_version,sender_id,recipient_id,membership_id,reasons,created_at,clock_timestamp() FROM messenger_channel_mention_review_intent WHERE dispatch_id=$1::uuid AND scope=$2::uuid AND incarnation=$3::uuid FOR UPDATE", dispatchID, s.Scope, currentIncarnation).Scan(&k.Scope, &k.Incarnation, &k.Channel, &k.Message, &k.MessageVersion, &k.Sender, &k.Recipient, &k.Membership, &d.Reasons, &created, &now); e != nil {
		return d, created, now, errMentionReviewUnavailable
	}
	if !mentionReviewAckMatches(d, d) {
		return d, created, now, errMentionReviewUnavailable
	}
	return d, created, now, nil
}

func mentionReviewFreshIntent(created, now time.Time) bool {
	return !created.IsZero() && !now.IsZero() && !created.After(now) && now.Sub(created) < mentionReviewIntentMaxAge
}

func mentionReviewClaimCurrent(claim mentionReviewClaim, expected mentionReviewDispatchBinding, now time.Time) bool {
	return mentionReviewAckMatches(expected, claim.Binding) && platform.ValidID(claim.LeaseID) && !now.IsZero() && now.Before(claim.LeaseUntil) && claim.LeaseUntil.Sub(now) <= mentionReviewClaimTTL
}

// Creates exactly one immutable lease for one existing intent+surface. If
// visibility is unknown/denied/expired, records terminal suppressed instead.
// False,nil means suppressed/already claimed, never a successful notification.
// Caller must COMMIT a nil result, INCLUDING false, in one transaction. No
// lease renewal/retry/catch-up; later owner denial must terminally suppress.
func (s Store) claimMentionReviewDispatch(ctx context.Context, tx pgx.Tx, dispatchID, surface, currentIncarnation string) (mentionReviewClaim, bool, error) {
	d, created, now, e := s.readMentionReviewDispatchBinding(ctx, tx, dispatchID, surface, currentIncarnation)
	if e != nil {
		return mentionReviewClaim{}, false, e
	}
	state := "pending"
	if !mentionReviewFreshIntent(created, now) || s.validateMentionReviewDispatchVisibility(ctx, tx, d.Key, currentIncarnation) != nil {
		state = "suppressed"
	}
	var fresh time.Time
	if e = tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&fresh); e != nil {
		return mentionReviewClaim{}, false, e
	}
	if !mentionReviewFreshIntent(created, fresh) {
		state = "suppressed"
	}
	if state == "suppressed" {
		// Existing pending claims are cancelled on a repeated denied check; never
		// resurrect terminal suppression or a consumed/app-accepted state.
		_, e = tx.Exec(ctx, "INSERT INTO messenger_channel_mention_review_dispatch(dispatch_id,surface,state) VALUES($1::uuid,$2,'suppressed') ON CONFLICT(dispatch_id,surface) DO UPDATE SET state='suppressed' WHERE messenger_channel_mention_review_dispatch.state='pending'", dispatchID, surface)
		return mentionReviewClaim{}, false, e
	}
	// No renewable lease. A stalled worker loses its only attempt, even if a
	// later worker arrives while audience/Quiet/DND have since changed.
	claim := mentionReviewClaim{Binding: d, LeaseID: platform.RandomID(), LeaseUntil: fresh.Add(mentionReviewClaimTTL)}
	tag, e := tx.Exec(ctx, "INSERT INTO messenger_channel_mention_review_dispatch(dispatch_id,surface,state,lease_id,lease_until) VALUES($1::uuid,$2,'pending',$3::uuid,$4) ON CONFLICT(dispatch_id,surface) DO NOTHING", dispatchID, surface, claim.LeaseID, claim.LeaseUntil)
	if e != nil {
		return mentionReviewClaim{}, false, e
	}
	if tag.RowsAffected() != 1 {
		// Expiry is terminal; no new offer on a delayed or crashed worker retry.
		_, e = tx.Exec(ctx, "UPDATE messenger_channel_mention_review_dispatch SET state='suppressed' WHERE dispatch_id=$1::uuid AND surface=$2 AND state='pending' AND (lease_until IS NULL OR lease_until<=$3)", dispatchID, surface, fresh)
		return mentionReviewClaim{}, false, e
	}
	return claim, true, nil
}

// Exact active lease and fresh recipient ACL are necessary but NOT sufficient
// for owner reserve/consume. No bool supplied by caller grants permission.
// A trusted owner oracle and authenticated final recipient ACK are still
// mandatory before adding any positive consumed/app-accepted transition.
func (s Store) recheckMentionReviewClaim(ctx context.Context, tx pgx.Tx, claim mentionReviewClaim, currentIncarnation string) (time.Time, error) {
	d, created, now, e := s.readMentionReviewDispatchBinding(ctx, tx, claim.Binding.DispatchID, claim.Binding.Surface, currentIncarnation)
	if e != nil || !mentionReviewClaimCurrent(claim, d, now) || !mentionReviewFreshIntent(created, now) {
		return time.Time{}, errMentionReviewUnavailable
	}
	var lease string
	var until time.Time
	if e = tx.QueryRow(ctx, "SELECT lease_id::text,lease_until FROM messenger_channel_mention_review_dispatch WHERE dispatch_id=$1::uuid AND surface=$2 AND state='pending' AND lease_id=$3::uuid AND lease_until>clock_timestamp() FOR UPDATE", d.DispatchID, d.Surface, claim.LeaseID).Scan(&lease, &until); e != nil || lease != claim.LeaseID || !until.Equal(claim.LeaseUntil) {
		return time.Time{}, errMentionReviewUnavailable
	}
	if e = s.validateMentionReviewDispatchVisibility(ctx, tx, d.Key, currentIncarnation); e != nil {
		return time.Time{}, errMentionReviewUnavailable
	}
	if e = tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&now); e != nil || !mentionReviewClaimCurrent(claim, d, now) || !mentionReviewFreshIntent(created, now) {
		return time.Time{}, errMentionReviewUnavailable
	}
	return now, nil
}

// Suppress only the exact existing lease, never caller-asserted permission or
// a different recipient/surface. Must commit independently if owner unknown,
// unreachable, denies, or receipt/current ACL fails. Cannot reopen later.
func (s Store) suppressMentionReviewClaim(ctx context.Context, tx pgx.Tx, claim mentionReviewClaim, currentIncarnation string) error {
	d, _, _, e := s.readMentionReviewDispatchBinding(ctx, tx, claim.Binding.DispatchID, claim.Binding.Surface, currentIncarnation)
	if e != nil || !mentionReviewAckMatches(d, claim.Binding) || !platform.ValidID(claim.LeaseID) {
		return errMentionReviewUnavailable
	}
	tag, e := tx.Exec(ctx, "UPDATE messenger_channel_mention_review_dispatch SET state='suppressed' WHERE dispatch_id=$1::uuid AND surface=$2 AND lease_id=$3::uuid AND lease_until=$4 AND state='pending'", d.DispatchID, d.Surface, claim.LeaseID, claim.LeaseUntil)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return errMentionReviewUnavailable
	}
	return nil
}

// Deliberately fail closed until the real independently authenticated owner
// reserve+consume receipt and final presentation protocol are integrated.
var errMentionReviewOwnerOracleRequired = errors.New("channel mention owner oracle required")
