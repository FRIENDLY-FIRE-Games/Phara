package messenger

import (
	"bytes"
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"phara/internal/platform"
)

func TestMessageCacheMembershipProofAndInput(t *testing.T) {
	key := ReceiptKey(bytes.Repeat([]byte{9}, 32))
	cap := platform.Capability{Subject: 7, ServerScope: platform.RandomID(), SessionID: platform.RandomID(), SessionEpoch: 5}
	channel := platform.RandomID()
	access := messageAccess{MembershipID: 37, Visibility: "private"}
	proof := messageCacheMembershipProof(key, cap, channel, access)
	if len(proof) != 43 || proof != messageCacheMembershipProof(key, cap, channel, access) {
		t.Fatal("proof is not stable for the current membership/session")
	}
	for _, mutate := range []func(*platform.Capability){
		func(c *platform.Capability) { c.Subject++ },
		func(c *platform.Capability) { c.SessionEpoch++ },
		func(c *platform.Capability) { c.SessionID = platform.RandomID() },
		func(c *platform.Capability) { c.ServerScope = platform.RandomID() },
	} {
		c := cap
		mutate(&c)
		if messageCacheMembershipProof(key, c, channel, access) == proof {
			t.Fatal("proof crossed account/session/server")
		}
	}
	for _, next := range []messageAccess{{MembershipID: 38, Visibility: "private"}, {MembershipID: 37, Visibility: "public"}} {
		if messageCacheMembershipProof(key, cap, channel, next) == proof {
			t.Fatal("proof crossed membership/visibility")
		}
	}
	if messageCacheMembershipProof(key, cap, platform.RandomID(), access) == proof || messageCacheMembershipProof(nil, cap, channel, access) != "" {
		t.Fatal("channel/key scope not enforced")
	}
	id := platform.RandomID()
	if ids, ok := messageCacheIDs(url.Values{}); !ok || len(ids) != 0 {
		t.Fatal("no-query membership refresh")
	}
	if ids, ok := messageCacheIDs(url.Values{"ids": {id}}); !ok || len(ids) != 1 || ids[0] != id {
		t.Fatal("one status ID")
	}
	for _, q := range []url.Values{{"ids": {""}}, {"ids": {id, id}}, {"ids": {id+","+id}}, {"ids": {id}, "foreign": {"1"}}, {"other": {id}}} {
		if _, ok := messageCacheIDs(q); ok {
			t.Fatal("invalid query accepted")
		}
	}
	raw, err := json.Marshal(MessageStatus{MessageID: id, sequence: 99, authorID: 7})
	if err != nil || strings.Contains(string(raw), "receiptToken") || strings.Contains(string(raw), "sequence") || strings.Contains(string(raw), "authorID") {
		t.Fatal("ordinary status wire contract changed", string(raw), err)
	}
}
