package messenger

import (
	"context"
	"crypto/hmac"
	"net/http"
	"time"

	"phara/internal/platform"
	"phara/internal/presence"
)

const ordinaryDirectReadCapability = "presence-direct-review-v1"
const ordinaryMembersReadCapability = "presence-members-review-v1"

type OrdinaryDirectPresenceConfig struct {
	OwnerOrigin, Scope, Incarnation string
	TLS                             platform.PrivateMTLSConfigReview
	Keys                            presence.DirectKeys
	Members                         bool
}
type ordinaryDirectPresenceRuntime struct {
	scope, incarnation string
	keys               presence.DirectKeys
	transport          *directPresenceTransportReview
	members            bool
}

// Real ordinary before-Handler binding, no positive unless actual fixed mTLS
// peer and current exact local schema are independently verified. Not called
// by existing ordinary startup until reviewed migration/config installation.
func (s *Server) ConfigureOrdinaryDirectPresence(parent context.Context, flag string, c OrdinaryDirectPresenceConfig) error {
	if s == nil {
		return presence.ErrProjection
	}
	if flag == "" || flag == "0" {
		if c.Members {
			return presence.ErrProjection
		}
		if s.ordinaryDirectPresence != nil {
			s.ordinaryDirectPresence.transport.client.CloseIdleConnections()
		}
		s.ordinaryDirectPresence = nil
		return nil
	}
	zero := make([]byte, 32)
	if flag != "1" || s.ordinaryDirectPresence != nil || s.Store.DB == nil || s.Identity == nil || schemaVersion != presence.DirectMessengerReleaseSchema || !platform.ValidID(c.Scope) || !platform.ValidID(c.Incarnation) || c.Scope != s.Store.Scope || len(c.Keys.Request) != 32 || len(c.Keys.Response) != 32 || hmac.Equal(c.Keys.Request, c.Keys.Response) || hmac.Equal(c.Keys.Request, zero) || hmac.Equal(c.Keys.Response, zero) {
		return presence.ErrProjection
	}
	for _, k := range s.Tickets.Keys {
		if hmac.Equal(k, c.Keys.Request) || hmac.Equal(k, c.Keys.Response) {
			return presence.ErrProjection
		}
	}
	t, e := newDirectPresenceTransportReview(c.OwnerOrigin, c.TLS)
	if e != nil {
		return e
	}
	r := &ordinaryDirectPresenceRuntime{scope: c.Scope, incarnation: c.Incarnation, keys: presence.DirectKeys{Request: append([]byte(nil), c.Keys.Request...), Response: append([]byte(nil), c.Keys.Response...)}, transport: t, members: c.Members}
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	if r.ready(ctx, s.Store) != nil || c.Members && r.readyMembers(ctx, s.Store) != nil {
		t.client.CloseIdleConnections()
		return presence.ErrProjection
	}
	s.ordinaryDirectPresence = r
	return nil
}
func (r *ordinaryDirectPresenceRuntime) ready(ctx context.Context, s Store) error {
	if r == nil || r.transport == nil || s.DB == nil || s.Scope != r.scope || schemaVersion != presence.DirectMessengerReleaseSchema || s.Ready(ctx) != nil {
		return presence.ErrProjection
	}
	return r.transport.ready(ctx, r.keys, r.scope, r.incarnation)
}
func (s Server) ordinaryDirectPresenceReady(parent context.Context) bool {
	if s.ordinaryDirectPresence == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	return s.ordinaryDirectPresence.ready(ctx, s.Store) == nil
}
func (s Server) ordinaryDirectPresenceHTTP(w http.ResponseWriter, r *http.Request) {
	d := s.ordinaryDirectPresence
	if d == nil {
		http.NotFound(w, r)
		return
	}
	// Actual direct data request revalidates current owner epoch/session/ACL
	// itself. Do not reuse the short health exchange as projection authority.
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if s.Store.Scope != d.scope || s.Store.Ready(ctx) != nil {
		unavailable(w)
		return
	}
	s.directPresenceReviewHTTP(d.keys, d.incarnation, d.transport)(w, r.WithContext(ctx))
}

func (r *ordinaryDirectPresenceRuntime) readyMembers(ctx context.Context, s Store) error {
	if r == nil || !r.members || r.transport == nil || s.DB == nil || s.Scope != r.scope || schemaVersion != presence.DirectMessengerReleaseSchema || s.Ready(ctx) != nil {
		return presence.ErrProjection
	}
	return r.transport.readyMembers(ctx, r.keys, r.scope, r.incarnation)
}
func (s Server) ordinaryMembersPresenceReady(parent context.Context) bool {
	if s.ordinaryDirectPresence == nil || !s.ordinaryDirectPresence.members {
		return false
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	return s.ordinaryDirectPresence.readyMembers(ctx, s.Store) == nil
}
func (s Server) ordinaryMembersPresenceHTTP(w http.ResponseWriter, r *http.Request) {
	d := s.ordinaryDirectPresence
	if d == nil || !d.members {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if s.Store.Scope != d.scope || s.Store.Ready(ctx) != nil {
		unavailable(w)
		return
	}
	s.membersPresenceReviewHTTP(d.keys, d.incarnation, d.transport)(w, r.WithContext(ctx))
}
