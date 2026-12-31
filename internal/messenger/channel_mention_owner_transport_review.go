package messenger

// Unregistered fixed private service transport. No ordinary origin or route
// is added to the gateway. Production candidate requires TLS with standard
// hostname/trust validation and dedicated credentials; never use fixture HTTP.
import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/url"
	"time"

	"phara/internal/platform"
	"phara/internal/presence"
)

type mentionOwnerTransportConfigReview struct {
	Scope, Incarnation, OwnerOrigin       string
	OwnerSchema                           int
	OwnerManifest                         string
	AudienceRequest, ReadinessRequest     []byte
	AudienceProofKeys, ReadinessProofKeys map[string]ed25519.PublicKey
	WorkerKeys                            presence.NotificationWorkerKeys
	RingRequest, RingReceipt              platform.WebhookKey
	TicketVerifier                        platform.Verifier
	// Future startup must pass actual already-configured keys; no key reuse
	// with platform/webhook or optional private DM projection.
	PlatformServiceKey, IdentityWebhookKey []byte
	DirectRequest, DirectResponse          []byte
	TLS                                    platform.PrivateMTLSConfigReview
}
type mentionOwnerTransportReview struct {
	config    mentionOwnerTransportConfigReview
	client    *http.Client
	endpoints map[string]string
}

const (
	mentionOwnerReadyPath    = "/internal/presence-review/v1/readiness"
	mentionOwnerAudiencePath = "/internal/presence-review/v1/audience"
	mentionOwnerPermitPath   = "/internal/presence-review/v1/notification-permit"
	mentionOwnerSocketPath   = "/internal/presence-review/v1/socket-current"
	mentionOwnerAppPath      = "/internal/presence-review/v1/app-current"
	mentionOwnerRingPath     = "/internal/presence-review/v1/ring-permit"
)

