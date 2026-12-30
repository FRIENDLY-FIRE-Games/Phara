package messenger

// Status-only directional transport, distinct from general mention readiness.
// No ordinary constructor, route registration, credential/config or capability.
import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/url"
	"phara/internal/platform"
	"phara/internal/presence"
	"time"
)

const statusDirectPrivatePath = "/internal/presence-review/v1/direct"

type directPresenceTransportReview struct {
	endpoint string
	client   *http.Client
}

func newDirectPresenceTransportReview(origin string, tls platform.PrivateMTLSConfigReview) (*directPresenceTransportReview, error) {
	checked, e := platform.InternalEndpoint(origin, "app", "/readyz")
	if e != nil {
		return nil, presence.ErrProjection
	}
	u, e := url.Parse(checked)
	if e != nil || u.Hostname() != "app" || u.Scheme != "https" {
		return nil, presence.ErrProjection
	}
	u.Path = statusDirectPrivatePath
	client, e := platform.NewPrivateMTLSClientReview(tls, "app", presence.DirectProjectionTTL)
	if e != nil {
		return nil, e
	}
	return &directPresenceTransportReview{u.String(), client}, nil
}
func (p *directPresenceTransportReview) Project(ctx context.Context, ticket string, body, mac []byte) ([]byte, []byte, error) {
	if p == nil || p.client == nil || p.endpoint == "" || len(ticket) == 0 || len(ticket) > 2048 || len(body) == 0 || len(body) > 2048 || len(mac) != 32 {
		return nil, nil, presence.ErrProjection
	}
	r, e := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint, bytes.NewReader(body))
	if e != nil {
		return nil, nil, presence.ErrProjection
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Cache-Control", "no-store")
	r.Header.Set("X-Phara-Capability", ticket)
	r.Header.Set("X-Phara-Projection-MAC", base64.RawStdEncoding.EncodeToString(mac))
	res, e := p.client.Do(r)
	if e != nil {
		return nil, nil, presence.ErrProjection
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Cache-Control") != "no-store" || res.Header.Get("Content-Type") != "application/json" || res.Header.Get("Content-Encoding") != "" {
		return nil, nil, presence.ErrProjection
	}
	values := res.Header.Values("X-Phara-Projection-MAC")
	if len(values) != 1 || len(values[0]) != 43 {
		return nil, nil, presence.ErrProjection
	}
	sig, e := base64.RawStdEncoding.Strict().DecodeString(values[0])
	if e != nil || len(sig) != 32 || base64.RawStdEncoding.EncodeToString(sig) != values[0] {
		return nil, nil, presence.ErrProjection
	}
	raw, e := io.ReadAll(io.LimitReader(res.Body, 2049))
	if e != nil || len(raw) == 0 || len(raw) > 2048 {
		return nil, nil, presence.ErrProjection
	}
	return raw, sig, nil
}

// Exact private readiness on the same verified direct transport, no target
// list or general notification readiness. No cached ready bool.
func (p *directPresenceTransportReview) ready(ctx context.Context, keys presence.DirectKeys, scope, inc string) error {
	if p == nil || p.client == nil {
		return presence.ErrProjection
	}
	endpoint, e := url.Parse(p.endpoint)
	if e != nil || endpoint.Scheme != "https" || endpoint.Hostname() != "app" || endpoint.Path != statusDirectPrivatePath {
		return presence.ErrProjection
	}
	endpoint.Path = "/internal/presence-review/v1/direct-ready"
	q, raw, mac, e := presence.SignDirectReadyRequest(keys, time.Now(), scope, inc)
	if e != nil {
		return e
	}
	r, e := http.NewRequestWithContext(ctx, "POST", endpoint.String(), bytes.NewReader(raw))
	if e != nil {
		return presence.ErrProjection
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Cache-Control", "no-store")
	r.Header.Set("X-Phara-Direct-Readiness-MAC", base64.RawStdEncoding.EncodeToString(mac))
	res, e := p.client.Do(r)
	if e != nil {
		return presence.ErrProjection
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Cache-Control") != "no-store" || res.Header.Get("Content-Type") != "application/json" || res.Header.Get("Content-Encoding") != "" {
		return presence.ErrProjection
	}
	values := res.Header.Values("X-Phara-Direct-Readiness-MAC")
	if len(values) != 1 || len(values[0]) != 43 {
		return presence.ErrProjection
	}
	sig, e := base64.RawStdEncoding.Strict().DecodeString(values[0])
	if e != nil || len(sig) != 32 || base64.RawStdEncoding.EncodeToString(sig) != values[0] {
		return presence.ErrProjection
	}
	body, e := io.ReadAll(io.LimitReader(res.Body, 1025))
	if e != nil || len(body) == 0 || len(body) > 1024 {
		return presence.ErrProjection
	}
	return presence.VerifyDirectReadyProof(keys, time.Now(), q, raw, body, sig)
}
