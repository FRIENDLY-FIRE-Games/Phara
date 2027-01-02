package auth

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"net"
	"net/http"
	"net/netip"
	"time"

	"phara/internal/platform"
	"phara/internal/quietdelivery"
)

type OrdinaryMentionAudienceSourceConfig struct {
	Incarnation, PeerIP string
	PeerSPKI            [32]byte
	AudienceRequest     []byte
	AudienceSigner      platform.Signer
	Verifier            platform.Verifier
	TLS                 platform.PrivateMTLSServerConfigReview
}

// Only the authenticated source audience assertion is exposed; never mount
// optional policy, voice witness, recipient permit or receipt paths here.
func (s *Service) PrepareOrdinaryMentionAudienceSourceServer(parent context.Context, flag string, c OrdinaryMentionAudienceSourceConfig) (*http.Server, error) {
	if flag == "" || flag == "0" {
		return nil, nil
	}
	if flag != "1" || s == nil || s.presenceReview == nil || s.workspaceAlertReviewConfig != nil || s.quietFenceRuntimeActive.Load() || c.Incarnation != s.presenceIncarnation || !platform.ValidID(c.Incarnation) || c.Verifier.Scope != s.presenceReview.Scope || len(c.AudienceSigner.Key) != ed25519.PrivateKeySize || bytes.Equal(c.AudienceSigner.Key.Seed(), make([]byte, 32)) {
		return nil, errOrdinaryPresenceStartup
	}
	peer, e := netip.ParseAddr(c.PeerIP)
	if e != nil || !peer.Is4() || !peer.IsPrivate() || peer.String() != c.PeerIP {
		return nil, errOrdinaryPresenceStartup
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	if !s.ordinaryPresenceCurrent(ctx) {
		return nil, errOrdinaryPresenceStartup
	}
	handler, e := s.OrdinaryMentionAudienceHandler(parent, OrdinaryMentionAudienceConfig{Host: "app:8445", Scope: s.presenceReview.Scope, Incarnation: c.Incarnation, PeerSPKI: c.PeerSPKI, Request: c.AudienceRequest, Signer: c.AudienceSigner, Verifier: c.Verifier})
	if e != nil {
		return nil, e
	}
	tc, e := platform.NewPrivateMTLSServerReview(c.TLS, "app")
	if e != nil {
		return nil, e
	}
	pin := c.PeerSPKI
	tc.VerifyConnection = func(cs tls.ConnectionState) error {
		if len(cs.PeerCertificates) == 0 || len(cs.VerifiedChains) == 0 || sha256.Sum256(cs.PeerCertificates[0].RawSubjectPublicKeyInfo) != pin {
			return errOrdinaryPresenceStartup
		}
		return nil
	}
	mux := http.NewServeMux()
	mux.Handle("POST "+quietdelivery.MentionAudiencePath, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, e := net.SplitHostPort(r.RemoteAddr)
		if e != nil || host != peer.String() {
			http.NotFound(w, r)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	return &http.Server{Handler: mux, TLSConfig: tc, ReadHeaderTimeout: 2 * time.Second, ReadTimeout: 2 * time.Second, WriteTimeout: 3 * time.Second, IdleTimeout: 5 * time.Second, MaxHeaderBytes: 8192}, nil
}
