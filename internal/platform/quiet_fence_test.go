package platform

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestQuietFenceSeparateAuthenticatedWire(t *testing.T) {
	now := time.Now().UTC()
	scope, inc := RandomID(), RandomID()
	owner := WebhookKey{ID: "quiet-owner", Secret: bytes.Repeat([]byte{7}, 32)}
	reverse := WebhookKey{ID: "quiet-receipt", Secret: bytes.Repeat([]byte{8}, 32)}
	verifier := WebhookVerifier{Scope: scope, Keys: map[string][]byte{owner.ID: owner.Secret}}
	reverseVerifier := WebhookVerifier{Scope: scope, Keys: map[string][]byte{reverse.ID: reverse.Secret}}
	event := QuietFenceEvent{EventID: RandomID(), Version: 1, Source: "identity-owner", Audience: "messenger", ServerScope: scope, Incarnation: inc, Kind: QuietFenceRecipient, RecipientID: 9, Generation: 4, OccurredAt: now}
	body, h, e := owner.SignQuietFence(event, scope, inc, now)
	if e != nil {
		t.Fatal(e)
	}
	accepted, e := verifier.VerifyQuietFence(h, body, now, inc)
	if e != nil || accepted.Event() != event {
		t.Fatal("valid signed quiet fence rejected", e)
	}
	if _, e = verifier.Verify(h, body, now); e == nil {
		t.Fatal("ordinary identity webhook accepted quiet fence")
	}
	if _, e = verifier.VerifyQuietFence(h, body, now, RandomID()); e == nil {
		t.Fatal("unreviewed incarnation learned")
	}
	if _, e = reverseVerifier.VerifyQuietFence(h, body, now, inc); e == nil {
		t.Fatal("wrong directional key accepted")
	}
	for _, extra := range []string{`,"zone":"UTC"`, `,"mandatory":true`, `,"recipientId":9`, `,"schedule":{}`, `,"sender":3`} {
		malformed := append(append([]byte(nil), body[:len(body)-1]...), []byte(extra+"}")...)
		signed, e := owner.Sign(malformed, now)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = verifier.VerifyQuietFence(signed, malformed, now, inc); e == nil {
			t.Fatal("nonminimal or duplicate quiet payload accepted")
		}
	}
	if _, e = verifier.VerifyQuietFence(h, append(append([]byte(nil), body...), byte(' ')), now, inc); e == nil {
		t.Fatal("tampered exact body accepted")
	}
	if _, e = verifier.VerifyQuietFence(h, body, now.Add(ReplayWindow+time.Second), inc); e == nil {
		t.Fatal("expired signature accepted")
	}
	global := event
	global.EventID = RandomID()
	global.Kind = QuietFenceGlobal
	global.RecipientID = 0
	raw, heads, e := owner.SignQuietFence(global, scope, inc, now)
	if e != nil {
		t.Fatal(e)
	}
	if strings.Contains(string(raw), "recipientId") {
		t.Fatal("global leaked recipient")
	}
	if _, e = verifier.VerifyQuietFence(heads, raw, now, inc); e != nil {
		t.Fatal(e)
	}
	explicit := append(append([]byte(nil), raw[:len(raw)-1]...), []byte(`,"recipientId":0}`)...)
	signed, e := owner.Sign(explicit, now)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = verifier.VerifyQuietFence(signed, explicit, now, inc); e == nil {
		t.Fatal("global explicit recipient accepted")
	}
	receipt := QuietFenceReceipt{EventID: event.EventID, Version: 1, Source: "messenger", Audience: "identity-owner", ServerScope: scope, Incarnation: inc, Kind: event.Kind, RecipientID: event.RecipientID, Generation: event.Generation, Status: QuietFenceInbox, IssuedAt: now}
	rbody, rh, e := reverse.SignQuietReceipt(receipt, scope, inc, now)
	if e != nil {
		t.Fatal(e)
	}
	verified, e := reverseVerifier.VerifyQuietReceipt(rh, rbody, now, inc)
	if e != nil || !verified.Receipt().Matches(event) {
		t.Fatal("valid durable inbox receipt rejected", e)
	}
	if _, e = verifier.VerifyQuietReceipt(rh, rbody, now, inc); e == nil {
		t.Fatal("owner direction key accepted reverse")
	}
	if _, e = reverseVerifier.Verify(rh, rbody, now); e == nil {
		t.Fatal("ordinary receiver accepted reverse quiet receipt")
	}
	if _, e = reverseVerifier.VerifyQuietFence(rh, rbody, now, inc); e == nil {
		t.Fatal("reverse receipt used as policy invalidation")
	}
	if receipt.Matches(global) {
		t.Fatal("different event matched")
	}
	receipt.Status = QuietFenceAcknowledged
	receipt.Required = 2
	receipt.Acknowledged = 1
	if _, _, e = reverse.SignQuietReceipt(receipt, scope, inc, now); e == nil {
		t.Fatal("partial drain signed as acknowledged")
	}
	receipt.Acknowledged = 2
	rbody, rh, e = reverse.SignQuietReceipt(receipt, scope, inc, now)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = reverseVerifier.VerifyQuietReceipt(rh, rbody, now, inc); e != nil {
		t.Fatal(e)
	}
	// A disconnect/timeout remains explicitly unconfirmed, even if it is
	// unclear whether a recipient stopped. Zero-peer ACK is never success.
	receipt.Status = QuietFenceUnconfirmed
	receipt.Required = 0
	receipt.Acknowledged = 0
	if _, _, e = reverse.SignQuietReceipt(receipt, scope, inc, now); e != nil {
		t.Fatal(e)
	}
	receipt.Status = QuietFenceAcknowledged
	if _, _, e = reverse.SignQuietReceipt(receipt, scope, inc, now); e == nil {
		t.Fatal("zero-peer drain confirmed")
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(rbody, &obj) != nil || len(obj) != 13 {
		t.Fatal("unexpected reverse wire fields")
	}
}
