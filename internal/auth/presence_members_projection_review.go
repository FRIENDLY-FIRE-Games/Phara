package auth

// Review-only owner projection for an exact Messenger-authorized member set.
// This is not a public lookup; only a future reviewed private listener calls it.
import (
	"context"
	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
	"phara/internal/presence"
	"time"
)

// Unknown is absent, never painted offline. A valid manual choice is projected
// only with current authorized lease evidence, including DND.
func ordinaryObservedPresence(mode presence.Mode, bound, unbound, active bool, checkpoint *time.Time) presence.BaseStatus {
	if unbound || (mode != presence.Available && mode != presence.ManualAway && mode != presence.DoNotDisturb) {
		return ""
	}
	if !bound {
		if checkpoint == nil {
			return ""
		}
		return presence.Offline
	}
	return presenceReviewStatus(mode, true, active)
}

func (s *Service) membersPresenceProjectionReview(parent context.Context, keys presence.DirectKeys, verifier platform.Verifier, ticket string, body, mac []byte, expectedIncarnation string) ([]byte, []byte, error) {
	if s == nil || s.db == nil || !platform.ValidID(expectedIncarnation) {
		return nil, nil, presence.ErrProjection
	}
	ctx, cancel := context.WithTimeout(parent, presence.DirectProjectionTTL)
	defer cancel()
	var result, signature []byte
	e := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var scope, inc string
		var now time.Time
		if e := tx.QueryRow(ctx, `SELECT p.server_scope::text,e.incarnation::text,clock_timestamp() FROM phara_platform_config p CROSS JOIN phara_presence_review_epoch e WHERE p.singleton AND e.singleton AND e.phase='open' FOR SHARE OF p,e`).Scan(&scope, &inc, &now); e != nil {
			return e
		}
		q, e := presence.VerifyMembersPresenceRequest(keys, now, ticket, body, mac)
		if e != nil {
			return e
		}
		cap, e := verifier.Verify(ticket, now)
		if e != nil || !q.Matches(cap) || q.Scope != scope || q.Incarnation != inc || inc != expectedIncarnation {
			return presence.ErrProjection
		}
		ids := make([]int64, len(q.Audience.Members))
		for i, m := range q.Audience.Members {
			ids[i] = m.Account
		}
		// Stable lock order shared with ordinary owner writes. No global user scan.
		rows, e := tx.Query(ctx, `SELECT a.id FROM phara_accounts a WHERE a.id=ANY($1::bigint[]) ORDER BY a.id FOR SHARE OF a`, ids)
		if e != nil {
			return e
		}
		for rows.Next() {
			var id int64
			if e = rows.Scan(&id); e != nil {
				rows.Close()
				return e
			}
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return e
		}
		var admin bool
		var expires time.Time
		e = tx.QueryRow(ctx, `SELECT a.is_first_admin AND w.mfa_verified,w.expires_at FROM phara_web_sessions w JOIN phara_accounts a ON a.id=w.account_id WHERE w.account_id=$1 AND w.platform_session_id=$2::uuid AND w.platform_session_epoch=$3 AND w.expires_at>clock_timestamp() AND a.activated_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id) FOR SHARE OF w`, q.Viewer, q.SessionID, q.Epoch).Scan(&admin, &expires)
		if e != nil || admin != cap.Has("platform:admin") || expires.Unix() < cap.ExpiresAt {
			return presence.ErrProjection
		}
		if e = tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); e != nil {
			return e
		}
		if _, e = presence.VerifyMembersPresenceRequest(keys, now, ticket, body, mac); e != nil || !expires.After(now) {
			return presence.ErrProjection
		}
		if e = lockPresenceProjectionReplayReview(ctx, tx, inc, q.Viewer, q.ID, q.ExpiresAt, now); e != nil {
			return e
		}
		rows, e = tx.Query(ctx, `SELECT wanted.id,(a.id IS NOT NULL AND a.activated_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id)),COALESCE(c.mode,'available'),
    EXISTS(SELECT 1 FROM phara_presence_review_leases l JOIN phara_presence_review_connection_handles h ON h.lease_id=l.id JOIN phara_web_sessions w ON w.account_id=l.account_id AND w.platform_session_id=l.session_id AND w.platform_session_epoch=l.session_epoch WHERE l.account_id=wanted.id AND l.incarnation=$2::uuid AND l.confirmed_at<=$3 AND l.expires_at>$3 AND w.expires_at>$3),
    EXISTS(SELECT 1 FROM phara_presence_review_leases l JOIN phara_web_sessions w ON w.account_id=l.account_id AND w.platform_session_id=l.session_id AND w.platform_session_epoch=l.session_epoch WHERE l.account_id=wanted.id AND l.incarnation=$2::uuid AND l.expires_at>$3 AND w.expires_at>$3 AND (l.confirmed_at>$3 OR NOT EXISTS(SELECT 1 FROM phara_presence_review_connection_handles h WHERE h.lease_id=l.id))),
    EXISTS(SELECT 1 FROM phara_presence_review_activity x WHERE x.account_id=wanted.id AND x.incarnation=$2::uuid AND x.last_activity<=$3 AND x.last_activity>$3::timestamptz-interval '5 minutes'),
    COALESCE(t.id::text,''),COALESCE(t.name,''),COALESCE(t.emoji,''),k.confirmed_at
    FROM unnest($1::bigint[]) wanted(id) LEFT JOIN phara_accounts a ON a.id=wanted.id LEFT JOIN phara_presence_review_choices c ON c.account_id=wanted.id LEFT JOIN phara_presence_review_templates t ON t.id=c.label_id AND t.enabled LEFT JOIN phara_presence_review_checkpoint k ON k.account_id=wanted.id AND k.incarnation=$2::uuid AND k.confirmed_at<=$3 ORDER BY wanted.id`, ids, inc, now)
		if e != nil {
			return e
		}
		entries := make([]presence.MembersPresenceEntry, 0, len(ids))
		for rows.Next() {
			var id int64
			var human, bound, unbound, active bool
			var mode presence.Mode
			var labelID, name, emoji string
			var checkpoint *time.Time
			if e = rows.Scan(&id, &human, &mode, &bound, &unbound, &active, &labelID, &name, &emoji, &checkpoint); e != nil {
				rows.Close()
				return e
			}
			n := len(entries)
			if n >= len(ids) || id != ids[n] {
				rows.Close()
				return presence.ErrProjection
			}
			entry := presence.MembersPresenceEntry{Account: id, Membership: q.Audience.Members[n].Membership}
			if human {
				entry.Status = ordinaryObservedPresence(mode, bound, unbound, active, checkpoint)
				if labelID != "" {
					entry.Label = &presence.Label{ID: labelID, Name: name, Emoji: emoji}
				}
			}
			entries = append(entries, entry)
		}
		e = rows.Err()
		rows.Close()
		if e != nil || len(entries) != len(ids) {
			return presence.ErrProjection
		}
		if e = tx.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); e != nil || !expires.After(now) {
			return presence.ErrProjection
		}
		result, signature, e = presence.SignMembersPresenceResponse(keys, now, q, body, entries)
		return e
	})
	if e != nil || ctx.Err() != nil {
		return nil, nil, presence.ErrProjection
	}
	return result, signature, nil
}
