package main

import (
	"context"
	"crypto/ed25519"
	"errors"
	"net"
	"os"
	"time"

	"phara/internal/auth"
	"phara/internal/platform"
	"phara/internal/quietdelivery"
)

func startOrdinaryMentionAudienceSource(ctx context.Context, s *auth.Service) (func(), error) {
	off := func() {}
	flag := envOr("PHARA_MENTION_SOURCE_OWNER_ENABLED", "0")
	if flag == "0" {
		return off, nil
	}
	deny := errors.New("protected mention source owner unavailable")
	if flag != "1" || s == nil {
		return nil, deny
	}
	for _, name := range []string{"PHARA_QUIET_VIRGIN_OWNER_ENABLED", "PHARA_WORKSPACE_ALERTS_ENABLED", "PHARA_QUIET_FENCE_DELIVERY_ENABLED", "PHARA_MENTION_OWNER_ENABLED", "PHARA_WORKSPACE_QUIET_CONTROL_ENABLED"} {
		if envOr(name, "0") != "0" {
			return nil, deny
		}
	}
	addrs, e := net.InterfaceAddrs()
	if e != nil {
		return nil, deny
	}
	local := os.Getenv("PHARA_MENTION_SOURCE_OWNER_IP")
	peer, e := platform.QuietRuntimePeer(local, os.Getenv("PHARA_MENTION_SOURCE_WRITER_IP"), os.Getenv("PHARA_MENTION_SOURCE_SUBNET"), addrs)
	if e != nil {
		return nil, e
	}
	scope, e := platform.ScopeEnv()
	if e != nil {
		return nil, e
	}
	pub, e := platform.SecretEnv("PHARA_PLATFORM_PUBLIC_KEY")
	if e != nil {
		return nil, e
	}
	id := os.Getenv("PHARA_PLATFORM_SIGNING_KEY_ID")
	if !platform.ValidKeyID(id) {
		return nil, deny
	}
	tickets := platform.Verifier{Scope: scope, Audience: "messenger", Keys: map[string]ed25519.PublicKey{id: pub}, KeyNotAfter: map[string]time.Time{}}
	previous, prior, until, e := platform.PreviousKey("PHARA_PLATFORM_PREVIOUS_PUBLIC_KEY", id, time.Now())
	if e != nil {
		return nil, e
	}
	if previous != "" {
		tickets.Keys[previous] = prior
		tickets.KeyNotAfter[previous] = until
	}
	c := auth.OrdinaryMentionAudienceSourceConfig{Incarnation: os.Getenv("PHARA_PRESENCE_CONTROL_INCARNATION"), PeerIP: peer, Verifier: tickets}
	k, e := quietdelivery.ReadMentionRuntimeKey("audience-request")
	if e != nil {
		return nil, e
	}
	c.AudienceRequest = append([]byte(nil), k[:]...)
	clear(k[:])
	defer clear(c.AudienceRequest)
	k, e = quietdelivery.ReadMentionRuntimeKey("audience-signing-seed")
	if e != nil {
		return nil, e
	}
	c.AudienceSigner = platform.Signer{KeyID: os.Getenv("PHARA_MENTION_AUDIENCE_KEY_ID"), Key: ed25519.NewKeyFromSeed(k[:])}
	clear(k[:])
	defer clear(c.AudienceSigner.Key)
	if c.PeerSPKI, e = quietdelivery.ReadMentionRuntimeKey("messenger-spki"); e != nil {
		return nil, e
	}
	if c.TLS.ClientRootsPEM, e = quietdelivery.ReadMentionRuntimeFile("owner-client-ca.pem"); e != nil {
		return nil, e
	}
	if c.TLS.ServerCertPEM, e = quietdelivery.ReadMentionRuntimeFile("owner-server-cert.pem"); e != nil {
		return nil, e
	}
	if c.TLS.ServerKeyPEM, e = quietdelivery.ReadMentionRuntimeFile("owner-server-key.pem"); e != nil {
		return nil, e
	}
	defer clear(c.TLS.ServerKeyPEM)
	server, e := s.PrepareOrdinaryMentionAudienceSourceServer(ctx, flag, c)
	if e != nil {
		return nil, e
	}
	bind := net.JoinHostPort(local, "8445")
	listener, e := net.Listen("tcp4", bind)
	if e != nil {
		return nil, e
	}
	server.Addr = bind
	done := make(chan struct{})
	go func() { defer close(done); _ = server.ServeTLS(listener, "", "") }()
	return func() {
		shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
		_ = listener.Close()
		<-done
	}, nil
}