func validDistinctMentionSecrets(config mentionOwnerTransportConfigReview) bool {
	if !platform.ValidKeyID(config.RingRequest.ID) || !platform.ValidKeyID(config.RingReceipt.ID) || config.RingRequest.ID == config.RingReceipt.ID {
		return false
	}
	keys := [][]byte{config.AudienceRequest, config.ReadinessRequest, config.WorkerKeys.Request, config.WorkerKeys.Response, config.RingRequest.Secret, config.RingReceipt.Secret, config.PlatformServiceKey, config.IdentityWebhookKey}
	if len(config.DirectRequest) != 0 || len(config.DirectResponse) != 0 {
		keys = append(keys, config.DirectRequest, config.DirectResponse)
	}
	for i, k := range keys {
		if len(k) != 32 || bytes.Equal(k, make([]byte, 32)) {
			return false
		}
		for j := 0; j < i; j++ {
			if bytes.Equal(keys[j], k) {
				return false
			}
		}
	}
	var seen []ed25519.PublicKey
	for _, group := range []map[string]ed25519.PublicKey{config.AudienceProofKeys, config.ReadinessProofKeys, config.TicketVerifier.Keys} {
		if len(group) == 0 || len(group) > 8 {
			return false
		}
		for id, key := range group {
			if !platform.ValidKeyID(id) || len(key) != ed25519.PublicKeySize || bytes.Equal(key, make([]byte, 32)) {
				return false
			}
			for _, prior := range seen {
				if bytes.Equal(prior, key) {
					return false
				}
			}
			seen = append(seen, key)
		}
	}
	// HMAC request/response secrets also cannot be literal public-key bytes.
	for _, k := range keys {
		for _, pub := range seen {
			if bytes.Equal(k, pub) {
				return false
			}
		}
	}
	// A dedicated Ed25519 TLS key must not also be one of the protocol
	// signers or raw HMAC key material. Other TLS key types are verified by
	// TLS itself; configuration must still provision a separate credential.
	if block, _ := pem.Decode(bytes.TrimSpace(config.TLS.ClientKeyPEM)); block != nil {
		if parsed, e := x509.ParsePKCS8PrivateKey(block.Bytes); e == nil {
			if private, ok := parsed.(ed25519.PrivateKey); ok {
				pub := private.Public().(ed25519.PublicKey)
				for _, key := range keys {
					if bytes.Equal(key, private.Seed()) || bytes.Equal(key, pub) {
						return false
					}
				}
				for _, key := range seen {
					if bytes.Equal(key, pub) || bytes.Equal(key, private.Seed()) {
						return false
					}
				}
			}
		}
	}
	return true
}
func newMentionOwnerTransportReview(config mentionOwnerTransportConfigReview) (*mentionOwnerTransportReview, error) {
	if !platform.ValidID(config.Scope) || !platform.ValidID(config.Incarnation) || config.OwnerSchema <= 71 || !presence.ValidMentionRuntimeManifest(config.OwnerManifest) || config.TicketVerifier.Scope != config.Scope || config.TicketVerifier.Audience != "messenger" || !validDistinctMentionSecrets(config) {
		return nil, errMentionReviewOwnerOracleRequired
	}
	validated, e := platform.InternalEndpoint(config.OwnerOrigin, "app", "/readyz")
	if e != nil {
		return nil, e
	}
	u, e := url.Parse(validated)
	if e != nil || u.Hostname() != "app" || u.Scheme != "https" {
		return nil, errMentionReviewOwnerOracleRequired
	}
	// Explicit closed private review paths, not arbitrary client input or a
	// gateway allowlist expansion. Actual owner listener/config remains unregistered.
	endpoints := map[string]string{}
	for _, path := range []string{mentionOwnerReadyPath, mentionOwnerAudiencePath, mentionOwnerPermitPath, mentionOwnerSocketPath, mentionOwnerAppPath, mentionOwnerRingPath} {
		v := *u
		v.Path = path
		endpoints[path] = v.String()
	}
	client, e := platform.NewPrivateMTLSClientReview(config.TLS, "app", presence.NotificationPermitTTL)
	if e != nil {
		return nil, e
	}
	// Parsed TLS credentials remain transport-owned; do not keep PEM copies in the protocol config.
	config.TLS = platform.PrivateMTLSConfigReview{}
	// Freeze current protocol configuration too. A later caller mutation is
	// not an authorized key rotation and must not change this transport.
	clone := func(v []byte) []byte { return append([]byte(nil), v...) }
	config.AudienceRequest = clone(config.AudienceRequest)
	config.ReadinessRequest = clone(config.ReadinessRequest)
	config.WorkerKeys.Request = clone(config.WorkerKeys.Request)
	config.WorkerKeys.Response = clone(config.WorkerKeys.Response)
	config.RingRequest.Secret = clone(config.RingRequest.Secret)
	config.RingReceipt.Secret = clone(config.RingReceipt.Secret)
	config.PlatformServiceKey = clone(config.PlatformServiceKey)
	config.IdentityWebhookKey = clone(config.IdentityWebhookKey)
	config.DirectRequest = clone(config.DirectRequest)
	config.DirectResponse = clone(config.DirectResponse)
	cloneKeys := func(m map[string]ed25519.PublicKey) map[string]ed25519.PublicKey {
		res := make(map[string]ed25519.PublicKey, len(m))
		for id, key := range m {
			res[id] = clone(key)
		}
		return res
	}
	config.AudienceProofKeys = cloneKeys(config.AudienceProofKeys)
	config.ReadinessProofKeys = cloneKeys(config.ReadinessProofKeys)
	config.TicketVerifier.Keys = cloneKeys(config.TicketVerifier.Keys)
	exp := make(map[string]time.Time, len(config.TicketVerifier.KeyNotAfter))
	for id, v := range config.TicketVerifier.KeyNotAfter {
		exp[id] = v
	}
	config.TicketVerifier.KeyNotAfter = exp
	return &mentionOwnerTransportReview{config: config, client: client, endpoints: endpoints}, nil
}
func (t *mentionOwnerTransportReview) exchange(ctx context.Context, path, ticket, requestHeader, responseHeader string, body, mac []byte, bound, sigLength int) ([]byte, []byte, error) {
	return t.exchangeCurrent(ctx, path, ticket, "", requestHeader, responseHeader, body, mac, bound, sigLength)
}
func (t *mentionOwnerTransportReview) exchangeCurrent(ctx context.Context, path, ticket, handle, requestHeader, responseHeader string, body, mac []byte, bound, sigLength int) ([]byte, []byte, error) {
	if t == nil || t.client == nil || len(body) == 0 || len(body) > bound || len(mac) != 32 || t.endpoints[path] == "" {
		return nil, nil, errMentionReviewOwnerOracleRequired
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, t.endpoints[path], bytes.NewReader(body))
	if e != nil {
		return nil, nil, e
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cache-Control", "no-store")
	req.Header.Set(requestHeader, base64.RawURLEncoding.EncodeToString(mac))
	if ticket != "" {
		if len(ticket) > 2048 {
			return nil, nil, errMentionReviewOwnerOracleRequired
		}
		req.Header.Set("X-Phara-Capability", ticket)
	}
	if path == mentionOwnerSocketPath {
		if len(handle) != 43 || ticket == "" {
			return nil, nil, errMentionReviewOwnerOracleRequired
		}
		req.Header.Set("X-Phara-Presence-Handle", handle)
	} else if handle != "" {
		return nil, nil, errMentionReviewOwnerOracleRequired
	}
	res, e := t.client.Do(req)
	if e != nil {
		return nil, nil, errMentionReviewOwnerOracleRequired
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.Header.Get("Cache-Control") != "no-store" || res.Header.Get("Content-Type") != "application/json" {
		return nil, nil, errMentionReviewOwnerOracleRequired
	}
	headers := res.Header.Values(responseHeader)
	if len(headers) != 1 {
		return nil, nil, errMentionReviewOwnerOracleRequired
	}
	sig, e := base64.RawURLEncoding.Strict().DecodeString(headers[0])
	if e != nil || len(sig) != sigLength {
		return nil, nil, errMentionReviewOwnerOracleRequired
	}
	raw, e := io.ReadAll(io.LimitReader(res.Body, int64(bound)+1))
	if e != nil || len(raw) == 0 || len(raw) > bound {
		return nil, nil, errMentionReviewOwnerOracleRequired
	}
	return raw, sig, nil
}
func (t *mentionOwnerTransportReview) readiness(ctx context.Context) (bool, error) {
	c := t.config
	q, body, mac, e := presence.SignMentionRuntimeReadinessRequest(c.ReadinessRequest, time.Now(), c.Scope, c.Incarnation, c.OwnerSchema, c.OwnerManifest)
	if e != nil {
		return false, e
	}
	raw, sig, e := t.exchange(ctx, mentionOwnerReadyPath, "", "X-Phara-Review-Readiness-MAC", "X-Phara-Review-Readiness-Signature", body, mac, 4096, ed25519.SignatureSize)
	if e != nil {
		return false, e
	}
	ready, e := presence.VerifyMentionRuntimeReadinessProof(c.ReadinessProofKeys, time.Now(), q, body, raw, sig)
	if e != nil {
		return false, e
	}
	return ready.Here, nil
}
func (t *mentionOwnerTransportReview) audience(ctx context.Context, ticket string, b mentionReviewAudienceBinding) (mentionReviewSignedOwner, error) {
	c := t.config
	if b.Scope != c.Scope || b.Incarnation != c.Incarnation {
		return mentionReviewSignedOwner{}, errMentionReviewUnavailable
	}
	cap, e := c.TicketVerifier.Verify(ticket, time.Now())
	if e != nil {
		return mentionReviewSignedOwner{}, e
	}
	_, body, mac, e := presence.SignChannelMentionAudienceRequest(c.AudienceRequest, time.Now(), cap, ticket, b)
	if e != nil {
		return mentionReviewSignedOwner{}, e
	}
	raw, sig, e := t.exchange(ctx, mentionOwnerAudiencePath, ticket, "X-Phara-Audience-MAC", "X-Phara-Audience-Signature", body, mac, presence.ChannelMentionAudienceMaxBytes, ed25519.SignatureSize)
	if e != nil {
		return mentionReviewSignedOwner{}, e
	}
	proof := mentionReviewSignedOwner{Body: raw, Signature: sig}
	if _, e = verifyMentionReviewOwner(b, proof, c.AudienceProofKeys, time.Now(), b.Kinds&mentionReviewHere != 0); e != nil {
		return mentionReviewSignedOwner{}, e
	}
	return proof, nil
}
func (t *mentionOwnerTransportReview) permit(ctx context.Context, q mentionReviewOwnerRequest) (mentionReviewOwnerResponse, error) {
	if q.q.Intent.Scope != t.config.Scope || q.q.Intent.Incarnation != t.config.Incarnation {
		return mentionReviewOwnerResponse{}, errMentionReviewOwnerOracleRequired
	}
	exact, e := presence.VerifyNotificationWorkerRequest(t.config.WorkerKeys, time.Now(), q.body, q.mac)
	if e != nil || exact != q.q {
		return mentionReviewOwnerResponse{}, errMentionReviewOwnerOracleRequired
	}
	raw, mac, e := t.exchange(ctx, mentionOwnerPermitPath, "", "X-Phara-Notification-Worker-MAC", "X-Phara-Notification-Owner-MAC", q.body, q.mac, 4096, 32)
	if e != nil {
		return mentionReviewOwnerResponse{}, e
	}
	if _, e = presence.VerifyNotificationWorkerReceipt(t.config.WorkerKeys, time.Now(), q.q, q.body, raw, mac); e != nil {
		return mentionReviewOwnerResponse{}, e
	}
	return mentionReviewOwnerResponse{raw, mac}, nil
}

func (t *mentionOwnerTransportReview) socketCurrent(ctx context.Context, ticket, handle string, q presence.MentionCurrentSocketRequest, raw, mac []byte) ([]byte, []byte, error) {
	if t == nil || q.Intent.Scope != t.config.Scope || q.Intent.Incarnation != t.config.Incarnation {
		return nil, nil, errMentionReviewOwnerOracleRequired
	}
	now := time.Now()
	exact, e := presence.VerifyMentionCurrentSocketRequest(t.config.WorkerKeys, now, ticket, handle, raw, mac)
	if e != nil || exact != q {
		return nil, nil, errMentionReviewOwnerOracleRequired
	}
	cap, e := t.config.TicketVerifier.Verify(ticket, now)
	if e != nil || !q.Matches(cap) {
		return nil, nil, errMentionReviewOwnerOracleRequired
	}
	body, sig, e := t.exchangeCurrent(ctx, mentionOwnerSocketPath, ticket, handle, "X-Phara-Socket-Current-MAC", "X-Phara-Socket-Owner-MAC", raw, mac, 8192, 32)
	if e != nil {
		return nil, nil, e
	}
	if _, e = presence.VerifyMentionCurrentSocketProof(t.config.WorkerKeys, time.Now(), q, raw, body, sig); e != nil {
		return nil, nil, e
	}
	return body, sig, nil
}
func (t *mentionOwnerTransportReview) appCurrent(ctx context.Context, ticket string, q presence.MentionCurrentAppRequest, raw, mac []byte) ([]byte, []byte, error) {
	if t == nil || q.Binding.Socket.Intent.Scope != t.config.Scope || q.Binding.Socket.Intent.Incarnation != t.config.Incarnation {
		return nil, nil, errMentionReviewOwnerOracleRequired
	}
	canonical, e := json.Marshal(q)
	if e != nil || !bytes.Equal(canonical, raw) {
		return nil, nil, errMentionReviewOwnerOracleRequired
	}
	now := time.Now()
	exact, _, e := presence.VerifyMentionCurrentAppRequest(t.config.WorkerKeys, now, ticket, raw, mac)
	if e != nil || exact.ID != q.ID || exact.Operation != q.Operation {
		return nil, nil, errMentionReviewOwnerOracleRequired
	}
	cap, e := t.config.TicketVerifier.Verify(ticket, now)
	if e != nil || !q.Binding.Socket.Matches(cap) {
		return nil, nil, errMentionReviewOwnerOracleRequired
	}
	body, sig, e := t.exchangeCurrent(ctx, mentionOwnerAppPath, ticket, "", "X-Phara-App-Current-MAC", "X-Phara-App-Owner-MAC", raw, mac, 8192, 32)
	if e != nil {
		return nil, nil, e
	}
	if _, e = presence.VerifyMentionCurrentAppReceipt(t.config.WorkerKeys, time.Now(), ticket, q, raw, body, sig); e != nil {
		return nil, nil, e
	}
	return body, sig, nil
}
