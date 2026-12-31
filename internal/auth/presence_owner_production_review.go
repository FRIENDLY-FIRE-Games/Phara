package auth

// Unregistered release constructor. No ordinary caller, config install or
// migration. Empty compiled release pins keep positive production readiness
// impossible even with caller/config-supplied keys or a draft schema overlay.
import (
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"phara/internal/platform"
	"phara/internal/presence"
	"strconv"
	"time"
)

const reviewedPresenceOwnerSchema = 0
const reviewedPresenceOwnerManifest = ""
const reviewedPresenceOwnerLifecycle = false
const presenceOwnerDirectPrivatePath = "/internal/presence-review/v1/direct"

var errPresenceOwnerProductionReview = errors.New("presence owner production review unavailable")

type ownerPresenceProductionConfig struct {
	Enabled                                bool
	Scope, Incarnation                     string
	PrivateHost                            string // exact app DNS plus approved private listener port
	SchemaVersion                          int
	Manifest                               string
	PeerSPKI                               [32]byte
	Direct                                 presence.DirectKeys
	Worker                                 presence.NotificationWorkerKeys
	QuietForward, QuietReceipt             platform.WebhookKey
	RingRequest, RingReceipt               platform.WebhookKey
	ReadinessRequest, AudienceRequest      []byte
	PlatformServiceKey, IdentityWebhookKey []byte
	ReadinessSigner, AudienceSigner        ed25519.PrivateKey
	ReadinessKeyID, AudienceKeyID          string
	Verifier                               platform.Verifier
}
type ownerPresenceProductionReview struct {
	service *Service
	config  ownerPresenceProductionConfig
}

func nonzeroReviewKey(raw []byte) bool {
	if len(raw) != 32 {
		return false
	}
	var zero [32]byte
	return !hmac.Equal(raw, zero[:])
}
func ownerPresenceProductionConfigValid(c ownerPresenceProductionConfig) bool {
	host, port, e := net.SplitHostPort(c.PrivateHost)
	number, parseErr := strconv.Atoi(port)
	if e != nil || parseErr != nil || host != "app" || number < 1 || number > 65535 || port != strconv.Itoa(number) || c.PrivateHost != "app:8443" {
		return false
	}
	if !c.Enabled || !platform.ValidID(c.Scope) || !platform.ValidID(c.Incarnation) || c.SchemaVersion <= 71 || len(c.Manifest) != 64 || !nonzeroReviewKey(c.PeerSPKI[:]) || !platform.ValidKeyID(c.QuietForward.ID) || !platform.ValidKeyID(c.QuietReceipt.ID) || c.QuietForward.ID == c.QuietReceipt.ID || !platform.ValidKeyID(c.RingRequest.ID) || !platform.ValidKeyID(c.RingReceipt.ID) || c.RingRequest.ID == c.RingReceipt.ID || c.RingRequest.ID == c.QuietForward.ID || c.RingRequest.ID == c.QuietReceipt.ID || c.RingReceipt.ID == c.QuietForward.ID || c.RingReceipt.ID == c.QuietReceipt.ID || c.Verifier.Scope != c.Scope || c.Verifier.Audience != "messenger" || len(c.Verifier.Keys) == 0 || len(c.Verifier.Keys) > 8 {
		return false
	}
	manifest, e := hex.DecodeString(c.Manifest)
	if e != nil || !nonzeroReviewKey(manifest) || hex.EncodeToString(manifest) != c.Manifest {
		return false
	}
	if len(c.ReadinessSigner) != ed25519.PrivateKeySize || len(c.AudienceSigner) != ed25519.PrivateKeySize || !platform.ValidKeyID(c.ReadinessKeyID) || !platform.ValidKeyID(c.AudienceKeyID) || c.ReadinessKeyID == c.AudienceKeyID {
		return false
	}
	if !hmac.Equal(c.ReadinessSigner, ed25519.NewKeyFromSeed(c.ReadinessSigner.Seed())) || !hmac.Equal(c.AudienceSigner, ed25519.NewKeyFromSeed(c.AudienceSigner.Seed())) {
		return false
	}
	keys := [][]byte{c.Direct.Request, c.Direct.Response, c.Worker.Request, c.Worker.Response, c.QuietForward.Secret, c.QuietReceipt.Secret, c.RingRequest.Secret, c.RingReceipt.Secret, c.ReadinessRequest, c.AudienceRequest, c.PlatformServiceKey, c.IdentityWebhookKey, c.ReadinessSigner.Seed(), c.AudienceSigner.Seed()}
	for i, k := range keys {
		if !nonzeroReviewKey(k) {
			return false
		}
		for _, other := range keys[:i] {
			if hmac.Equal(k, other) {
				return false
			}
		}
	}
	readPub, audPub := c.ReadinessSigner.Public().(ed25519.PublicKey), c.AudienceSigner.Public().(ed25519.PublicKey)
	if hmac.Equal(readPub, audPub) {
		return false
	}
	// No raw HMAC key is also an Ed25519 public key, and pinned ticket
	// verifiers must not alias one another or a dedicated purpose signer.
	seen := []ed25519.PublicKey{readPub, audPub}
	for _, key := range keys {
		if hmac.Equal(key, readPub) || hmac.Equal(key, audPub) {
			return false
		}
	}
	for id, key := range c.Verifier.Keys {
		if !platform.ValidKeyID(id) || id == c.ReadinessKeyID || id == c.AudienceKeyID || len(key) != ed25519.PublicKeySize || !nonzeroReviewKey(key) || hmac.Equal(readPub, key) || hmac.Equal(audPub, key) {
			return false
		}
		for _, other := range seen {
			if hmac.Equal(other, key) {
				return false
			}
		}
		for _, secret := range keys {
			if hmac.Equal(secret, key) {
				return false
			}
		}
		seen = append(seen, key)
	}
	return true
}

