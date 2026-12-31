package main

import (
	"context"
	"errors"
	"os"

	"phara/internal/messenger"
	"phara/internal/platform"
	"phara/internal/presence"
)

const ordinaryPresenceDirectStartupApproved = false
const ordinaryPresenceMembersStartupApproved = false

func configureOrdinaryPresenceDirect(ctx context.Context, s *messenger.Server) error {
	flag := platform.Env("PHARA_PRESENCE_DIRECT_ENABLED", "0")
	members := platform.Env("PHARA_PRESENCE_MEMBERS_ENABLED", "0")
	if members != "0" && (members != "1" || (!ordinaryPresenceMembersStartupApproved && !platform.PresenceManagedFixtureApproved("messenger")) || flag != "1") {
		return errors.New("member presence-control release not approved")
	}
	if flag == "0" {
		return s.ConfigureOrdinaryDirectPresence(ctx, "0", messenger.OrdinaryDirectPresenceConfig{})
	}
	if flag != "1" || (!ordinaryPresenceDirectStartupApproved && !platform.PresenceManagedFixtureApproved("messenger")) {
		return errors.New("direct presence-control release not approved")
	}
	inc := os.Getenv("PHARA_PRESENCE_CONTROL_INCARNATION")
	if !platform.ValidID(inc) {
		return errors.New("invalid presence-control incarnation")
	}
	request, e := platform.ReadPresencePrivateKey("direct-request")
	if e != nil {
		return e
	}
	response, e := platform.ReadPresencePrivateKey("direct-response")
	if e != nil {
		return e
	}
	c := messenger.OrdinaryDirectPresenceConfig{OwnerOrigin: "https://app:8443", Scope: s.Store.Scope, Incarnation: inc, Keys: presence.DirectKeys{Request: request, Response: response}, Members: members == "1"}
	c.TLS.OwnerSPKI, e = platform.ReadPresencePrivatePin("owner-spki")
	if e != nil {
		return e
	}
	c.TLS.OwnerRootPEM, e = platform.ReadPresencePrivateFile("owner-ca.pem")
	if e != nil {
		return e
	}
	c.TLS.ClientCertPEM, e = platform.ReadPresencePrivateFile("direct-client-cert.pem")
	if e != nil {
		return e
	}
	c.TLS.ClientKeyPEM, e = platform.ReadPresencePrivateFile("direct-client-key.pem")
	if e != nil {
		return e
	}
	return s.ConfigureOrdinaryDirectPresence(ctx, flag, c)
}
