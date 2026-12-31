package main

import (
	"context"
	"crypto/ed25519"
	"errors"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"time"

	"phara/internal/auth"
	"phara/internal/platform"
	"phara/internal/presence"
)

// Only exact grouped migration/restore/transport review can change the
// compiled release gate. No existing deployment reads any new key or listens.
const ordinaryPresencePrivateListenerApproved = false
const ordinaryMentionAudienceStartupApproved = false
const ordinaryPresenceMembersProviderApproved = false

func startOrdinaryPresencePrivate(ctx context.Context, accounts *auth.Service, stopRuntime context.CancelFunc) (func(), error) {
	off := func() {}
	flag := envOr("PHARA_PRESENCE_PRIVATE_ENABLED", "0")
	members := envOr("PHARA_PRESENCE_MEMBERS_PROVIDER_ENABLED", "0")
	if members != "0" && (members != "1" || (!ordinaryPresenceMembersProviderApproved && !platform.PresenceManagedFixtureApproved("owner")) || flag != "1" || envOr("PHARA_PRESENCE_DIRECT_PROVIDER_ENABLED", "0") != "1") {
		return nil, errors.New("member presence-control release not approved")
	}
	if flag == "0" {
		return off, nil
	}
	if flag != "1" || (!ordinaryPresencePrivateListenerApproved && !platform.PresenceManagedFixtureApproved("owner")) {
		return nil, errors.New("private presence-control release not approved")
	}
	direct, audience := envOr("PHARA_PRESENCE_DIRECT_PROVIDER_ENABLED", "0"), envOr("PHARA_PRESENCE_AUDIENCE_PROVIDER_ENABLED", "0")
	if audience == "1" && !ordinaryMentionAudienceStartupApproved {
		return nil, errors.New("mention audience release not approved")
	}
	if (direct != "0" && direct != "1") || (audience != "0" && audience != "1") || direct == "0" && audience == "0" {
		return nil, errors.New("invalid private presence-control feature")
	}
	// Never bind the private control listener to the default or wildcard
	// interfaces. The reviewed overlay assigns one exact private /29 address.
	addrs, e := net.InterfaceAddrs()
	if e != nil {
		return nil, errors.New("presence-control interface unavailable")
	}
	bind, e := presencePrivateBindAddress(os.Getenv("PHARA_PRESENCE_CONTROL_LISTEN_IP"), os.Getenv("PHARA_PRESENCE_CONTROL_SUBNET"), addrs)
	if e != nil {
		return nil, e
	}
	scope, e := platform.ScopeEnv()
	if e != nil {
		return nil, e
	}
	inc := os.Getenv("PHARA_PRESENCE_CONTROL_INCARNATION")
	if !platform.ValidID(inc) {
		return nil, errors.New("invalid presence-control incarnation")
	}
	public, e := platform.SecretEnv("PHARA_PLATFORM_PUBLIC_KEY")
	if e != nil {
		return nil, e
	}
	signerID := os.Getenv("PHARA_PLATFORM_SIGNING_KEY_ID")
	if !platform.ValidKeyID(signerID) {
		return nil, platform.ErrUnauthorized
	}
	verifier := platform.Verifier{Scope: scope, Audience: "messenger", Keys: map[string]ed25519.PublicKey{signerID: public}, KeyNotAfter: map[string]time.Time{}}
	previous, prior, until, e := platform.PreviousKey("PHARA_PLATFORM_PREVIOUS_PUBLIC_KEY", signerID, time.Now())
	if e != nil {
		return nil, e
	}
	if previous != "" {
		verifier.Keys[previous] = prior
		verifier.KeyNotAfter[previous] = until
	}
	var c auth.OrdinaryPresencePrivateConfig
	if direct == "1" {
		request, e := platform.ReadPresencePrivateKey("direct-request")
		if e != nil {
			return nil, e
		}
		response, e := platform.ReadPresencePrivateKey("direct-response")
		if e != nil {
			return nil, e
		}
		pin, e := platform.ReadPresencePrivatePin("direct-peer-spki")
		if e != nil {
			return nil, e
		}
		c.Direct = &auth.OrdinaryDirectPresenceConfig{Host: "app:8443", Incarnation: inc, PeerSPKI: pin, Keys: presence.DirectKeys{Request: request, Response: response}, Verifier: verifier, Members: members == "1"}
	}
	if audience == "1" {
		key, e := platform.ReadPresencePrivateKey("audience-request")
		if e != nil {
			return nil, e
		}
		seed, e := platform.ReadPresencePrivateKey("audience-signing-seed")
		if e != nil {
			return nil, e
		}
		pin, e := platform.ReadPresencePrivatePin("audience-peer-spki")
		if e != nil {
			return nil, e
		}
		id := os.Getenv("PHARA_PRESENCE_AUDIENCE_SIGNING_KEY_ID")
		if !platform.ValidKeyID(id) {
			return nil, platform.ErrUnauthorized
		}
		c.Audience = &auth.OrdinaryMentionAudienceConfig{Host: "app:8443", Scope: scope, Incarnation: inc, PeerSPKI: pin, Request: key, Signer: platform.Signer{KeyID: id, Key: ed25519.NewKeyFromSeed(seed)}, Verifier: verifier}
	}
	c.TLS.ClientRootsPEM, e = platform.ReadPresencePrivateFile("peer-ca.pem")
	if e != nil {
		return nil, e
	}
	c.TLS.ServerCertPEM, e = platform.ReadPresencePrivateFile("app-cert.pem")
	if e != nil {
		return nil, e
	}
	c.TLS.ServerKeyPEM, e = platform.ReadPresencePrivateFile("app-key.pem")
	if e != nil {
		return nil, e
	}
	server, e := accounts.PrepareOrdinaryPresencePrivateServer(ctx, c)
	if e != nil {
		return nil, e
	}
	server.Addr = bind
	listener, e := net.Listen("tcp4", server.Addr)
	if e != nil {
		return nil, errors.New("presence-control listener unavailable")
	}
	go func() {
		if e := server.ServeTLS(listener, "", ""); e != nil && !errors.Is(e, http.ErrServerClosed) && ctx.Err() == nil {
			log.Print("presence-control listener stopped")
			stopRuntime()
		}
	}()
	return func() {
		shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
		_ = listener.Close()
	}, nil
}

