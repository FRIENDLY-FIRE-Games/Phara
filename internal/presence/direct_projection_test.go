package presence

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"testing"
	"time"

	"phara/internal/platform"
)

func TestDirectPresenceSignedScopeAndMinimalOfflineProjection(t *testing.T) {
	now := time.Unix(1800000000, 0).UTC()
	pub, priv, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	scope, inc, channel := platform.RandomID(), platform.RandomID(), platform.RandomID()
	signer := platform.Signer{KeyID: "fixture", Key: priv}
	ticket, e := signer.Issue(platform.Capability{Subject: 7, SessionID: platform.RandomID(), SessionEpoch: 2, Permissions: []string{"messenger:access"}}, now, scope, now.Add(time.Hour))
	if e != nil {
		t.Fatal(e)
	}
	verifier := platform.Verifier{Scope: scope, Audience: "messenger", Keys: map[string]ed25519.PublicKey{"fixture": pub}}
	cap, e := verifier.Verify(ticket, now)
	if e != nil {
		t.Fatal(e)
	}
	keys := DirectKeys{Request: bytes.Repeat([]byte{1}, 32), Response: bytes.Repeat([]byte{2}, 32)}
	q, body, mac, e := SignDirectRequest(keys, now, cap, ticket, inc, channel, 9)
	if e != nil {
		t.Fatal(e)
	}
	read, e := VerifyDirectRequest(keys, now, body, mac, ticket)
	if e != nil || read != q || !read.Matches(cap) {
		t.Fatal(e)
	}
	if _, e = VerifyDirectRequest(keys, now, body, mac, ticket+"x"); e == nil {
		t.Fatal("wrong ticket accepted")
	}
	changed := cap
	changed.SessionEpoch++
	if q.Matches(changed) {
		t.Fatal("old epoch matched")
	}
	changed = cap
	changed.Subject++
	if q.Matches(changed) {
		t.Fatal("wrong actor matched")
	}
	altered := append([]byte(nil), body...)
	altered[len(altered)-2] ^= 1
	if _, e = VerifyDirectRequest(keys, now, altered, mac, ticket); e == nil {
		t.Fatal("tampered request accepted")
	}
	if _, e = VerifyDirectRequest(keys, now.Add(DirectProjectionTTL), body, mac, ticket); e == nil {
		t.Fatal("expired request")
	}
	same := DirectKeys{Request: keys.Request, Response: keys.Request}
	if _, _, _, e = SignDirectRequest(same, now, cap, ticket, inc, channel, 9); e == nil {
		t.Fatal("same direction key")
	}
	old := now.Add(-time.Hour)
	p := Projection{Status: Offline, LastConfirmedOnline: &old}
	rb, rm, e := SignDirectResponse(keys, now, q, body, p)
	if e != nil {
		t.Fatal(e)
	}
	got, e := VerifyDirectResponse(keys, now, q, body, rb, rm)
	if e != nil || got.Status != Offline || got.LastConfirmedOnline == nil || !got.LastConfirmedOnline.Equal(old) {
		t.Fatal(e)
	}
	for _, private := range [][]byte{[]byte(ticket), []byte("sessionId"), []byte("lastActivity"), []byte("availabilityRevision"), []byte("schedule"), []byte("mode"), []byte("target")} {
		if bytes.Contains(rb, private) {
			t.Fatalf("private field exposed: %s", private)
		}
	}
	q2, b2, _, e := SignDirectRequest(keys, now, cap, ticket, inc, channel, 10)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = VerifyDirectResponse(keys, now, q2, b2, rb, rm); e == nil {
		t.Fatal("another request/target accepted")
	}
	if _, e = VerifyDirectResponse(keys, now.Add(DirectProjectionTTL), q, body, rb, rm); e == nil {
		t.Fatal("expired response")
	}
	if _, _, e = SignDirectResponse(keys, now, q, body, Projection{Status: Online, LastConfirmedOnline: &old}); e == nil {
		t.Fatal("live last-seen leaked")
	}
	future := now.Add(time.Second)
	if _, _, e = SignDirectResponse(keys, now, q, body, Projection{Status: Offline, LastConfirmedOnline: &future}); e == nil {
		t.Fatal("future checkpoint leaked")
	}
	duplicate := append([]byte(`{"id":"unexpected",`), body[1:]...)
	if _, e = VerifyDirectRequest(keys, now, duplicate, directMAC(keys.Request, "request", duplicate), ticket); e == nil {
		t.Fatal("signed duplicate JSON accepted")
	}
	raw, _ := json.Marshal(DirectResponse{RequestID: q.ID, RequestDigest: digest(body), ExpiresAt: q.ExpiresAt, Projection: Projection{Status: Online, LastConfirmedOnline: &old}})
	if _, e = VerifyDirectResponse(keys, now, q, body, raw, directMAC(keys.Response, "response", raw)); e == nil {
		t.Fatal("signed private live timestamp accepted")
	}
}
