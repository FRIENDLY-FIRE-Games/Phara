package presence

// Direct-only private peer health. No account IDs, tickets, status or
// permission to send/notify. Separate directional domain from projection.
import (
	"bytes"
	"crypto/hmac"
	"encoding/json"
	"time"

	"phara/internal/platform"
)

const DirectOwnerReleaseSchema = 72 // exact measured additive quiet owner storage; capability still separately gated
const DirectMessengerReleaseSchema = 11 // exact registered Messenger M011; reject older or unreviewed newer ledgers
const DirectReadinessTTL = 2 * time.Second

type DirectReadyRequest struct {
	Scope, Incarnation, Challenge string
	OwnerSchema, MessengerSchema  int
	IssuedAt, ExpiresAt           int64
}
type DirectReadyProof struct {
	Request       DirectReadyRequest
	RequestDigest string
}

func (k DirectKeys) readyValid() bool {
	return k.valid() && !hmac.Equal(k.Request, make([]byte, 32)) && !hmac.Equal(k.Response, make([]byte, 32))
}
func (q DirectReadyRequest) valid(now time.Time) bool {
	return platform.ValidID(q.Scope) && platform.ValidID(q.Incarnation) && platform.ValidID(q.Challenge) && q.OwnerSchema == DirectOwnerReleaseSchema && q.MessengerSchema == DirectMessengerReleaseSchema && q.IssuedAt > 0 && q.IssuedAt <= now.UnixMilli() && q.ExpiresAt > now.UnixMilli() && q.ExpiresAt-q.IssuedAt == DirectReadinessTTL.Milliseconds()
}
func SignDirectReadyRequest(k DirectKeys, now time.Time, scope, inc string) (DirectReadyRequest, []byte, []byte, error) {
	q := DirectReadyRequest{Scope: scope, Incarnation: inc, Challenge: platform.RandomID(), OwnerSchema: DirectOwnerReleaseSchema, MessengerSchema: DirectMessengerReleaseSchema, IssuedAt: now.UnixMilli(), ExpiresAt: now.Add(DirectReadinessTTL).UnixMilli()}
	if !k.readyValid() || !q.valid(now) {
		return DirectReadyRequest{}, nil, nil, ErrProjection
	}
	raw, e := json.Marshal(q)
	if e != nil {
		return DirectReadyRequest{}, nil, nil, e
	}
	return q, raw, directMAC(k.Request, "direct-ready-request-v1", raw), nil
}
func VerifyDirectReadyRequest(k DirectKeys, now time.Time, raw, mac []byte) (DirectReadyRequest, error) {
	var q DirectReadyRequest
	if !k.readyValid() || len(raw) == 0 || len(raw) > 1024 || len(mac) != 32 || !hmac.Equal(mac, directMAC(k.Request, "direct-ready-request-v1", raw)) || !platform.DecodeStrictJSON(raw, &q) || !q.valid(now) {
		return DirectReadyRequest{}, ErrProjection
	}
	canonical, e := json.Marshal(q)
	if e != nil || !bytes.Equal(canonical, raw) {
		return DirectReadyRequest{}, ErrProjection
	}
	return q, nil
}
func SignDirectReadyProof(k DirectKeys, now time.Time, q DirectReadyRequest, raw []byte) ([]byte, []byte, error) {
	canonical, e := json.Marshal(q)
	if !k.readyValid() || e != nil || !bytes.Equal(raw, canonical) || !q.valid(now) {
		return nil, nil, ErrProjection
	}
	p := DirectReadyProof{Request: q, RequestDigest: digest(raw)}
	b, e := json.Marshal(p)
	if e != nil {
		return nil, nil, e
	}
	return b, directMAC(k.Response, "direct-ready-response-v1", b), nil
}
func VerifyDirectReadyProof(k DirectKeys, now time.Time, q DirectReadyRequest, request, body, mac []byte) error {
	var p DirectReadyProof
	canonicalRequest, e := json.Marshal(q)
	if e != nil || !bytes.Equal(canonicalRequest, request) {
		return ErrProjection
	}
	if !k.readyValid() || !q.valid(now) || len(body) == 0 || len(body) > 1024 || len(mac) != 32 || !hmac.Equal(mac, directMAC(k.Response, "direct-ready-response-v1", body)) || !platform.DecodeStrictJSON(body, &p) || p.Request != q || p.RequestDigest != digest(request) {
		return ErrProjection
	}
	canonical, e := json.Marshal(p)
	if e != nil || !bytes.Equal(canonical, body) {
		return ErrProjection
	}
	return nil
}
