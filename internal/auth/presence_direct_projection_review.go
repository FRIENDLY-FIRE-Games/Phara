package auth

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
	"phara/internal/presence"
)

// Unregistered owner-side private projection. The only inter-service audience
// authority is the dedicated trusted Messenger signature over its checked
// direct pair. Owner independently validates signed identity capability,
// current scope/incarnation, viewer session+role and target active human.
// This is not a general target-account lookup or public handler.
func (s *Service) directPresenceProjectionReview(parent context.Context, keys presence.DirectKeys, verifier platform.Verifier, ticket string, body, mac []byte) ([]byte, []byte, error) {
	return s.directPresenceProjectionBoundReview(parent, keys, verifier, ticket, body, mac, "", false)
}
func (s *Service) directPresenceProjectionBoundReview(parent context.Context, keys presence.DirectKeys, verifier platform.Verifier, ticket string, body, mac []byte, expectedIncarnation string, requireReplay bool) ([]byte, []byte, error) {
	ctx, cancel := context.WithTimeout(parent, presence.DirectProjectionTTL)
	defer cancel()
	var result, signature []byte
	e := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var now time.Time
		var scope, incarnation string
		if e := tx.QueryRow(ctx, `SELECT p.server_scope::text,e.incarnation::text,clock_timestamp() FROM phara_platform_config p CROSS JOIN phara_presence_review_epoch e WHERE p.singleton AND e.singleton AND e.phase='open' FOR SHARE OF p,e`).Scan(&scope, &incarnation, &now); e != nil {
			return e
		}
		q, e := presence.VerifyDirectRequest(keys, now, body, mac, ticket)
		if e != nil {
			return e
		}
		cap, e := verifier.Verify(ticket, now)
		if e != nil || !q.Matches(cap) || q.Scope != scope || q.Incarnation != incarnation || (expectedIncarnation != "" && expectedIncarnation != incarnation) {
			return presence.ErrProjection
		}
		// Both account locks in stable ascending order to avoid reverse-DM
		// lock cycles. Owner writes already take one account first.
		rows, e := tx.Query(ctx, `SELECT a.id FROM phara_accounts a WHERE a.id IN ($1,$2) AND a.activated_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id) ORDER BY a.id FOR SHARE OF a`, q.Viewer, q.Target)
		if e != nil {
			return e
		}
		n := 0
		for rows.Next() {
			var id int64
			if e = rows.Scan(&id); e != nil {
				rows.Close()
				return e
			}
			n++
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return e
		}
		if n != 2 {
			return presence.ErrProjection
		}
		var admin bool
		var expires time.Time
		e = tx.QueryRow(ctx, `SELECT a.is_first_admin AND w.mfa_verified,w.expires_at FROM phara_web_sessions w JOIN phara_accounts a ON a.id=w.account_id WHERE w.account_id=$1 AND w.platform_session_id=$2::uuid AND w.platform_session_epoch=$3 AND w.expires_at>clock_timestamp() FOR SHARE OF w`, q.Viewer, q.SessionID, q.Epoch).Scan(&admin, &expires)
		if e != nil {
			return e
		}
		if admin != cap.Has("platform:admin") || expires.Unix() < cap.ExpiresAt {
			return presence.ErrProjection
		}
		if e = tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); e != nil {
			return e
		}
		if requireReplay {
			var open bool
			if e = tx.QueryRow(ctx, `SELECT true FROM phara_platform_config p CROSS JOIN phara_presence_review_epoch e WHERE p.singleton AND e.singleton AND p.server_scope=$1::uuid AND e.incarnation=$2::uuid AND e.phase='open' FOR SHARE OF p,e`, scope, incarnation).Scan(&open); e != nil || !open {
				return presence.ErrProjection
			}
			if e = lockPresenceDirectReplayReview(ctx, tx, q, now); e != nil {
				return e
			}
		}
		var mode presence.Mode
		var live, unbound, active bool
		var labelID, name, emoji string
		var checkpoint *time.Time
		// Exact target only, no global view. Real current live session join,
		// no SFU/transport connection proxy; checkpoint incarnation must match.
		e = tx.QueryRow(ctx, `SELECT COALESCE(c.mode,'available'),
          EXISTS(SELECT 1 FROM phara_presence_review_leases l JOIN phara_presence_review_connection_handles h ON h.lease_id=l.id JOIN phara_web_sessions w ON w.account_id=l.account_id AND w.platform_session_id=l.session_id AND w.platform_session_epoch=l.session_epoch WHERE l.account_id=$1 AND l.incarnation=$2::uuid AND l.confirmed_at<=$3 AND l.expires_at>$3 AND w.expires_at>$3),
          EXISTS(SELECT 1 FROM phara_presence_review_leases l JOIN phara_web_sessions w ON w.account_id=l.account_id AND w.platform_session_id=l.session_id AND w.platform_session_epoch=l.session_epoch WHERE l.account_id=$1 AND l.incarnation=$2::uuid AND l.expires_at>$3 AND w.expires_at>$3 AND (l.confirmed_at>$3 OR NOT EXISTS(SELECT 1 FROM phara_presence_review_connection_handles h WHERE h.lease_id=l.id))),
          EXISTS(SELECT 1 FROM phara_presence_review_activity a WHERE a.account_id=$1 AND a.incarnation=$2::uuid AND a.last_activity<=$3 AND a.last_activity>$3::timestamptz-interval '5 minutes'),
          COALESCE(t.id::text,''),COALESCE(t.name,''),COALESCE(t.emoji,''),k.confirmed_at
          FROM phara_accounts u LEFT JOIN phara_presence_review_choices c ON c.account_id=u.id
          LEFT JOIN phara_presence_review_templates t ON t.id=c.label_id AND t.enabled
          LEFT JOIN phara_presence_review_checkpoint k ON k.account_id=u.id AND k.incarnation=$2::uuid AND k.confirmed_at<=$3
          WHERE u.id=$1`, q.Target, incarnation, now).Scan(&mode, &live, &unbound, &active, &labelID, &name, &emoji, &checkpoint)
		if e != nil {
			return e
		}
		status := ordinaryObservedPresence(mode, live, unbound, active, checkpoint)
		if status == "" { return presence.ErrProjection }
		projection := presence.Projection{Status: status}
		if labelID != "" {
			projection.Label = &presence.Label{ID: labelID, Name: name, Emoji: emoji}
		}
		if projection.Status == presence.Offline && checkpoint != nil {
			v := checkpoint.UTC()
			projection.LastConfirmedOnline = &v
		}
		if e = tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); e != nil {
			return e
		}
		if !expires.After(now) {
			return presence.ErrProjection
		}
		result, signature, e = presence.SignDirectResponse(keys, now, q, body, projection)
		return e
	})
	if e != nil {
		return nil, nil, presence.ErrProjection
	}
	return result, signature, nil
}
