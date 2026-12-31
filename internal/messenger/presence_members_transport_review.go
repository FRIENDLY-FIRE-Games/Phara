package messenger

// Exact group-only private exchange on the same independently verified app
// mTLS client. No arbitrary URL, generic request path or direct/mention MAC.
import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/url"
	"phara/internal/presence"
	"time"
)

const statusMembersPrivatePath = "/internal/presence-review/v1/members"
const statusMembersReadyPath = "/internal/presence-review/v1/members-ready"

func (p *directPresenceTransportReview) membersExchange(ctx context.Context, ready bool, ticket string, body, mac []byte) ([]byte, []byte, error) {
	if p == nil || p.client == nil {
		return nil, nil, presence.ErrProjection
	}
	u, e := url.Parse(p.endpoint)
	if e != nil || u.Scheme != "https" || u.Hostname() != "app" || u.Path != statusDirectPrivatePath || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, nil, presence.ErrProjection
	}
	path, header, max := statusMembersPrivatePath, "X-Phara-Members-Projection-MAC", presence.MembersPresenceMaxBytes
	if ready {
		path, header, max = statusMembersReadyPath, "X-Phara-Members-Readiness-MAC", 1024
		if ticket != "" {
			return nil, nil, presence.ErrProjection
		}
	} else if len(ticket) == 0 || len(ticket) > 2048 {
		return nil, nil, presence.ErrProjection
	}
	if len(body) == 0 || len(body) > max || len(mac) != 32 {
		return nil, nil, presence.ErrProjection
	}
	u.Path = path
	r, e := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if e != nil {
		return nil, nil, presence.ErrProjection
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Cache-Control", "no-store")
	if !ready {
		r.Header.Set("X-Phara-Capability", ticket)
	}
	r.Header.Set(header, base64.RawStdEncoding.EncodeToString(mac))
	res, e := p.client.Do(r)
	if e != nil {
		return nil, nil, presence.ErrProjection
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Cache-Control") != "no-store" || res.Header.Get("Content-Type") != "application/json" || res.Header.Get("Content-Encoding") != "" {
		return nil, nil, presence.ErrProjection
	}
	values := res.Header.Values(header)
	if len(values) != 1 || len(values[0]) != 43 {
		return nil, nil, presence.ErrProjection
	}
	sig, e := base64.RawStdEncoding.Strict().DecodeString(values[0])
	if e != nil || len(sig) != 32 || base64.RawStdEncoding.EncodeToString(sig) != values[0] {
		return nil, nil, presence.ErrProjection
	}
	raw, e := io.ReadAll(io.LimitReader(res.Body, int64(max+1)))
	if e != nil || len(raw) == 0 || len(raw) > max {
		return nil, nil, presence.ErrProjection
	}
	return raw, sig, nil
}
func (p *directPresenceTransportReview) ProjectMembers(ctx context.Context, ticket string, body, mac []byte) ([]byte, []byte, error) {
	return p.membersExchange(ctx, false, ticket, body, mac)
}
func (p *directPresenceTransportReview) readyMembers(ctx context.Context, keys presence.DirectKeys, scope, inc string) error {
	k := presence.MembersReadinessKeys(keys)
	q, b, m, e := presence.SignDirectReadyRequest(k, time.Now(), scope, inc)
	if e != nil {
		return e
	}
	raw, sig, e := p.membersExchange(ctx, true, "", b, m)
	if e != nil {
		return e
	}
	return presence.VerifyDirectReadyProof(k, time.Now(), q, b, raw, sig)
}
