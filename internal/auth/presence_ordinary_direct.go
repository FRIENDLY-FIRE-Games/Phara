package auth

import (
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	"phara/internal/platform"
	"phara/internal/presence"
)

const ordinaryDirectPresencePath = "/internal/presence-review/v1/direct"
const ordinaryDirectReadyPath = "/internal/presence-review/v1/direct-ready"
const ordinaryMembersPresencePath = "/internal/presence-review/v1/members"
const ordinaryMembersReadyPath = "/internal/presence-review/v1/members-ready"

// Concrete private selected-pair provider. Caller must install it on a
// separate bounded TLS1.3 RequireAndVerifyClientCert listener with dedicated
// key and SPKI. No ordinary public mux, no listener or positive direct
// session capability is installed here.
type OrdinaryDirectPresenceConfig struct {
	Host        string
	Incarnation string
	PeerSPKI    [32]byte
	Keys        presence.DirectKeys
	Verifier    platform.Verifier
	Members     bool // explicit additional reviewed provider, default false
}

func (s *Service) OrdinaryDirectPresenceHandler(ctx context.Context, c OrdinaryDirectPresenceConfig) (http.Handler, error) {
	host, port, e := net.SplitHostPort(c.Host)
	n, parse := strconv.Atoi(port)
	zero := make([]byte, 32)
	if s == nil || s.presenceReview == nil || !s.ordinaryPresenceCurrent(ctx) || e != nil || parse != nil || host != "app" || n < 1 || n > 65535 || port != strconv.Itoa(n) || c.PeerSPKI == ([32]byte{}) || !platform.ValidID(c.Incarnation) || c.Verifier.Scope != s.presenceReview.Scope || c.Verifier.Audience != "messenger" || len(c.Verifier.Keys) == 0 || len(c.Keys.Request) != 32 || len(c.Keys.Response) != 32 || hmac.Equal(c.Keys.Request, c.Keys.Response) || hmac.Equal(c.Keys.Request, zero) || hmac.Equal(c.Keys.Response, zero) {
		return nil, errOrdinaryPresenceStartup
	}
	var current string
	if e = s.db.QueryRow(ctx, "SELECT incarnation::text FROM phara_presence_review_epoch WHERE singleton AND phase='open'").Scan(&current); e != nil || current != c.Incarnation {
		return nil, errOrdinaryPresenceStartup
	}
	keys := presence.DirectKeys{Request: append([]byte(nil), c.Keys.Request...), Response: append([]byte(nil), c.Keys.Response...)}
	verifier := c.Verifier
	verifier.Keys = make(map[string]ed25519.PublicKey, len(c.Verifier.Keys))
	verifier.KeyNotAfter = make(map[string]time.Time, len(c.Verifier.KeyNotAfter))
	if len(c.Verifier.Keys) > 8 {
		return nil, errOrdinaryPresenceStartup
	}
	for id, key := range c.Verifier.Keys {
		if !platform.ValidKeyID(id) || len(key) != ed25519.PublicKeySize || hmac.Equal(key, zero) || hmac.Equal(key, keys.Request) || hmac.Equal(key, keys.Response) {
			return nil, errOrdinaryPresenceStartup
		}
		verifier.Keys[id] = append([]byte(nil), key...)
	}
	for id, expiry := range c.Verifier.KeyNotAfter {
		verifier.KeyNotAfter[id] = expiry
	}
	slots := make(chan struct{}, 8)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r == nil || r.URL == nil || r.Host != c.Host || r.Method != "POST" || r.URL.RawPath != "" || r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.Fragment != "" || r.Body == nil || r.ContentLength <= 0 || len(r.TransferEncoding) != 0 || len(r.Header.Values("Content-Type")) != 1 || r.Header.Get("Content-Type") != "application/json" || !ordinaryDirectPeer(r, c.PeerSPKI) {
			http.NotFound(w, r)
			return
		}
		members, ready, max, header := false, false, 2048, "X-Phara-Projection-MAC"
		switch r.URL.Path {
		case ordinaryDirectPresencePath:
		case ordinaryDirectReadyPath:
			ready, max, header = true, 1024, "X-Phara-Direct-Readiness-MAC"
		case ordinaryMembersPresencePath:
			members, max, header = true, presence.MembersPresenceMaxBytes, "X-Phara-Members-Projection-MAC"
		case ordinaryMembersReadyPath:
			members, ready, max, header = true, true, 1024, "X-Phara-Members-Readiness-MAC"
		default:
			http.NotFound(w, r)
			return
		}
		if members && !c.Members || r.ContentLength > int64(max) {
			http.NotFound(w, r)
			return
		}
		for _, field := range []string{"Origin", "Cookie", "Authorization", "Content-Encoding", "X-Phara-Account", "X-Forwarded-Client-Cert", "X-Client-Cert", "X-Phara-Presence-Handle", "X-Phara-Audience-MAC", "X-Phara-Review-Readiness-MAC", "X-Phara-Notification-Worker-MAC", "X-Phara-Notification-Policy-MAC", "X-Phara-Socket-Current-MAC", "X-Phara-App-Current-MAC", "X-Phara-Projection-MAC", "X-Phara-Direct-Readiness-MAC", "X-Phara-Members-Projection-MAC", "X-Phara-Members-Readiness-MAC"} {
			if field != header && len(r.Header.Values(field)) != 0 {
				http.NotFound(w, r)
				return
			}
		}
		tickets, values := r.Header.Values("X-Phara-Capability"), r.Header.Values(header)
		if len(values) != 1 || len(values[0]) != 43 || ready && len(tickets) != 0 || !ready && (len(tickets) != 1 || len(tickets[0]) == 0 || len(tickets[0]) > 2048) {
			http.NotFound(w, r)
			return
		}
		mac, e := base64.RawStdEncoding.Strict().DecodeString(values[0])
		if e != nil || len(mac) != 32 || base64.RawStdEncoding.EncodeToString(mac) != values[0] {
			http.NotFound(w, r)
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			w.WriteHeader(503)
			return
		}
		body, e := io.ReadAll(io.LimitReader(r.Body, int64(max+1)))
		if e != nil || len(body) == 0 || len(body) > max || int64(len(body)) != r.ContentLength {
			http.NotFound(w, r)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if !s.ordinaryPresenceCurrent(ctx) || s.presenceIncarnation != c.Incarnation {
			w.WriteHeader(503)
			return
		}
		if ready {
			k := keys
			until := &s.presenceDirectPeerUntil
			if members {
				k = presence.MembersReadinessKeys(keys)
				until = &s.presenceMembersPeerUntil
			}
			q, e := presence.VerifyDirectReadyRequest(k, time.Now(), body, mac)
			if e != nil || q.Scope != c.Verifier.Scope || q.Incarnation != c.Incarnation {
				http.NotFound(w, r)
				return
			}
			raw, sig, e := presence.SignDirectReadyProof(k, time.Now(), q, body)
			if e != nil {
				w.WriteHeader(503)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set(header, base64.RawStdEncoding.EncodeToString(sig))
			if _, e = w.Write(raw); e == nil && ctx.Err() == nil {
				for {
					old := until.Load()
					if q.ExpiresAt <= old || until.CompareAndSwap(old, q.ExpiresAt) {
						break
					}
				}
			}
			return
		}
		var raw, sig []byte
		if members {
			raw, sig, e = s.membersPresenceProjectionReview(ctx, keys, verifier, tickets[0], body, mac, c.Incarnation)
		} else {
			raw, sig, e = s.directPresenceProjectionBoundReview(ctx, keys, verifier, tickets[0], body, mac, c.Incarnation, true)
		}
		if e != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set(header, base64.RawStdEncoding.EncodeToString(sig))
		_, _ = w.Write(raw)
	}), nil
}
func ordinaryDirectPeer(r *http.Request, pin [32]byte) bool {
	if r.TLS == nil || !r.TLS.HandshakeComplete || r.TLS.Version != tls.VersionTLS13 || len(r.TLS.VerifiedChains) == 0 || len(r.TLS.PeerCertificates) == 0 || r.TLS.PeerCertificates[0] == nil {
		return false
	}
	leaf := r.TLS.PeerCertificates[0]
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
