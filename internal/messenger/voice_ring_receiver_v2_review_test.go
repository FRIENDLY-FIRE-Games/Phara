package messenger

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"phara/internal/platform"
	"testing"
	"time"
)

func TestRingReceiverV2ProofBindings(t *testing.T) {
	now := time.Unix(1000, 0)
	scope, inc, epoch, session, lease := platform.RandomID(), platform.RandomID(), platform.RandomID(), platform.RandomID(), platform.RandomID()
	cap := platform.Capability{ServerScope: scope, Subject: 9, SessionID: session, SessionEpoch: 2, ExpiresAt: now.Unix() + 60, Permissions: []string{"messenger:access"}}
	ticket := "synthetic-test-ticket"
	digest := sha256.Sum256([]byte(ticket))
	c := newRingReceiverV2Challenge(now)
	echo := ringReceiverV2Echo{"ring.receiver.echo.v2", c.frame.Connection, c.frame.Challenge}
	raw, _ := json.Marshal(echo)
	if _, ok := decodeRingReceiverV2Echo(raw); !ok {
		t.Fatal("canonical echo rejected")
	}
	if _, ok := decodeRingReceiverV2Echo(append(raw, '\n')); ok {
		t.Fatal("noncanonical echo")
	}
	foreign := echo
	foreign.Connection = platform.RandomID()
	if c.consume(now, foreign) {
		t.Fatal("foreign echo")
	}
	if !c.consume(now, echo) || c.consume(now, echo) {
		t.Fatal("one use challenge")
	}
	proof := ringReceiverV2OwnerProof{Scope: scope, Incarnation: inc, DeliveryEpoch: epoch, Connection: c.frame.Connection, Challenge: c.frame.Challenge, Recipient: cap.Subject, SessionID: session, SessionEpoch: cap.SessionEpoch, TicketDigest: hex.EncodeToString(digest[:]), DeviceLease: lease, ObservedAt: now.UnixMilli(), ExpiresAt: now.Add(time.Second).UnixMilli()}
	key, priv, e := ed25519.GenerateKey(nil)
	if e != nil {
		t.Fatal(e)
	}
	sign := func(p ringReceiverV2OwnerProof) []byte {
		body, _ := json.Marshal(p)
		return ed25519.Sign(priv, append([]byte(ringReceiverV2ProofDomain), body...))
	}
	verify := func(p ringReceiverV2OwnerProof, k ed25519.PublicKey, at time.Time, sig []byte) bool {
		return verifyRingReceiverV2OwnerProof(k, at, scope, inc, epoch, ticket, cap, c, p, sig)
	}
	if !verify(proof, key, now, sign(proof)) {
		t.Fatal("exact synthetic signature denied")
	}
	for _, tc := range []struct {
		name   string
		mutate func(*ringReceiverV2OwnerProof)
	}{
		{"scope", func(p *ringReceiverV2OwnerProof) { p.Scope = platform.RandomID() }},
		{"incarnation", func(p *ringReceiverV2OwnerProof) { p.Incarnation = platform.RandomID() }},
		{"epoch", func(p *ringReceiverV2OwnerProof) { p.DeliveryEpoch = platform.RandomID() }},
		{"recipient", func(p *ringReceiverV2OwnerProof) { p.Recipient++ }},
		{"session", func(p *ringReceiverV2OwnerProof) { p.SessionID = platform.RandomID() }},
		{"session epoch", func(p *ringReceiverV2OwnerProof) { p.SessionEpoch++ }},
		{"connection", func(p *ringReceiverV2OwnerProof) { p.Connection = platform.RandomID() }},
		{"challenge", func(p *ringReceiverV2OwnerProof) { p.Challenge = platform.RandomID() }},
		{"ticket", func(p *ringReceiverV2OwnerProof) { p.TicketDigest = "wrong" }},
		{"missing device lease", func(p *ringReceiverV2OwnerProof) { p.DeviceLease = "" }},
		{"future", func(p *ringReceiverV2OwnerProof) { p.ObservedAt++ }},
		{"before echo", func(p *ringReceiverV2OwnerProof) { p.ObservedAt-- }},
		{"overlong", func(p *ringReceiverV2OwnerProof) { p.ExpiresAt = now.Add(3 * time.Second).UnixMilli() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := proof
			tc.mutate(&p)
			if verify(p, key, now, sign(p)) {
				t.Fatal("signed mismatch accepted")
			}
		})
	}
	if verify(proof, key, now.Add(time.Second), sign(proof)) {
		t.Fatal("expired owner proof")
	}
	other, _, _ := ed25519.GenerateKey(nil)
	if verify(proof, other, now, sign(proof)) {
		t.Fatal("foreign signer")
	}
	fresh := newRingReceiverV2Challenge(now)
	if fresh.consume(now.Add(ringReceiverV2TTL), ringReceiverV2Echo{"ring.receiver.echo.v2", fresh.frame.Connection, fresh.frame.Challenge}) {
		t.Fatal("expired challenge")
	}
	if confirmRingReceiverV2Peer(context.Background(), Server{}, nil, nil, cap, ticket, "client", inc, epoch, key, &c, proof, sign(proof)) {
		t.Fatal("absent current session")
	}
	if !c.sealed || confirmRingReceiverV2Peer(context.Background(), Server{}, nil, nil, cap, ticket, "client", inc, epoch, key, &c, proof, sign(proof)) {
		t.Fatal("failed confirmation was not terminal")
	}
}
