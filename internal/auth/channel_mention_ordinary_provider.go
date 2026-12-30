package auth

import (
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	"phara/internal/platform"
	"phara/internal/presence"
)

const ordinaryMentionAudiencePath = "/internal/presence-review/v1/audience"

type OrdinaryMentionAudienceConfig struct {
	Host, Scope, Incarnation string
	PeerSPKI                 [32]byte
	Request                  []byte
	Signer                   platform.Signer
	Verifier                 platform.Verifier
}

// Concrete owner read-only audience provider. No route registration/listener,
// positive general readiness or worker permission. All-only verifies current
// humans without reading live presence. Here requires real current owner
// presence authority; unknown never becomes online.
func (s *Service) OrdinaryMentionAudienceHandler(parent context.Context, c OrdinaryMentionAudienceConfig) (http.Handler, error) {
	host, port, e := net.SplitHostPort(c.Host)
	n, parse := strconv.Atoi(port)
	zero := make([]byte, 32)
	if s == nil || s.db == nil || e != nil || parse != nil || host != "app" || n < 1 || n > 65535 || port != strconv.Itoa(n) || c.PeerSPKI == ([32]byte{}) || !platform.ValidID(c.Scope) || !platform.ValidID(c.Incarnation) || c.Verifier.Scope != c.Scope || c.Verifier.Audience != "messenger" || len(c.Verifier.Keys) == 0 || len(c.Verifier.Keys) > 8 || len(c.Request) != 32 || hmac.Equal(c.Request, zero) || len(c.Signer.Key) != ed25519.PrivateKeySize || !platform.ValidKeyID(c.Signer.KeyID) || !hmac.Equal(c.Signer.Key, ed25519.NewKeyFromSeed(c.Signer.Key.Seed())) {
		return nil, errOrdinaryPresenceStartup
	}
	public := c.Signer.Key.Public().(ed25519.PublicKey)
	if hmac.Equal(public, c.Request) || hmac.Equal(c.Signer.Key.Seed(), c.Request) {
		return nil, errOrdinaryPresenceStartup
	}
	verifier := c.Verifier
	verifier.Keys = map[string]ed25519.PublicKey{}
	verifier.KeyNotAfter = map[string]time.Time{}
	for id, pub := range c.Verifier.Keys {
		if !platform.ValidKeyID(id) || len(pub) != 32 || hmac.Equal(pub, zero) || hmac.Equal(pub, c.Request) || hmac.Equal(pub, public) || hmac.Equal(pub, c.Signer.Key.Seed()) {
			return nil, errOrdinaryPresenceStartup
		}
		verifier.Keys[id] = append([]byte(nil), pub...)
	}
	for id, expiry := range c.Verifier.KeyNotAfter {
		verifier.KeyNotAfter[id] = expiry
	}
	request := append([]byte(nil), c.Request...)
	signer := platform.Signer{KeyID: c.Signer.KeyID, Key: append(ed25519.PrivateKey(nil), c.Signer.Key...)}
	ctx, stop := context.WithTimeout(parent, 2*time.Second)
	defer stop()
	var current bool
	if e = s.db.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM phara_platform_config p CROSS JOIN phara_presence_review_epoch e WHERE p.singleton AND e.singleton AND p.server_scope=$1::uuid AND e.incarnation=$2::uuid AND e.phase='open' AND to_regclass('public.phara_presence_review_channel_audience_nonces') IS NOT NULL)", c.Scope, c.Incarnation).Scan(&current); e != nil || !current {
		return nil, errOrdinaryPresenceStartup
	}
	slots := make(chan struct{}, 8)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r == nil || r.URL == nil || r.Host != c.Host || r.Method != "POST" || r.URL.Path != ordinaryMentionAudiencePath || r.URL.RawPath != "" || r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.Fragment != "" || r.Body == nil || r.ContentLength <= 0 || r.ContentLength > presence.ChannelMentionAudienceMaxBytes || len(r.TransferEncoding) != 0 || len(r.Header.Values("Content-Type")) != 1 || r.Header.Get("Content-Type") != "application/json" || !ordinaryDirectPeer(r, c.PeerSPKI) {
			http.NotFound(w, r)
			return
		}
		for _, field := range []string{"Origin", "Cookie", "Authorization", "Content-Encoding", "X-Phara-Account", "X-Forwarded-Client-Cert", "X-Client-Cert", "X-Phara-Presence-Handle", "X-Phara-Projection-MAC", "X-Phara-Direct-Readiness-MAC", "X-Phara-Review-Readiness-MAC", "X-Phara-Notification-Worker-MAC", "X-Phara-Notification-Policy-MAC", "X-Phara-Socket-Current-MAC", "X-Phara-App-Current-MAC"} {
			if len(r.Header.Values(field)) != 0 {
				http.NotFound(w, r)
				return
			}
		}
		tickets, macs := r.Header.Values("X-Phara-Capability"), r.Header.Values("X-Phara-Audience-MAC")
		if len(tickets) != 1 || len(tickets[0]) == 0 || len(tickets[0]) > 2048 || len(macs) != 1 || len(macs[0]) != 43 {
			http.NotFound(w, r)
			return
		}
		mac, e := base64.RawURLEncoding.Strict().DecodeString(macs[0])
		if e != nil || len(mac) != 32 || base64.RawURLEncoding.EncodeToString(mac) != macs[0] {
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
		body, e := io.ReadAll(io.LimitReader(r.Body, presence.ChannelMentionAudienceMaxBytes+1))
		if e != nil || len(body) == 0 || len(body) > presence.ChannelMentionAudienceMaxBytes || int64(len(body)) != r.ContentLength {
			http.NotFound(w, r)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		q, e := presence.VerifyChannelMentionAudienceRequest(request, time.Now(), tickets[0], body, mac)
		if e != nil || q.Binding.Scope != c.Scope || q.Binding.Incarnation != c.Incarnation {
			http.NotFound(w, r)
			return
		}
		if q.Binding.Kinds&presence.MentionReasonHere != 0 && !s.ordinaryPresenceCurrent(ctx) {
			w.WriteHeader(503)
			return
		}
		proof, e := s.channelMentionAudienceReview(ctx, request, signer, verifier, tickets[0], body, mac)
		if e != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Phara-Audience-Signature", base64.RawURLEncoding.EncodeToString(proof.Signature))
		_, _ = w.Write(proof.Body)
	}), nil
}
