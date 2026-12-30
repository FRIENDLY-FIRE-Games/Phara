package presence

import (
	"bytes"
	"phara/internal/platform"
	"testing"
	"time"
)

func TestDirectReadyExactCurrentProof(t *testing.T) {
	now := time.Now()
	keys := DirectKeys{Request: bytes.Repeat([]byte{9}, 32), Response: bytes.Repeat([]byte{10}, 32)}
	scope, inc := platform.RandomID(), platform.RandomID()
	q, b, m, e := SignDirectReadyRequest(keys, now, scope, inc)
	if e != nil {
		t.Fatal(e)
	}
	if got, e := VerifyDirectReadyRequest(keys, now, b, m); e != nil || got != q {
		t.Fatal("request denied", e)
	}
	body, mac, e := SignDirectReadyProof(keys, now, q, b)
	if e != nil || VerifyDirectReadyProof(keys, now, q, b, body, mac) != nil {
		t.Fatal("valid health proof", e)
	}
	for _, bad := range []DirectReadyRequest{func() DirectReadyRequest { x := q; x.Challenge = platform.RandomID(); return x }(), func() DirectReadyRequest { x := q; x.Incarnation = platform.RandomID(); return x }(), func() DirectReadyRequest { x := q; x.OwnerSchema++; return x }(), func() DirectReadyRequest { x := q; x.MessengerSchema++; return x }()} {
		if VerifyDirectReadyProof(keys, now, bad, b, body, mac) == nil {
			t.Fatal("foreign health proof")
		}
	}
	if VerifyDirectReadyProof(keys, now.Add(DirectReadinessTTL), q, b, body, mac) == nil {
		t.Fatal("expired proof")
	}
	if _, e = VerifyDirectReadyRequest(keys, now, b, directMAC(keys.Request, "request", b)); e == nil {
		t.Fatal("projection MAC accepted as health")
	}
	if VerifyDirectReadyProof(keys, now, q, b, body, directMAC(keys.Response, "response", body)) == nil {
		t.Fatal("projection response reused")
	}
	if _, _, _, e = SignDirectReadyRequest(DirectKeys{Request: make([]byte, 32), Response: keys.Response}, now, scope, inc); e == nil {
		t.Fatal("zero ready key")
	}
}
