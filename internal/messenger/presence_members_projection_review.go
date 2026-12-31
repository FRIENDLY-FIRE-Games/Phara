package messenger

// Review-only group member projection seam. No ordinary Register/startup
// caller or public generic Person enrichment. A future configured private
// provider must perform the separately reviewed authenticated owner transport.
import (
	"context"
	"github.com/jackc/pgx/v5"
	"net/http"
	"phara/internal/platform"
	"phara/internal/presence"
	"sync/atomic"
)

const membersPresenceReviewPattern = "GET /api/messenger/v1/channels/{channel}/members-presence-review"

func (s Store) membersPresenceReviewAudience(ctx context.Context, viewer int64, channel string) (presence.MembersPresenceAudience, error) {
	if s.DB == nil || viewer <= 0 || !platform.ValidID(channel) {
		return presence.MembersPresenceAudience{}, presence.ErrProjection
	}
	var out presence.MembersPresenceAudience
	e := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if e := lockChannel(ctx, tx, channel); e != nil {
			return e
		}
		c, e := memberChannel(ctx, tx, viewer, channel)
		if e != nil {
			return e
		}
		if !c.Member || c.ID != channel || (c.Kind != "text" && c.Kind != "voice") || (c.Visibility != "public" && c.Visibility != "private") {
			return presence.ErrProjection
		}
		out = presence.MembersPresenceAudience{Channel: channel, Kind: c.Kind, Version: c.Version, Members: make([]presence.MembersPresenceMember, 0)}
		rows, e := tx.Query(ctx, `SELECT account_id,id FROM messenger_channel_members WHERE channel_id=$1::uuid AND left_at IS NULL ORDER BY account_id LIMIT $2`, channel, presence.MembersPresenceMax+1)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var m presence.MembersPresenceMember
			if e = rows.Scan(&m.Account, &m.Membership); e != nil {
				return e
			}
			out.Members = append(out.Members, m)
		}
		if e = rows.Err(); e != nil {
			return e
		}
		if !out.Valid(viewer) {
			return presence.ErrProjection
		}
		return nil
	})
	if e != nil {
		return presence.MembersPresenceAudience{}, presence.ErrProjection
	}
	return out, nil
}

type membersPresencePending struct {
	request   presence.MembersPresenceRequest
	body, mac []byte
	used      atomic.Bool
}

func (s Server) prepareMembersPresenceReview(w http.ResponseWriter, r *http.Request, keys presence.DirectKeys, incarnation, channel string) (*membersPresencePending, error) {
	cap, ok := s.authorize(w, r)
	if !ok {
		return nil, presence.ErrProjection
	}
	a, e := s.Store.membersPresenceReviewAudience(r.Context(), cap.Subject, channel)
	if e != nil {
		return nil, presence.ErrProjection
	}
	q, body, mac, e := presence.SignMembersPresenceRequest(keys, s.now(), cap, r.Header.Get("X-Phara-Capability"), incarnation, a)
	if e != nil {
		return nil, e
	}
	return &membersPresencePending{request: q, body: body, mac: mac}, nil
}
func (s Server) finishMembersPresenceReview(w http.ResponseWriter, r *http.Request, keys presence.DirectKeys, p *membersPresencePending, body, mac []byte) ([]presence.MembersPresenceEntry, error) {
	if p == nil || !p.used.CompareAndSwap(false, true) {
		return nil, presence.ErrProjection
	}
	cap, ok := s.authorize(w, r)
	if !ok || !p.request.Matches(cap) {
		return nil, presence.ErrProjection
	}
	if _, e := presence.VerifyMembersPresenceRequest(keys, s.now(), r.Header.Get("X-Phara-Capability"), p.body, p.mac); e != nil {
		return nil, e
	}
	current, e := s.Store.membersPresenceReviewAudience(r.Context(), cap.Subject, p.request.Audience.Channel)
	if e != nil || !presence.SameMembersPresenceAudience(current, p.request.Audience) {
		return nil, presence.ErrProjection
	}
	// The final exact membership snapshot includes the current viewer and every
	// row identity; leave/rejoin ABA, archived channel or changed version denies.
	return presence.VerifyMembersPresenceResponse(keys, s.now(), p.request, p.body, body, mac)
}

