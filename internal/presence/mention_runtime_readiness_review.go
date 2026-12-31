package presence

// Unregistered private owner readiness contract. A self-only menu capability
// is not authority for any of these purposes. No production manifest or
// numbered migration is assigned here.
import (
	"bytes"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"phara/internal/platform"
)

const MentionRuntimeReadinessTTL = 2 * time.Second
const mentionRuntimeReadinessDomain = "phara-mention-runtime-readiness-v1"

type MentionRuntimeReadinessRequest struct {
	Scope, Incarnation, Challenge string
	OwnerSchema                   int
	OwnerManifest                 string
	IssuedAt, ExpiresAt           int64
}
type MentionRuntimeReadinessCapabilities struct {
	Audience, WorkerReserveConsume, CurrentPreferences, CurrentQuiet, RuntimeLease, SocketNegotiation, AppAcceptance bool
	Here                                                                                                             bool
}
type MentionRuntimeReadinessProof struct {
	Domain, KeyID, Scope, Incarnation, Challenge, RequestDigest string
	OwnerSchema                                                 int
	OwnerManifest                                               string
	Capabilities                                                MentionRuntimeReadinessCapabilities
	IssuedAt, ExpiresAt                                         int64
}

func ValidMentionRuntimeManifest(v string) bool {
	if len(v) != 64 || v != strings.ToLower(v) {
		return false
	}
	b, e := hex.DecodeString(v)
	return e == nil && len(b) == 32 && !bytes.Equal(b, make([]byte, 32))
}
func (q MentionRuntimeReadinessRequest) valid(now time.Time) bool {
	n := now.UnixMilli()
	return !now.IsZero() && platform.ValidID(q.Scope) && platform.ValidID(q.Incarnation) && platform.ValidID(q.Challenge) && q.OwnerSchema > 71 && ValidMentionRuntimeManifest(q.OwnerManifest) && q.IssuedAt > 0 && q.IssuedAt <= n && q.ExpiresAt > n && q.ExpiresAt-q.IssuedAt <= MentionRuntimeReadinessTTL.Milliseconds()
}
func (c MentionRuntimeReadinessCapabilities) Ready() bool {
	return c.Audience && c.WorkerReserveConsume && c.CurrentPreferences && c.CurrentQuiet && c.RuntimeLease && c.SocketNegotiation && c.AppAcceptance
}
func readinessMAC(key, body []byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(mentionRuntimeReadinessDomain + ":request\x00"))
	h.Write(body)
	return h.Sum(nil)
}
func SignMentionRuntimeReadinessRequest(key []byte, now time.Time, scope, inc string, schema int, manifest string) (MentionRuntimeReadinessRequest, []byte, []byte, error) {
	q := MentionRuntimeReadinessRequest{Scope: scope, Incarnation: inc, Challenge: platform.RandomID(), OwnerSchema: schema, OwnerManifest: manifest, IssuedAt: now.UnixMilli(), ExpiresAt: now.Add(MentionRuntimeReadinessTTL).UnixMilli()}
	if len(key) != 32 || !q.valid(now) {
		return MentionRuntimeReadinessRequest{}, nil, nil, ErrProjection
	}
	raw, e := json.Marshal(q)
	if e != nil {
		return MentionRuntimeReadinessRequest{}, nil, nil, e
	}
	return q, raw, readinessMAC(key, raw), nil
}
func VerifyMentionRuntimeReadinessRequest(key []byte, now time.Time, body, mac []byte) (MentionRuntimeReadinessRequest, error) {
	var q MentionRuntimeReadinessRequest
	if len(key) != 32 || len(body) == 0 || len(body) > 4096 || len(mac) != sha256.Size || !hmac.Equal(mac, readinessMAC(key, body)) || !platform.DecodeStrictJSON(body, &q) || !q.valid(now) {
		return MentionRuntimeReadinessRequest{}, ErrProjection
	}
	canonical, e := json.Marshal(q)
	if e != nil || !bytes.Equal(body, canonical) {
		return MentionRuntimeReadinessRequest{}, ErrProjection
	}
	return q, nil
}

// Future owner caller must derive schema, manifest and every purpose from
// actual verified deployed authority, never echo caller-supplied readiness.
func SignMentionRuntimeReadinessProof(signer platform.Signer, now time.Time, q MentionRuntimeReadinessRequest, request []byte, actualSchema int, actualManifest string, actual MentionRuntimeReadinessCapabilities) ([]byte, []byte, error) {
	var exact MentionRuntimeReadinessRequest
	if len(signer.Key) != ed25519.PrivateKeySize || !platform.ValidKeyID(signer.KeyID) || !q.valid(now) || !platform.DecodeStrictJSON(request, &exact) || exact != q || actualSchema != q.OwnerSchema || actualManifest != q.OwnerManifest || !actual.Ready() {
		return nil, nil, ErrProjection
	}
	p := MentionRuntimeReadinessProof{Domain: mentionRuntimeReadinessDomain, KeyID: signer.KeyID, Scope: q.Scope, Incarnation: q.Incarnation, Challenge: q.Challenge, RequestDigest: digest(request), OwnerSchema: actualSchema, OwnerManifest: actualManifest, Capabilities: actual, IssuedAt: now.UnixMilli(), ExpiresAt: q.ExpiresAt}
	raw, e := json.Marshal(p)
	if e != nil {
		return nil, nil, e
	}
	return raw, ed25519.Sign(signer.Key, raw), nil
}
func VerifyMentionRuntimeReadinessProof(keys map[string]ed25519.PublicKey, now time.Time, q MentionRuntimeReadinessRequest, request, body, sig []byte) (MentionRuntimeReadinessCapabilities, error) {
	var p MentionRuntimeReadinessProof
	var exact MentionRuntimeReadinessRequest
	n := now.UnixMilli()
	if !q.valid(now) || !platform.DecodeStrictJSON(request, &exact) || exact != q || len(body) == 0 || len(body) > 4096 || len(sig) != ed25519.SignatureSize || !platform.DecodeStrictJSON(body, &p) || !platform.ValidKeyID(p.KeyID) || len(keys[p.KeyID]) != ed25519.PublicKeySize || !ed25519.Verify(keys[p.KeyID], body, sig) || p.Domain != mentionRuntimeReadinessDomain || p.Scope != q.Scope || p.Incarnation != q.Incarnation || p.Challenge != q.Challenge || p.RequestDigest != digest(request) || p.OwnerSchema != q.OwnerSchema || p.OwnerManifest != q.OwnerManifest || p.IssuedAt < q.IssuedAt || p.IssuedAt > n || p.ExpiresAt != q.ExpiresAt || p.ExpiresAt <= n || !p.Capabilities.Ready() {
		return MentionRuntimeReadinessCapabilities{}, ErrProjection
	}
	return p.Capabilities, nil
}