// The configured address must be the exact assigned private IPv4 interface of
// the dedicated internal /29. No wildcard, loopback, public, gateway, broadcast
// or address borrowed from another interface can reach the listener.
func presencePrivateBindAddress(rawIP, rawSubnet string, addrs []net.Addr) (string, error) {
	bad := errors.New("invalid private presence-control listener address")
	ip, e := netip.ParseAddr(rawIP)
	if e != nil || !ip.Is4() || !ip.IsPrivate() || ip.String() != rawIP {
		return "", bad
	}
	p, e := netip.ParsePrefix(rawSubnet)
	if e != nil || !p.Addr().Is4() || !p.Addr().IsPrivate() || p.Bits() != 29 || p.Masked() != p || p.String() != rawSubnet || !p.Contains(ip) {
		return "", bad
	}
	netaddr := p.Addr()
	broadcast := netaddr
	for i := 0; i < 7; i++ {
		broadcast = broadcast.Next()
	}
	if ip == netaddr || ip == netaddr.Next() || ip == broadcast {
		return "", bad
	}
	matches := 0
	for _, a := range addrs {
		local, err := netip.ParsePrefix(a.String())
		if err == nil && local.Addr() == ip && local.Bits() == 29 && local.Masked() == p {
			matches++
		}
	}
	if matches != 1 {
		return "", bad
	}
	return net.JoinHostPort(ip.String(), "8443"), nil
}
