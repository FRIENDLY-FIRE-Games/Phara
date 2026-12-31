package messenger

import (
	"context"
	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
	"time"
)

// Review-only worker poll of committed outbox, never a sender/client target
// list. Wake is a hint; actual durable selection uses one oldest unclaimed
// in-app intent, exact scope/incarnation and DB wall clock, with SKIP LOCKED.
func (s Store) claimNextMentionReviewInAppSince(ctx context.Context, tx pgx.Tx, inc string, floor time.Time) (mentionReviewClaim, bool, error) {
	if !platform.ValidID(s.Scope) || !platform.ValidID(inc) || floor.IsZero() {
		return mentionReviewClaim{}, false, errMentionReviewUnavailable
	}
	var dispatch string
	e := tx.QueryRow(ctx, "SELECT i.dispatch_id::text FROM messenger_channel_mention_review_intent i WHERE i.scope=$1::uuid AND i.incarnation=$2::uuid AND i.created_at>clock_timestamp()-make_interval(secs=>$3) AND i.created_at>=$4 AND NOT EXISTS(SELECT 1 FROM messenger_channel_mention_review_dispatch d WHERE d.dispatch_id=i.dispatch_id AND d.surface='in-app') ORDER BY i.created_at,i.dispatch_id LIMIT 1 FOR UPDATE OF i SKIP LOCKED", s.Scope, inc, mentionReviewIntentMaxAge.Seconds(), floor).Scan(&dispatch)
	if e == pgx.ErrNoRows {
		return mentionReviewClaim{}, false, nil
	}
	if e != nil {
		return mentionReviewClaim{}, false, e
	}
	return s.claimMentionReviewDispatch(ctx, tx, dispatch, "in-app", inc)
}