// Do not accept a caller supplied "ready" boolean. Numbered manifest and
// actual integrated durable fanout+provider review must be compiled and
// approved before any positive constructor/advertisement. OFF is inert.
func (s *Service) newOwnerPresenceProductionReview(ctx context.Context, c ownerPresenceProductionConfig) (*ownerPresenceProductionReview, error) {
	if !c.Enabled {
		return nil, nil
	}
	if !ownerPresenceProductionConfigValid(c) || !reviewedPresenceOwnerLifecycle || reviewedPresenceOwnerSchema <= 71 || reviewedPresenceOwnerManifest == "" || c.SchemaVersion != reviewedPresenceOwnerSchema || c.Manifest != reviewedPresenceOwnerManifest {
		return nil, errPresenceOwnerProductionReview
	}
	// Freeze key/config copies before construction; callers cannot rotate them
	// indirectly after readiness. Rotation demands new checked startup context.
	clone := func(v []byte) []byte { return append([]byte(nil), v...) }
	c.Direct.Request = clone(c.Direct.Request)
	c.Direct.Response = clone(c.Direct.Response)
	c.Worker.Request = clone(c.Worker.Request)
	c.Worker.Response = clone(c.Worker.Response)
	c.QuietForward.Secret = clone(c.QuietForward.Secret)
	c.QuietReceipt.Secret = clone(c.QuietReceipt.Secret)
	c.RingRequest.Secret = clone(c.RingRequest.Secret)
	c.RingReceipt.Secret = clone(c.RingReceipt.Secret)
	c.PlatformServiceKey = clone(c.PlatformServiceKey)
	c.IdentityWebhookKey = clone(c.IdentityWebhookKey)
	c.ReadinessRequest = clone(c.ReadinessRequest)
	c.AudienceRequest = clone(c.AudienceRequest)
	c.ReadinessSigner = clone(c.ReadinessSigner)
	c.AudienceSigner = clone(c.AudienceSigner)
	pubs := map[string]ed25519.PublicKey{}
	for k, v := range c.Verifier.Keys {
		pubs[k] = clone(v)
	}
	exp := map[string]time.Time{}
	for k, v := range c.Verifier.KeyNotAfter {
		exp[k] = v
	}
	c.Verifier.Keys = pubs
	c.Verifier.KeyNotAfter = exp
	o := &ownerPresenceProductionReview{service: s, config: c}
	if e := o.ready(ctx); e != nil {
		return nil, errPresenceOwnerProductionReview
	}
	return o, nil
}

// Exact owner-only table set. Manifest fingerprints column type/default/not
// null, constraints, indexes and persistence from actual PostgreSQL catalog;
// separately reject any table/column grants to any non-owner. The release
// hash/version is not derived from current DB at startup, nor accepted from
// the administrator config alone. New migration pins remain empty today.
func ownerPresencePrivatePeer(r *http.Request, pin [32]byte) bool {
	if r.TLS == nil || !r.TLS.HandshakeComplete || r.TLS.Version < tls.VersionTLS13 || len(r.TLS.VerifiedChains) == 0 || len(r.TLS.PeerCertificates) == 0 {
		return false
	}
	leaf := r.TLS.PeerCertificates[0]
	if leaf == nil {
		return false
	}
	actual := sha256.Sum256(leaf.RawSubjectPublicKeyInfo)
	if !hmac.Equal(actual[:], pin[:]) {
		return false
	}
	for _, chain := range r.TLS.VerifiedChains {
		if len(chain) > 0 && chain[0] != nil && chain[0].Equal(leaf) {
			return true
		}
	}
	return false
}

// Private route factory only; no ordinary mux, no forwarded mTLS headers.
// Direct provider is real current owner DB transaction and durable replay
// budget. Worker/readiness mount waits for actual shared cache readiness
// protocol and all distinct purposes, not a self capability shortcut.
func (o *ownerPresenceProductionReview) directHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if o == nil || !ownerPresencePrivatePeer(r, o.config.PeerSPKI) || r.Method != http.MethodPost || r.URL.Path != presenceOwnerDirectPrivatePath || r.URL.RawQuery != "" || r.URL.ForceQuery || r.Header.Get("Content-Type") != "application/json" {
			http.NotFound(w, r)
			return
		}
		tickets, macs := r.Header.Values("X-Phara-Capability"), r.Header.Values("X-Phara-Projection-MAC")
		if len(tickets) != 1 || len(macs) != 1 {
			http.NotFound(w, r)
			return
		}
		mac, e := base64.RawStdEncoding.Strict().DecodeString(macs[0])
		if e != nil || len(mac) != 32 {
			http.NotFound(w, r)
			return
		}
		body, e := io.ReadAll(io.LimitReader(r.Body, 2049))
		if e != nil || len(body) > 2048 {
			http.NotFound(w, r)
			return
		}
		out, sig, e := o.service.directPresenceProjectionBoundReview(r.Context(), o.config.Direct, o.config.Verifier, tickets[0], body, mac, o.config.Incarnation, true)
		if e != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Phara-Projection-MAC", base64.RawStdEncoding.EncodeToString(sig))
		w.Write(out)
	}
}

// Exact readiness-only wrapper; the combined finite private provider factory
// below is unregistered and cannot return positive readiness now.
func (o *ownerPresenceProductionReview) readinessHandler() http.HandlerFunc {
	handler := o.mentionPrivateProviderReview()
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != ownerMentionReadinessPath {
			w.Header().Set("Cache-Control", "no-store")
			http.NotFound(w, r)
			return
		}
		handler.ServeHTTP(w, r)
	}
}
