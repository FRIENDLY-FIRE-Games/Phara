package presence

import (
	"bytes"
	"encoding/json"
	"phara/internal/platform"
	"testing"
	"time"
)

func TestMembersPresenceExactScopeRosterAndNoTimestamp(t *testing.T) {
	now := time.Unix(1800000000, 0).UTC()
	cap := platform.Capability{Subject: 7, SessionID: platform.RandomID(), SessionEpoch: 2, ServerScope: platform.RandomID(), ExpiresAt: now.Add(time.Hour).Unix(), Permissions: []string{"messenger:access"}}
	keys := DirectKeys{Request: bytes.Repeat([]byte{1}, 32), Response: bytes.Repeat([]byte{2}, 32)}
	a := MembersPresenceAudience{Channel: platform.RandomID(), Kind: "text", Version: 9, Members: []MembersPresenceMember{{7, 21}, {9, 22}}}
	inc := platform.RandomID()
	ticket := "synthetic-ticket"
	q, b, mac, e := SignMembersPresenceRequest(keys, now, cap, ticket, inc, a)
	if e != nil {
		t.Fatal(e)
	}
	if got, e := VerifyMembersPresenceRequest(keys, now, ticket, b, mac); e != nil || !got.Matches(cap) || !SameMembersPresenceAudience(got.Audience, a) {
		t.Fatal(e)
	}
	if _, e = VerifyMembersPresenceRequest(keys, now, ticket+"x", b, mac); e == nil {
		t.Fatal("wrong ticket")
	}
	if _, e = VerifyMembersPresenceRequest(keys, now.Add(DirectProjectionTTL), ticket, b, mac); e == nil {
		t.Fatal("expired")
	}
	if _, e = VerifyMembersPresenceRequest(keys, now, ticket, b, directMAC(keys.Request, "request", b)); e == nil {
		t.Fatal("cross purpose")
	}
	swapped := a
	swapped.Members = []MembersPresenceMember{{7, 21}, {9, 23}}
	if SameMembersPresenceAudience(a, swapped) {
		t.Fatal("membership ABA")
	}
	swapped = a
	swapped.Version++
	if SameMembersPresenceAudience(a, swapped) {
		t.Fatal("version drift")
	}
	for _, bad := range []MembersPresenceAudience{{Channel: a.Channel, Kind: "direct", Version: 1, Members: a.Members}, {Channel: a.Channel, Kind: "text", Version: 1, Members: []MembersPresenceMember{{9, 1}}}, {Channel: a.Channel, Kind: "text", Version: 1, Members: []MembersPresenceMember{{7, 1}, {9, 1}}}, {Channel: a.Channel, Kind: "voice", Version: 1, Members: make([]MembersPresenceMember, 129)}} {
		if _, _, _, e = SignMembersPresenceRequest(keys, now, cap, ticket, inc, bad); e == nil {
			t.Fatal("invalid roster")
		}
	}
	entries := []MembersPresenceEntry{{Account: 7, Membership: 21, Status: Online}, {Account: 9, Membership: 22, Label: &Label{ID: platform.RandomID(), Name: "Working", Emoji: "x"}}}
	rb, rm, e := SignMembersPresenceResponse(keys, now, q, b, entries)
	if e != nil {
		t.Fatal(e)
	}
	got, e := VerifyMembersPresenceResponse(keys, now, q, b, rb, rm)
	if e != nil || len(got) != 2 || got[1].Status != "" || got[1].Label == nil {
		t.Fatal("unknown status or known label lost")
	}
	if bytes.Contains(rb, []byte("lastConfirmedOnline")) {
		t.Fatal("timestamp")
	}
	for _, bad := range [][]MembersPresenceEntry{{entries[1], entries[0]}, {{Account: 7, Membership: 21, Status: DND}, entries[1]}, {entries[0], {Account: 9, Membership: 23, Status: Offline}}} {
		if _, _, e = SignMembersPresenceResponse(keys, now, q, b, bad); e == nil {
			t.Fatal("invalid results")
		}
	}
	var raw map[string]any
	if json.Unmarshal(rb, &raw) != nil {
		t.Fatal("json")
	}
	raw["lastConfirmedOnline"] = now
	altered, _ := json.Marshal(raw)
	if _, e = VerifyMembersPresenceResponse(keys, now, q, b, altered, directMAC(keys.Response, "members-presence-response-v1", altered)); e == nil {
		t.Fatal("extra timestamp")
	}
}

func TestMembersReadinessCannotReuseDirectProof(t *testing.T) {
	now := time.Now()
	keys := DirectKeys{Request: bytes.Repeat([]byte{1}, 32), Response: bytes.Repeat([]byte{2}, 32)}
	group := MembersReadinessKeys(keys)
	scope, inc := platform.RandomID(), platform.RandomID()
	q, raw, mac, e := SignDirectReadyRequest(group, now, scope, inc)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = VerifyDirectReadyRequest(keys, now, raw, mac); e == nil {
		t.Fatal("group request accepted as direct")
	}
	proof, sig, e := SignDirectReadyProof(group, now, q, raw)
	if e != nil || VerifyDirectReadyProof(group, now, q, raw, proof, sig) != nil {
		t.Fatal("group proof")
	}
	if VerifyDirectReadyProof(keys, now, q, raw, proof, sig) == nil {
		t.Fatal("group proof accepted as direct")
	}
}
