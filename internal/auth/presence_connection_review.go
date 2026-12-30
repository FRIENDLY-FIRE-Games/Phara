package auth

// Review-only current authenticated client connection bridge. No ordinary
// registration, no public activity telemetry/device identity, no caller status,
// timestamp, lease/session IDs or arbitrary targets. Server-generated opaque
// handle in memory on client, hashed and atomically bound to owner lease.
import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"time"

	"phara/internal/platform"
	"phara/internal/presence"
)

const presenceConnectReviewRoute = "/api/auth/personal/presence-review/connect"
const presenceHeartbeatReviewRoute = "/api/auth/personal/presence-review/heartbeat"
const presenceCloseReviewRoute = "/api/auth/personal/presence-review/close"

type presenceConnectionReviewInput struct {
	Handle   string
	Sequence int64
	Activity bool
}

func parsePresenceConnectionReview(path string, raw []byte) (presenceConnectionReviewInput, error) {
	var out presenceConnectionReviewInput
	var fields map[string]json.RawMessage
	if !platform.DecodeStrictJSON(raw, &fields) || fields == nil {
		return out, presence.ErrInvalid
	}
	decode := func(key string, out any) bool {
		v, ok := fields[key]
		return ok && !bytes.Equal(bytes.TrimSpace(v), []byte("null")) && json.Unmarshal(v, out) == nil
	}
	switch path {
	case presenceConnectReviewRoute:
		if len(fields) != 0 {
			return out, presence.ErrInvalid
		}
	case presenceHeartbeatReviewRoute:
		if len(fields) != 3 || !decode("handle", &out.Handle) || !validToken(out.Handle) || !decode("sequence", &out.Sequence) || out.Sequence < 1 || out.Sequence > 9007199254740991 || !decode("activity", &out.Activity) {
			return out, presence.ErrInvalid
		}
	case presenceCloseReviewRoute:
		if len(fields) != 1 || !decode("handle", &out.Handle) || !validToken(out.Handle) {
			return out, presence.ErrInvalid
		}
	default:
		return out, presence.ErrInvalid
	}
	return out, nil
}

// Token lookup is restricted to this actual cookie/current account/scope and
// current owner incarnation/session/epoch. Existing owner transaction proves
// them again before heartbeat or close, so a race cannot revive an old lease.
func (s *Service) lookupPresenceConnectionReview(ctx context.Context, account int64, sessionHash []byte, scope, handle string) (presence.Lease, error) {
	var lease presence.Lease
	if account <= 0 || len(sessionHash) != 32 || !platform.ValidID(scope) || !validToken(handle) {
		return lease, presence.ErrDenied
	}
	e := s.db.QueryRow(ctx, `SELECT l.id::text,l.connection_id::text,l.session_id::text,l.session_epoch,l.expires_at,l.confirmed_at,l.sequence
    FROM phara_presence_review_connection_handles h JOIN phara_presence_review_leases l ON l.id=h.lease_id
    JOIN phara_web_sessions w ON w.account_id=l.account_id AND w.platform_session_id=l.session_id AND w.platform_session_epoch=l.session_epoch
    JOIN phara_accounts a ON a.id=l.account_id CROSS JOIN phara_platform_config p CROSS JOIN phara_presence_review_epoch e
    WHERE h.handle_hash=$1 AND l.account_id=$2 AND w.token_hash=$3 AND p.singleton AND p.server_scope=$4::uuid AND e.singleton AND l.incarnation=e.incarnation
    AND l.expires_at>clock_timestamp() AND w.expires_at>clock_timestamp() AND a.activated_at IS NOT NULL AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id)`, hashToken(handle), account, sessionHash, scope).Scan(&lease.ID, &lease.ConnectionID, &lease.SessionID, &lease.Epoch, &lease.Until, &lease.LastConfirmed, &lease.Sequence)
	return lease, e
}

type presenceConnectionReviewReply struct {
	Scope            string              `json:"serverScope"`
	Account          int64               `json:"accountId"`
	Status           presence.BaseStatus `json:"status"`
	Handle           string              `json:"handle,omitempty"`
	HeartbeatAfterMS int64               `json:"heartbeatAfterMs,omitempty"`
}

func (s *Service) presenceConnectionReview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		respond(w, http.StatusMethodNotAllowed, map[string]string{"error": "method"})
		return
	}
	if r.URL.RawQuery != "" || r.URL.ForceQuery {
		respond(w, http.StatusBadRequest, map[string]string{"error": "request"})
		return
	}
	if origins := r.Header.Values("Origin"); len(origins) != 1 || origins[0] != s.origin {
		respond(w, http.StatusForbidden, map[string]string{"error": "origin"})
		return
	}
	scopes := r.Header.Values("X-Phara-Presence-Scope")
	bound := ownCurrentSessionActor(r.Header.Values("X-Phara-Account"))
	if len(scopes) != 1 || !platform.ValidID(scopes[0]) || bound == 0 || bound > 9007199254740991 {
		invalidCredentials(w)
		return
	}
	scope := scopes[0]
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	r = r.WithContext(ctx)
	a, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if a.ID != bound {
		invalidCredentials(w)
		return
	}
	digest := hashToken(s.cookieToken(r, "phara_session"))
	var raw json.RawMessage
	if !readJSON(w, r, &raw, 1024) {
		return
	}
	in, e := parsePresenceConnectionReview(r.URL.Path, raw)
	if e != nil {
		respond(w, http.StatusBadRequest, map[string]string{"error": "request"})
		return
	}
	reply := presenceConnectionReviewReply{Scope: scope, Account: a.ID}
	if r.URL.Path == presenceConnectReviewRoute {
		handle, hash := newToken()
		held, e := s.registerPresenceReviewLeaseBound(ctx, a.ID, digest, scope, hash, false)
		if e != nil {
			presenceMenuReviewError(w, e)
			return
		}
		// A background connect is proof of bounded current app connection, not
		// proof of human interaction. Confirm derived status only from owner DB.
		reply.Status, e = s.ownPresenceReviewStatusBound(ctx, a.ID, digest, scope)
		if e != nil {
			_ = s.disconnectPresenceReviewLeaseBound(ctx, a.ID, digest, scope, held)
			presenceMenuReviewError(w, e)
			return
		}
		reply.Handle = handle
		reply.HeartbeatAfterMS = presence.RecommendedHeartbeat.Milliseconds()
		respond(w, http.StatusOK, reply)
		return
	}
	held, e := s.lookupPresenceConnectionReview(ctx, a.ID, digest, scope, in.Handle)
	if e != nil {
		presenceMenuReviewError(w, e)
		return
	}
	if r.URL.Path == presenceCloseReviewRoute {
		if e = s.disconnectPresenceReviewLeaseBound(ctx, a.ID, digest, scope, held); e != nil {
			presenceMenuReviewError(w, e)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
		return
	}
	// Client coarse interaction pulse is authenticated and current/monotonic,
	// not trusted OS input or physical human proof. No supplied timestamps.
	if _, e = s.heartbeatPresenceReviewLeaseBound(ctx, a.ID, digest, scope, held, in.Sequence, in.Activity); e != nil {
		presenceMenuReviewError(w, e)
		return
	}
	reply.Status, e = s.ownPresenceReviewStatusBound(ctx, a.ID, digest, scope)
	if e != nil {
		presenceMenuReviewError(w, e)
		return
	}
	respond(w, http.StatusOK, reply)
}
