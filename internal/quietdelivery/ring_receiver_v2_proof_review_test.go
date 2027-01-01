package quietdelivery

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"phara/internal/platform"
)

func TestProspectiveReceiverProofBoundedByCurrentLease(t *testing.T) {
	now := time.Unix(1000, 0)
	q := RingReceiverV2Request{
		Scope: platform.RandomID(), Incarnation: platform.RandomID(), DeliveryEpoch: platform.RandomID(),
		Connection: platform.RandomID(), Challenge: platform.RandomID(), Handle: base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)),
		EchoObservedAt: now.UnixMilli(), ChallengeExpiresAt: now.Add(2*time.Second).UnixMilli(),
	}
	cap := platform.Capability{ServerScope: q.Scope, Subject: 7, SessionID: platform.RandomID(), SessionEpoch: 5, ExpiresAt: now.Unix()+60, Permissions: []string{"messenger:access"}}
	lease := platform.RandomID()
	p, err := BuildRingReceiverV2OwnerProof(now, q, cap, "synthetic-ticket", lease, now.Add(300*time.Millisecond), now.Add(time.Second))
	if err != nil || p.ExpiresAt != now.Add(300*time.Millisecond).UnixMilli() || p.DeviceLease != lease || p.Recipient != cap.Subject || p.SessionEpoch != cap.SessionEpoch {
		t.Fatal("proof was not bounded by the current lease", err)
	}
	msg, err := RingReceiverV2SigningBytes(p)
	if err != nil || bytes.Contains(msg, []byte(q.Handle)) || bytes.Contains(msg, []byte("synthetic-ticket")) {
		t.Fatal("private raw handle or ticket escaped")
	}
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	sig := ed25519.Sign(priv, msg)
	if !VerifyRingReceiverV2Signature(pub, p, sig) {
		t.Fatal("exact signature failed")
	}
	p.DeviceLease = platform.RandomID()
	if VerifyRingReceiverV2Signature(pub, p, sig) {
		t.Fatal("modified lease accepted")
	}
	for name, change := range map[string]func(*RingReceiverV2Request){
		"future echo": func(r *RingReceiverV2Request) { r.EchoObservedAt++ },
		"expired echo": func(r *RingReceiverV2Request) { r.ChallengeExpiresAt = now.UnixMilli() },
		"same epoch": func(r *RingReceiverV2Request) { r.DeliveryEpoch = r.Incarnation },
		"same challenge": func(r *RingReceiverV2Request) { r.Challenge = r.Connection },
		"bad handle": func(r *RingReceiverV2Request) { r.Handle = strings.Repeat("!", 43) },
		"foreign scope": func(r *RingReceiverV2Request) { r.Scope = platform.RandomID() },
	} {
		t.Run(name, func(t *testing.T) {
			bad := q
			change(&bad)
			if _, err := BuildRingReceiverV2OwnerProof(now, bad, cap, "synthetic-ticket", lease, now.Add(time.Second), now.Add(time.Second)); err == nil {
				t.Fatal("invalid request admitted")
			}
		})
	}
	if _, err := BuildRingReceiverV2OwnerProof(now, q, cap, "synthetic-ticket", lease, now, now.Add(time.Second)); err == nil {
		t.Fatal("expired owner lease")
	}
	if _, err := BuildRingReceiverV2OwnerProof(now, q, cap, "synthetic-ticket", lease, now.Add(time.Second), now); err == nil {
		t.Fatal("expired owner session")
	}
}
