package messenger

import "testing"

func TestDirectPresenceReviewAudienceRequiresExactPrivatePairMembership(t *testing.T) {
	good := Channel{ID: "10000000-0000-4000-8000-000000000001", Kind: "direct", Visibility: "direct", Member: true, peerID: 2}
	if peer, e := directPresenceReviewPeer(1, good); e != nil || peer != 2 {
		t.Fatalf("%d %v", peer, e)
	}
	for _, alter := range []func(*Channel){func(c *Channel) { c.Member = false }, func(c *Channel) { c.Kind = "text" }, func(c *Channel) { c.Visibility = "public" }, func(c *Channel) { c.peerID = 0 }, func(c *Channel) { c.peerID = 1 }, func(c *Channel) { c.ID = "invalid" }} {
		bad := good
		alter(&bad)
		if peer, e := directPresenceReviewPeer(1, bad); peer != 0 || e == nil {
			t.Fatalf("%d %v", peer, e)
		}
	}
}
