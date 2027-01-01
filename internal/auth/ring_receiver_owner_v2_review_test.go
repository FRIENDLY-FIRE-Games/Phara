package auth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"phara/internal/platform"
	"phara/internal/quietdelivery"
)

func TestProspectiveRingReceiverOwnerRequestRequiresExactPrivatePeer(t *testing.T) {
	now := time.Unix(1000, 0)
	q := quietdelivery.RingReceiverV2Request{
		Scope: platform.RandomID(), Incarnation: platform.RandomID(), DeliveryEpoch: platform.RandomID(),
		Connection: platform.RandomID(), Challenge: platform.RandomID(), Handle: base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32)),
		EchoObservedAt: now.UnixMilli(), ChallengeExpiresAt: now.Add(time.Second).UnixMilli(),
	}
	raw, _ := json.Marshal(q)
	// Synthetic TLS connection metadata for this pure request-shape test,
	// not evidence of an actual secure connection or owner DB proof.
	leaf := &x509.Certificate{Raw: []byte("synthetic-leaf"), RawSubjectPublicKeyInfo: []byte("synthetic-peer")}
	cfg := prospectiveRingReceiverOwnerConfig{Host: "app:8444", Scope: q.Scope, Incarnation: q.Incarnation, DeliveryEpoch: q.DeliveryEpoch, PeerSPKI: sha256.Sum256(leaf.RawSubjectPublicKeyInfo)}
	request := func(body []byte) *http.Request {
		r := httptest.NewRequest(http.MethodPost, "https://app:8444"+prospectiveRingReceiverOwnerPath, bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Phara-Capability", "synthetic-ticket")
		r.TLS = &tls.ConnectionState{HandshakeComplete: true, Version: tls.VersionTLS13, PeerCertificates: []*x509.Certificate{leaf}, VerifiedChains: [][]*x509.Certificate{{leaf}}}
		return r
	}
	if got, ticket, err := readProspectiveRingReceiverOwnerRequest(request(raw), cfg, now); err != nil || got != q || ticket != "synthetic-ticket" {
		t.Fatal("valid synthetic private request shape", err)
	}
	for name, mutate := range map[string]func(*http.Request){
		"browser cookie": func(r *http.Request) { r.Header.Set("Cookie", "not-allowed") },
		"public origin": func(r *http.Request) { r.Header.Set("Origin", "https://app:8444") },
		"forged peer": func(r *http.Request) { r.TLS.VerifiedChains = nil },
		"old TLS": func(r *http.Request) { r.TLS.Version = tls.VersionTLS12 },
		"host": func(r *http.Request) { r.Host = "other:8444" },
		"multiple tickets": func(r *http.Request) { r.Header.Add("X-Phara-Capability", "different") },
	} {
		t.Run(name, func(t *testing.T) {
			r := request(raw)
			mutate(r)
			if _, _, err := readProspectiveRingReceiverOwnerRequest(r, cfg, now); err == nil {
				t.Fatal("unexpected admission")
			}
		})
	}
	if _, _, err := readProspectiveRingReceiverOwnerRequest(request(append(raw, ' ')), cfg, now); err == nil {
		t.Fatal("noncanonical request")
	}
	if _, _, err := (&Service{}).prospectiveRingReceiverOwnerReview(context.Background(), cfg, request(raw)); err == nil {
		t.Fatal("missing actual DB and signing authority")
	}
}