type membersPresenceReviewProvider interface {
	ProjectMembers(context.Context, string, []byte, []byte) ([]byte, []byte, error)
}
type publicMemberPresenceReview struct {
	AccountID int64               `json:"accountId"`
	Status    presence.BaseStatus `json:"status,omitempty"`
	Label     *presence.Label     `json:"label,omitempty"`
}
type membersPresenceReviewEnvelope struct {
	Scope          string                       `json:"serverScope"`
	Viewer         int64                        `json:"viewer"`
	Channel        string                       `json:"channel"`
	ChannelVersion int64                        `json:"channelVersion"`
	ExpiresAtMs    int64                        `json:"expiresAtMs"`
	Entries        []publicMemberPresenceReview `json:"entries"`
}

func (s Server) membersPresenceReviewHTTP(keys presence.DirectKeys, incarnation string, provider membersPresenceReviewProvider) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if provider == nil || !platform.ValidID(incarnation) {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet || r.URL.RawQuery != "" || r.URL.ForceQuery || !platform.ValidID(r.PathValue("channel")) {
			response(w, 400, map[string]string{"error": "request"})
			return
		}
		if len(r.Header.Values("X-Phara-Account")) != 1 || r.Header.Get("X-Phara-Account") == "" {
			denied(w)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), presence.DirectProjectionTTL)
		defer cancel()
		r = r.WithContext(ctx)
		out := &directPresenceReviewWriter{ResponseWriter: w}
		fail := func() {
			if !out.sent {
				response(out, 404, map[string]string{"error": "presence-unavailable"})
			}
		}
		p, e := s.prepareMembersPresenceReview(out, r, keys, incarnation, r.PathValue("channel"))
		if e != nil {
			fail()
			return
		}
		body, mac, e := provider.ProjectMembers(ctx, r.Header.Get("X-Phara-Capability"), p.body, p.mac)
		if e != nil {
			fail()
			return
		}
		projection, e := s.finishMembersPresenceReview(out, r, keys, p, body, mac)
		if e != nil || ctx.Err() != nil {
			fail()
			return
		}
		// Match the existing authorized participant identity projection. Raw
		// roster IDs (including inactive/hidden identities) never reach the UI.
		ids := make([]int64, len(p.request.Audience.Members))
		for i, member := range p.request.Audience.Members {
			ids[i] = member.Account
		}
		visible, e := resolvePeople(ctx, s.channelIdentity(), r.Header.Get("X-Phara-Capability"), ids)
		if e != nil {
			fail()
			return
		}
		cap, ok := s.authorize(out, r)
		if !ok || !p.request.Matches(cap) {
			fail()
			return
		}
		current, e := s.Store.membersPresenceReviewAudience(ctx, cap.Subject, p.request.Audience.Channel)
		if e != nil || !presence.SameMembersPresenceAudience(current, p.request.Audience) || ctx.Err() != nil {
			fail()
			return
		}
		// Verify the signed owner result remains within the original freshness
		// window after the identity round trip and final membership fence.
		if _, e = presence.VerifyMembersPresenceResponse(keys, s.now(), p.request, p.body, body, mac); e != nil {
			fail()
			return
		}
		entries := visibleMemberPresence(projection, visible)
		response(out, 200, membersPresenceReviewEnvelope{Scope: p.request.Scope, Viewer: p.request.Viewer, Channel: p.request.Audience.Channel, ChannelVersion: p.request.Audience.Version, ExpiresAtMs: p.request.ExpiresAt, Entries: entries})
	}
}

// Pure privacy boundary: omit every actor absent from the existing authorized
// identity resolver, and never output membership IDs or timestamps.
func visibleMemberPresence(projection []presence.MembersPresenceEntry, visible map[int64]Person) []publicMemberPresenceReview {
	out := make([]publicMemberPresenceReview, 0, len(projection))
	for _, x := range projection {
		if p, ok := visible[x.Account]; ok && p.AccountID == x.Account {
			out = append(out, publicMemberPresenceReview{AccountID: x.Account, Status: x.Status, Label: x.Label})
		}
	}
	return out
}
