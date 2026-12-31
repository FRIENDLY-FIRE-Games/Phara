package main

import (
	"context"
	"crypto/ed25519"
	"errors"
	"log"
	"net"
	"net/http"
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
	if members != "0" && (members != "1" || !ordinaryPresenceMembersProviderApproved || flag != "1" || envOr("PHARA_PRESENCE_DIRECT_PROVIDER_ENABLED", "0") != "1") {
		return nil, errors.New("member presence-control release not approved")
	}
	if flag == "0" {
		return off, nil
	}
	if flag != "1" || !ordinaryPresencePrivateListenerApproved {
		return nil, errors.New("private presence-control release not approved")
	}
	direct, audience := envOr("PHARA_PRESENCE_DIRECT_PROVIDER_ENABLED", "0"), envOr("PHARA_PRESENCE_AUDIENCE_PROVIDER_ENABLED", "0")
	if audience == "1" && !ordinaryMentionAudienceStartupApproved {
		return nil, errors.New("mention audience release not approved")
	}
	if (direct != "0" && direct != "1") || (audience != "0" && audience != "1") || direct == "0" && audience == "0" {
		return nil, errors.New("invalid private presence-control feature")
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
	listener, e := net.Listen("tcp", server.Addr)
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
