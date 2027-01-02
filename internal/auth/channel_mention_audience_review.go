package auth

// Unregistered private owner audience assertion. Messenger owns channel ACL;
// the purpose-authenticated request attests its exact prospective snapshot.
// Owner independently verifies current signed sender identity, scope/epoch,
// active-human accounts and actual owner presence leases. No public response.
import (
	"context"
	"crypto/ed25519"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
	"phara/internal/presence"
)

func (s *Service) channelMentionAudienceReview(parent context.Context, requestKey []byte, signer platform.Signer, verifier platform.Verifier, ticket string, body, mac []byte) (presence.ChannelMentionAudienceProof, error) {
	ctx, cancel := context.WithTimeout(parent, presence.ChannelMentionAudienceTTL)
	defer cancel()
	var q presence.ChannelMentionAudienceRequest
	var entries []presence.ChannelMentionAudienceEntry
	e := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var scope, inc string
		var now time.Time
		if e := tx.QueryRow(ctx, "SELECT p.server_scope::text,e.incarnation::text,clock_timestamp() FROM phara_platform_config p CROSS JOIN phara_presence_review_epoch e WHERE p.singleton AND e.singleton AND e.phase='open' FOR SHARE OF p,e").Scan(&scope, &inc, &now); e != nil {
			return e
		}
		var e error
		q, e = presence.VerifyChannelMentionAudienceRequest(requestKey, now, ticket, body, mac)
		if e != nil {
			return e
		}
		b := q.Binding
		cap, e := verifier.Verify(ticket, now)
		if e != nil || !q.Matches(cap) || b.Scope != scope || b.Incarnation != inc {
			return presence.ErrProjection
		}
		// Stable lock order shared with owner availability/account writes. The
		// requested array derives from the exact authenticated Messenger snapshot,
		// not a browser-supplied recipient list.
		accounts := make([]int64, len(b.Members))
		for i, m := range b.Members {
			accounts[i] = m.Account
		}
		rows, e := tx.Query(ctx, "SELECT a.id FROM phara_accounts a WHERE a.id=ANY($1::bigint[]) ORDER BY a.id FOR SHARE OF a", accounts)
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
		e = tx.QueryRow(ctx, "SELECT a.is_first_admin AND w.mfa_verified,w.expires_at FROM phara_web_sessions w JOIN phara_accounts a ON a.id=w.account_id WHERE w.account_id=$1 AND w.platform_session_id=$2::uuid AND w.platform_session_epoch=$3 AND w.expires_at>clock_timestamp() AND a.activated_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id) FOR SHARE OF w", b.Viewer, b.Session, b.SessionEpoch).Scan(&admin, &expires)
		if e != nil || admin != cap.Has("platform:admin") || expires.Unix() < cap.ExpiresAt {
			return presence.ErrProjection
		}
		if e = tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&now); e != nil {
			return e
		}
		exact, e := presence.VerifyChannelMentionAudienceRequest(requestKey, now, ticket, body, mac)
		if e != nil || !presence.SameChannelMentionAudienceBinding(exact.Binding, b) {
			return presence.ErrProjection
		}
		if !expires.After(now) {
			return presence.ErrProjection
		}
		// Bounded one-shot challenge. Expired entries only; no replay can mint a
		// fresh proof for the same prospective message/challenge. Unnumbered
		// review table, not a deployed migration.
		if _, e = tx.Exec(ctx, "DELETE FROM phara_presence_review_channel_audience_nonces WHERE ctid IN (SELECT ctid FROM phara_presence_review_channel_audience_nonces WHERE expires_at<=clock_timestamp() ORDER BY expires_at LIMIT 512 FOR UPDATE SKIP LOCKED)"); e != nil {
			return e
		}
		tag, e := tx.Exec(ctx, "INSERT INTO phara_presence_review_channel_audience_nonces(scope,incarnation,challenge,expires_at) VALUES($1::uuid,$2::uuid,$3::uuid,$4) ON CONFLICT DO NOTHING", scope, inc, b.Challenge, time.UnixMilli(q.ExpiresAtMs))
		if e != nil || tag.RowsAffected() != 1 {
			return presence.ErrProjection
		}
		// For all-only, do not even read presence: every active human is an
		// eligible audience member, subject later to current deny-first policy.
		// For here, unknown current owner choice/status fails closed; do not
		// infer online from socket count, browser state or manual labels.
		query := "SELECT wanted.id,(a.id IS NOT NULL AND a.activated_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id)),''::text,false,false,false FROM unnest($1::bigint[]) wanted(id) LEFT JOIN phara_accounts a ON a.id=wanted.id ORDER BY wanted.id"
		args := []any{accounts}
		here := b.Kinds&presence.MentionReasonHere != 0
		if here {
			query = "SELECT wanted.id,(a.id IS NOT NULL AND a.activated_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id)),COALESCE(c.mode,'available'),EXISTS(SELECT 1 FROM phara_presence_review_leases l JOIN phara_presence_review_connection_handles h ON h.lease_id=l.id JOIN phara_web_sessions w ON w.account_id=l.account_id AND w.platform_session_id=l.session_id AND w.platform_session_epoch=l.session_epoch WHERE l.account_id=wanted.id AND l.incarnation=$2::uuid AND l.confirmed_at<=$3 AND l.expires_at>$3 AND w.expires_at>$3),EXISTS(SELECT 1 FROM phara_presence_review_leases l JOIN phara_web_sessions w ON w.account_id=l.account_id AND w.platform_session_id=l.session_id AND w.platform_session_epoch=l.session_epoch WHERE l.account_id=wanted.id AND l.incarnation=$2::uuid AND l.expires_at>$3 AND w.expires_at>$3 AND (l.confirmed_at>$3 OR NOT EXISTS(SELECT 1 FROM phara_presence_review_connection_handles h WHERE h.lease_id=l.id))),EXISTS(SELECT 1 FROM phara_presence_review_activity x WHERE x.account_id=wanted.id AND x.incarnation=$2::uuid AND x.last_activity<=$3 AND x.last_activity>$3::timestamptz-interval '5 minutes') FROM unnest($1::bigint[]) wanted(id) LEFT JOIN phara_accounts a ON a.id=wanted.id LEFT JOIN phara_presence_review_choices c ON c.account_id=wanted.id ORDER BY wanted.id"
			args = append(args, inc, now)
		}
		rows, e = tx.Query(ctx, query, args...)
		if e != nil {
			return e
		}
		entries = make([]presence.ChannelMentionAudienceEntry, 0, len(b.Members))
		for rows.Next() {
			var id int64
			var human, live, unboundLive, active bool
			var mode presence.Mode
			if e = rows.Scan(&id, &human, &mode, &live, &unboundLive, &active); e != nil {
				rows.Close()
				return e
			}
			n := len(entries)
			if n >= len(b.Members) || id != b.Members[n].Account {
				rows.Close()
				return presence.ErrProjection
			}
			status := "unknown"
			if !human {
				status = "offline"
			} else if here {
				if !live && !unboundLive {
					status = string(presence.Offline)
				} else if unboundLive || mode != presence.Available && mode != presence.ManualAway && mode != presence.DoNotDisturb {
					rows.Close()
					return presence.ErrProjection
				}
				if live {
					status = string(presenceReviewStatus(mode, live, active))
				}
			}
			entries = append(entries, presence.ChannelMentionAudienceEntry{Account: id, Membership: b.Members[n].Membership, ActiveHuman: human, Status: status})
		}
		e = rows.Err()
		rows.Close()
		if e != nil || len(entries) != len(b.Members) {
			return presence.ErrProjection
		}
		// Sign after commit and current wall-clock freshness; never return
		// owner proof on failed nonce transaction or stale response.
		if e = tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&now); e != nil {
			return e
		}
		_, e = presence.VerifyChannelMentionAudienceRequest(requestKey, now, ticket, body, mac)
		return e
	})
	if e != nil {
		return presence.ChannelMentionAudienceProof{}, presence.ErrProjection
	}
	var now time.Time
	if e = s.db.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&now); e != nil {
		return presence.ChannelMentionAudienceProof{}, presence.ErrProjection
	}
	// Dedicated key must be independent from ticket signer. Production
	// key-management configuration is still unregistered.
	if len(signer.Key) != ed25519.PrivateKeySize {
		return presence.ChannelMentionAudienceProof{}, presence.ErrProjection
	}
	for _, key := range verifier.Keys {
		if signer.Key.Public().(ed25519.PublicKey).Equal(key) {
			return presence.ChannelMentionAudienceProof{}, presence.ErrProjection
		}
	}
	return presence.SignChannelMentionAudienceProof(signer, now, q, entries)
}
