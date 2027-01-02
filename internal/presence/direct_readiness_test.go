package presence

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"phara/internal/platform"
	"phara/internal/schema75"
	"phara/internal/schema13"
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

// A real schema migration must not leave the private readiness protocol pinned
// to the preceding ledger. Require both the reviewed constants and signed
// request shape; a correctly signed old or future schema is still denied.
func TestDirectReadyMatchesRegisteredSchemas(t *testing.T) {
	if DirectOwnerReleaseSchema != schema75.OwnerVersion || DirectMessengerReleaseSchema != schema13.MessengerVersion {
		t.Fatal("private readiness schema pin differs from registered current release")
	}
	now := time.Now()
	keys := DirectKeys{Request: bytes.Repeat([]byte{9}, 32), Response: bytes.Repeat([]byte{10}, 32)}
	q, raw, mac, err := SignDirectReadyRequest(keys, now, platform.RandomID(), platform.RandomID())
	if err != nil || q.OwnerSchema != 75 || q.MessengerSchema != 13 {
		t.Fatal("current schema readiness", err)
	}
	if _, err := VerifyDirectReadyRequest(keys, now, raw, mac); err != nil {
		t.Fatal(err)
	}
	for _, owner := range []int{72, 73, 74, 76} {
		bad := q; bad.OwnerSchema = owner
		b, err := json.Marshal(bad); if err != nil {t.Fatal(err)}
		if _, err = VerifyDirectReadyRequest(keys, now, b, directMAC(keys.Request, "direct-ready-request-v1", b)); err == nil {t.Fatal("signed foreign owner ledger accepted", owner)}
	}
	for _, schema := range []int{10, 11, 12, 14} {
		bad := q
		bad.MessengerSchema = schema
		b, err := json.Marshal(bad)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = VerifyDirectReadyRequest(keys, now, b, directMAC(keys.Request, "direct-ready-request-v1", b)); err == nil {
			t.Fatal("signed foreign ledger accepted", schema)
		}
	}
}
