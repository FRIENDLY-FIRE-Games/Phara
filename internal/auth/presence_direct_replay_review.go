package auth

import (
	"context"
	"github.com/jackc/pgx/v5"
	"phara/internal/presence"
	"time"
)

// Called inside the same actual current-human owner projection transaction,
// after scope/incarnation/viewer/target and exact signed ticket checks. Budget
// owner row serializes same-viewer concurrent requests; no global population.
func lockPresenceDirectReplayReview(ctx context.Context, tx pgx.Tx, q presence.DirectRequest, now time.Time) error {
	if q.ExpiresAt <= now.UnixMilli() {
		return presence.ErrProjection
	}
	tag, e := tx.Exec(ctx, `INSERT INTO phara_presence_review_direct_budget(incarnation,viewer_id,window_start,count) VALUES($1::uuid,$2,$3,1) ON CONFLICT(incarnation,viewer_id) DO UPDATE SET window_start=CASE WHEN phara_presence_review_direct_budget.window_start<=$3::timestamptz-interval '1 minute' THEN $3 ELSE phara_presence_review_direct_budget.window_start END,count=CASE WHEN phara_presence_review_direct_budget.window_start<=$3::timestamptz-interval '1 minute' THEN 1 ELSE phara_presence_review_direct_budget.count+1 END WHERE phara_presence_review_direct_budget.window_start<=$3::timestamptz-interval '1 minute' OR phara_presence_review_direct_budget.count<20`, q.Incarnation, q.Viewer, now)
	if e != nil || tag.RowsAffected() != 1 {
		return presence.ErrProjection
	}
	if _, e = tx.Exec(ctx, `DELETE FROM phara_presence_review_direct_requests WHERE viewer_id=$1 AND expires_at<=$2`, q.Viewer, now); e != nil {
		return e
	}
	tag, e = tx.Exec(ctx, `INSERT INTO phara_presence_review_direct_requests(incarnation,request_id,viewer_id,expires_at) VALUES($1::uuid,$2::uuid,$3,$4) ON CONFLICT DO NOTHING`, q.Incarnation, q.ID, q.Viewer, time.UnixMilli(q.ExpiresAt))
	if e != nil || tag.RowsAffected() != 1 {
		return presence.ErrProjection
	}
	return nil
}
