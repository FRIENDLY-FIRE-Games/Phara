package presence

// Review-only private directional protocol. Do not mount ordinary routes or
// reuse ordinary event keys/allowlists. A trusted Messenger service constructs
// requests only after its current capability and direct-pair membership check.
import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"phara/internal/platform"
)

const DirectProjectionTTL = 2 * time.Second
const maxDirectProjectionBytes = 2048

var ErrProjection = errors.New("presence projection unavailable")

type DirectRequest struct {
	ID           string `json:"id"`
	Scope        string `json:"scope"`
	Incarnation  string `json:"incarnation"`
	Channel      string `json:"channel"`
	Viewer       int64  `json:"viewer"`
	Target       int64  `json:"target"`
	SessionID    string `json:"sessionId"`
	Epoch        int64  `json:"epoch"`
	TicketDigest string `json:"ticketDigest"`
	IssuedAt     int64  `json:"issuedAtMs"`
	ExpiresAt    int64  `json:"expiresAtMs"`
}
type DirectResponse struct {
	RequestID     string     `json:"requestId"`
	RequestDigest string     `json:"requestDigest"`
	ExpiresAt     int64      `json:"expiresAtMs"`
	Projection    Projection `json:"projection"`
}

// Separate direction keys and explicit purpose; never share with existing
// platform event/webhook/service credentials. Separate configuration review.
type DirectKeys struct{ Request, Response []byte }

func (k DirectKeys) valid() bool {
	return len(k.Request) == 32 && len(k.Response) == 32 && !hmac.Equal(k.Request, k.Response)
}
func digest(raw []byte) string { d := sha256.Sum256(raw); return hex.EncodeToString(d[:]) }
func directMAC(key []byte, purpose string, body []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte("phara-presence-direct-v1:" + purpose + "\x00"))
	m.Write(body)
	return m.Sum(nil)
}
func (q DirectRequest) valid(now time.Time) bool {
	n := now.UnixMilli()
	return !now.IsZero() && platform.ValidID(q.ID) && platform.ValidID(q.Scope) && platform.ValidID(q.Incarnation) && platform.ValidID(q.Channel) && q.Viewer > 0 && q.Target > 0 && q.Viewer != q.Target && platform.ValidID(q.SessionID) && q.Epoch > 0 && q.IssuedAt > 0 && q.IssuedAt <= n && q.ExpiresAt > n && q.ExpiresAt-q.IssuedAt <= DirectProjectionTTL.Milliseconds() && len(q.TicketDigest) == 64
}

// Caller has already verified the real ticket and direct pair. Ticket itself
// is not embedded in this record/response and never logged; the eventual
// restricted transport passes it separately to the owner verifier.
func SignDirectRequest(keys DirectKeys, now time.Time, cap platform.Capability, ticket, incarnation, channel string, target int64) (DirectRequest, []byte, []byte, error) {
	q := DirectRequest{ID: platform.RandomID(), Scope: cap.ServerScope, Incarnation: incarnation, Channel: channel, Viewer: cap.Subject, Target: target, SessionID: cap.SessionID, Epoch: cap.SessionEpoch, TicketDigest: digest([]byte(ticket)), IssuedAt: now.UnixMilli(), ExpiresAt: now.Add(DirectProjectionTTL).UnixMilli()}
	if exp := cap.ExpiresAt * 1000; exp < q.ExpiresAt {
		q.ExpiresAt = exp
	}
	if !keys.valid() || len(ticket) == 0 || len(ticket) > 2048 || !cap.Has("messenger:access") || !q.valid(now) {
		return DirectRequest{}, nil, nil, ErrProjection
	}
	body, e := json.Marshal(q)
	if e != nil {
		return DirectRequest{}, nil, nil, e
	}
	return q, body, directMAC(keys.Request, "request", body), nil
}
func VerifyDirectRequest(keys DirectKeys, now time.Time, body, mac []byte, ticket string) (DirectRequest, error) {
	var q DirectRequest
	if !keys.valid() || len(body) == 0 || len(body) > maxDirectProjectionBytes || len(mac) != sha256.Size || !hmac.Equal(mac, directMAC(keys.Request, "request", body)) || !platform.DecodeStrictJSON(body, &q) || !q.valid(now) || len(ticket) == 0 || len(ticket) > 2048 || q.TicketDigest != digest([]byte(ticket)) {
		return DirectRequest{}, ErrProjection
	}
	return q, nil
}
func (q DirectRequest) Matches(cap platform.Capability) bool {
	return q.Scope == cap.ServerScope && q.Viewer == cap.Subject && q.SessionID == cap.SessionID && q.Epoch == cap.SessionEpoch && cap.Has("messenger:access") && q.ExpiresAt <= cap.ExpiresAt*1000
}
func validProjection(p Projection, now time.Time) bool {
	if p.Status != Online && p.Status != Away && p.Status != DND && p.Status != Offline {
		return false
	}
	if p.LastConfirmedOnline != nil && (p.Status != Offline || p.LastConfirmedOnline.IsZero() || p.LastConfirmedOnline.After(now)) {
		return false
	}
	if p.Label != nil && (!platform.ValidID(p.Label.ID) || !validName(p.Label.Name) || len(p.Label.Emoji) == 0 || len(p.Label.Emoji) > 128) {
		return false
	}
	return true
}

// Called by the owner after actual request/current viewer and target checks.
// A signed response carries only the privacy projection, no account settings,
// sessions, schedule, activity timestamp, raw ticket or role details.
func SignDirectResponse(keys DirectKeys, now time.Time, q DirectRequest, requestBody []byte, p Projection) ([]byte, []byte, error) {
	if !keys.valid() || !q.valid(now) || !validProjection(p, now) || len(requestBody) == 0 || len(requestBody) > maxDirectProjectionBytes {
		return nil, nil, ErrProjection
	}
	var exact DirectRequest
	if !platform.DecodeStrictJSON(requestBody, &exact) || exact != q {
		return nil, nil, ErrProjection
	}
	b, e := json.Marshal(DirectResponse{RequestID: q.ID, RequestDigest: digest(requestBody), ExpiresAt: q.ExpiresAt, Projection: p})
	if e != nil {
		return nil, nil, e
	}
	return b, directMAC(keys.Response, "response", b), nil
}

// Caller must consume its one pending request only once, recheck scope/current
// viewer/DM pair and never cache the result as unrestricted person data.
func VerifyDirectResponse(keys DirectKeys, now time.Time, q DirectRequest, requestBody, body, mac []byte) (Projection, error) {
	var r DirectResponse
	var exact DirectRequest
	if !keys.valid() || !q.valid(now) || len(requestBody) == 0 || len(requestBody) > maxDirectProjectionBytes || !platform.DecodeStrictJSON(requestBody, &exact) || exact != q || len(body) == 0 || len(body) > maxDirectProjectionBytes || len(mac) != sha256.Size || !hmac.Equal(mac, directMAC(keys.Response, "response", body)) || !platform.DecodeStrictJSON(body, &r) || r.RequestID != q.ID || r.RequestDigest != digest(requestBody) || r.ExpiresAt != q.ExpiresAt || !validProjection(r.Projection, now) {
		return Projection{}, ErrProjection
	}
	return r.Projection, nil
}
