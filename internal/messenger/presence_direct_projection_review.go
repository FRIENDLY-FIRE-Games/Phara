package messenger

import (
	"context"
	"net/http"
	"sync/atomic"

	"phara/internal/platform"
	"phara/internal/presence"
)

// Private one-shot pending request. Never retain raw bearer capability here,
// do not create reusable authorization or expose it via JSON.
type directPresencePending struct {
	request   presence.DirectRequest
	audience  directPresenceAudienceBinding
	body, mac []byte
	used      atomic.Bool
}

// Caller is a future explicitly reviewed handler only. Existing authorize
// checks signed ticket/current identity/revocation and canonical actor.
func (s Server) prepareDirectPresenceReview(w http.ResponseWriter, r *http.Request, keys presence.DirectKeys, incarnation, channel string) (*directPresencePending, error) {
	cap, ok := s.authorize(w, r)
	if !ok {
		return nil, presence.ErrProjection
	}
	audience, e := s.Store.directPresenceReviewBinding(r.Context(), cap.Subject, channel)
	if e != nil {
		return nil, presence.ErrProjection
	}
	q, body, mac, e := presence.SignDirectRequest(keys, s.now(), cap, r.Header.Get("X-Phara-Capability"), incarnation, channel, audience.Peer)
	if e != nil {
		return nil, presence.ErrProjection
	}
	return &directPresencePending{request: q, audience: audience, body: body, mac: mac}, nil
}

// No ordinary code calls this. Recheck exact current session/role via existing
// authorize and membership after owner response; consume one pending result,
// even on failure. Cross-DB changes after final read remain possible; no atomic
// distributed ACL claim. Never cache or widen into the Person DTO.
func (s Server) finishDirectPresenceReview(w http.ResponseWriter, r *http.Request, keys presence.DirectKeys, p *directPresencePending, body, mac []byte) (presence.Projection, error) {
	if p == nil || !p.used.CompareAndSwap(false, true) {
		return presence.Projection{}, presence.ErrProjection
	}
	cap, ok := s.authorize(w, r)
	if !ok || !p.request.Matches(cap) {
		return presence.Projection{}, presence.ErrProjection
	}
	if _, e := presence.VerifyDirectRequest(keys, s.now(), p.body, p.mac, r.Header.Get("X-Phara-Capability")); e != nil {
		return presence.Projection{}, e
	}
	audience, e := s.Store.directPresenceReviewBinding(r.Context(), cap.Subject, p.request.Channel)
	if e != nil || audience != p.audience || audience.Peer != p.request.Target {
		return presence.Projection{}, presence.ErrProjection
	}
	return presence.VerifyDirectResponse(keys, s.now(), p.request, p.body, body, mac)
}

// @here review-only membership snapshot. A future dispatch must revalidate
// actual sender current identity, channel membership, bounded target membership
// and each target's real owner live session + effective optional policy. No
// presence lookup or user-visible membership/online enumeration here. Overflow
// is explicit failure, never silently send to a truncated set.
const presenceHereReviewLimit = 128

func (s Store) herePresenceReviewMembers(ctx context.Context, sender int64, channel string) ([]int64, error) {
	if sender <= 0 || !platform.ValidID(channel) {
		return nil, presence.ErrProjection
	}
	rows, e := s.DB.Query(ctx, `SELECT m.account_id FROM messenger_channels c JOIN messenger_channel_members sender ON sender.channel_id=c.id AND sender.account_id=$1 AND sender.left_at IS NULL JOIN messenger_channel_members m ON m.channel_id=c.id AND m.left_at IS NULL WHERE c.id=$2::uuid AND c.archived_at IS NULL AND c.kind='text' AND m.account_id<>$1 ORDER BY m.account_id LIMIT $3`, sender, channel, presenceHereReviewLimit+1)
	if e != nil {
		return nil, presence.ErrProjection
	}
	defer rows.Close()
	out := make([]int64, 0)
	for rows.Next() {
		var account int64
		if e = rows.Scan(&account); e != nil || account <= 0 {
			return nil, presence.ErrProjection
		}
		out = append(out, account)
	}
	if rows.Err() != nil || len(out) > presenceHereReviewLimit {
		return nil, presence.ErrProjection
	}
	return out, nil
}

// Roman confirmed @here means only the derived Online state. Manual/auto
// away, DND, offline and unknown do not qualify. Notification policy is an
// additional deny-first restriction, never inferred from presence.
func herePresenceReviewPermits(known bool, status presence.BaseStatus, in presence.EffectiveInput) bool {
	return known && status == presence.Online && in.Mode == presence.Available && presence.PermitsOptional(presence.OptionalNotification, in)
}
