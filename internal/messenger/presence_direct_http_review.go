package messenger

// Review-only selected direct peer route seam. No ordinary Register caller;
// absence of real private transport/keys/current owner authority keeps direct
// capability false. Never enrich a generic person DTO or accept target input.
import (
	"context"
	"crypto/hmac"
	"net/http"
	"phara/internal/platform"
	"phara/internal/presence"
)

const directPresenceReviewPattern = "GET /api/messenger/v1/channels/{channel}/presence-review"

type directPresenceReviewProvider interface {
	Project(context.Context, string, []byte, []byte) ([]byte, []byte, error)
}
type directPresenceReviewEnvelope struct {
	Scope      string              `json:"serverScope"`
	Viewer     int64               `json:"viewer"`
	Channel    string              `json:"channel"`
	Peer       int64               `json:"peer"`
	Projection presence.Projection `json:"projection"`
}
type directPresenceReviewWriter struct {
	http.ResponseWriter
	sent bool
}

func (w *directPresenceReviewWriter) WriteHeader(code int) {
	if !w.sent {
		w.sent = true
		w.ResponseWriter.WriteHeader(code)
	}
}
func (w *directPresenceReviewWriter) Write(p []byte) (int, error) {
	if !w.sent {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(p)
}
func (s Server) directPresenceReviewHTTP(keys presence.DirectKeys, incarnation string, provider directPresenceReviewProvider) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Gate only explicit dependency. No fallback to a local status guess.
		if provider == nil || len(keys.Request) != 32 || len(keys.Response) != 32 || hmac.Equal(keys.Request, keys.Response) || !platform.ValidID(incarnation) {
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
		p, e := s.prepareDirectPresenceReview(out, r, keys, incarnation, r.PathValue("channel"))
		if e != nil {
			if !out.sent {
				response(out, 404, map[string]string{"error": "presence-unavailable"})
			}
			return
		}
		body, mac, e := provider.Project(ctx, r.Header.Get("X-Phara-Capability"), p.body, p.mac)
		if e != nil {
			if !out.sent {
				response(out, 404, map[string]string{"error": "presence-unavailable"})
			}
			return
		}
		projection, e := s.finishDirectPresenceReview(out, r, keys, p, body, mac)
		if e != nil || ctx.Err() != nil {
			if !out.sent {
				response(out, 404, map[string]string{"error": "presence-unavailable"})
			}
			return
		}
		response(out, 200, directPresenceReviewEnvelope{Scope: p.request.Scope, Viewer: p.request.Viewer, Channel: p.request.Channel, Peer: p.request.Target, Projection: projection})
	}
}
