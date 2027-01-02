package main

import (
	"context"
	"crypto/ed25519"
	"errors"
	"net"
	"os"

	"phara/internal/messenger"
	"phara/internal/platform"
	"phara/internal/quietdelivery"
)

func startOrdinaryMentionSource(ctx context.Context, s *messenger.Server) (func(), error) {
	off := func() {}
	flag := platform.Env("PHARA_MESSENGER_MENTION_SOURCE_ENABLED", "0")
	if flag == "0" {
		return off, nil
	}
	deny := errors.New("protected mention source writer unavailable")
	if flag != "1" || s == nil {
		return nil, deny
	}
	for _, name := range []string{"PHARA_QUIET_VIRGIN_WRITER_ENABLED", "PHARA_QUIET_FENCE_WRITER_ENABLED", "PHARA_MESSENGER_MENTION_RUNTIME_ENABLED", "PHARA_CHANNEL_MENTIONS_ENABLED"} {
		if platform.Env(name, "0") != "0" {
			return nil, deny
		}
	}
	c := messenger.OrdinaryMentionSourceConfig{Incarnation: os.Getenv("PHARA_PRESENCE_CONTROL_INCARNATION")}
	addrs, e := net.InterfaceAddrs()
	if e != nil {
		return nil, deny
	}
	c.TLS.QuietPeerIP, e = platform.QuietRuntimePeer(os.Getenv("PHARA_MENTION_SOURCE_WRITER_IP"), os.Getenv("PHARA_MENTION_SOURCE_OWNER_IP"), os.Getenv("PHARA_MENTION_SOURCE_SUBNET"), addrs)
	if e != nil {
		return nil, e
	}
	k, e := quietdelivery.ReadMentionRuntimeKey("audience-request")
	if e != nil {
		return nil, e
	}
	c.AudienceRequest = append([]byte(nil), k[:]...)
	clear(k[:])
	defer clear(c.AudienceRequest)
	k, e = quietdelivery.ReadMentionRuntimeKey("audience-public")
	if e != nil {
		return nil, e
	}
	id := os.Getenv("PHARA_MENTION_AUDIENCE_KEY_ID")
	if !platform.ValidKeyID(id) {
		return nil, deny
	}
	c.AudienceKeys = map[string]ed25519.PublicKey{id: append([]byte(nil), k[:]...)}
	if c.TLS.OwnerSPKI, e = quietdelivery.ReadMentionRuntimeKey("owner-spki"); e != nil {
		return nil, e
	}
	if c.TLS.OwnerRootPEM, e = quietdelivery.ReadMentionRuntimeFile("owner-ca.pem"); e != nil {
		return nil, e
	}
	if c.TLS.ClientCertPEM, e = quietdelivery.ReadMentionRuntimeFile("messenger-client-cert.pem"); e != nil {
		return nil, e
	}
	if c.TLS.ClientKeyPEM, e = quietdelivery.ReadMentionRuntimeFile("messenger-client-key.pem"); e != nil {
		return nil, e
	}
	defer clear(c.TLS.ClientKeyPEM)
	return s.PrepareOrdinaryMentionSource(ctx, flag, c)
}
