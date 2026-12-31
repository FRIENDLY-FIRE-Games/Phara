package auth

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
	"phara/internal/presence"
)

// Private owner half of future signed notification permit. Recipient need not
// be logged in for other existing notification surfaces; the actual current
// human account is locked, and owner DND choice/version is read under that lock.
// A real quiet/legacy preferences/membership worker authority adapter is still
// required before minting permits; this deliberately does not mint one.
type presenceNotificationAuthority struct {
	settings        presence.Settings
	status          presence.BaseStatus
	accountRevision int64
	now             time.Time
}

func lockPresenceNotificationRevisionReview(ctx context.Context, tx pgx.Tx, in presence.NotificationIntent) (presenceNotificationAuthority, error) {
	var out presenceNotificationAuthority
	var scope, inc string
	if !platform.ValidID(in.Scope) || !platform.ValidID(in.Incarnation) || in.Recipient <= 0 {
		return out, presence.ErrProjection
	}
	if e := tx.QueryRow(ctx, `SELECT p.server_scope::text,e.incarnation::text FROM phara_platform_config p CROSS JOIN phara_presence_review_epoch e WHERE p.singleton AND e.singleton AND e.phase='open' FOR SHARE OF p,e`).Scan(&scope, &inc); e != nil {
		return out, e
	}
	if scope != in.Scope || inc != in.Incarnation {
		return out, presence.ErrProjection
	}
	var id int64
	if e := tx.QueryRow(ctx, `SELECT a.id FROM phara_accounts a WHERE a.id=$1 AND a.activated_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id) FOR SHARE OF a`, in.Recipient).Scan(&id); e != nil {
		return out, e
	}
	// Missing owner choice/revision remains unknown, NOT an implicit allow.
	if e := tx.QueryRow(ctx, `SELECT mode,COALESCE(label_id::text,''),version,availability_revision FROM phara_presence_review_choices WHERE account_id=$1 FOR SHARE`, id).Scan(&out.settings.Mode, &out.settings.LabelID, &out.settings.Version, &out.settings.AvailabilityRevision); e != nil {
		return out, e
	}
	if e := tx.QueryRow(ctx, `SELECT version FROM phara_platform_aggregate_versions WHERE aggregate_id='account:'||$1::bigint::text FOR SHARE`, id).Scan(&out.accountRevision); e != nil {
		return out, e
	}
	if e := tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&out.now); e != nil {
		return out, e
	}
	var live, unboundLive, active bool
	if e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM phara_presence_review_leases l JOIN phara_presence_review_connection_handles h ON h.lease_id=l.id JOIN phara_web_sessions w ON w.account_id=l.account_id AND w.platform_session_id=l.session_id AND w.platform_session_epoch=l.session_epoch WHERE l.account_id=$1 AND l.incarnation=$2::uuid AND l.expires_at>$3 AND w.expires_at>$3),EXISTS(SELECT 1 FROM phara_presence_review_leases l JOIN phara_web_sessions w ON w.account_id=l.account_id AND w.platform_session_id=l.session_id AND w.platform_session_epoch=l.session_epoch WHERE l.account_id=$1 AND l.incarnation=$2::uuid AND l.expires_at>$3 AND w.expires_at>$3 AND NOT EXISTS(SELECT 1 FROM phara_presence_review_connection_handles h WHERE h.lease_id=l.id)),EXISTS(SELECT 1 FROM phara_presence_review_activity a WHERE a.account_id=$1 AND a.incarnation=$2::uuid AND a.last_activity<=$3 AND a.last_activity>$3::timestamptz-interval '5 minutes')`, id, inc, out.now).Scan(&live, &unboundLive, &active); e != nil {
		return out, e
	}
	if out.settings.Version < 1 || out.settings.AvailabilityRevision < 1 || out.settings.AvailabilityRevision > out.settings.Version || out.accountRevision < 1 {
		return presenceNotificationAuthority{}, presence.ErrProjection
	}
	out.status = presenceReviewStatus(out.settings.Mode, live, active)
	if !live && unboundLive {
		out.status = presence.BaseStatus("")
	} // unknown for here-only, never infer online
	return out, nil
}
