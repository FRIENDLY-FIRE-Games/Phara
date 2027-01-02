package quietdelivery

import (
	"context"
	"net/http"
	"phara/internal/platform"
	"phara/internal/presence"
)

// Source-only private client: no recipient witness, permit, ring, receiver,
// queue or ACK authority. Only the exact audience path and pinned private peer.
type MentionAudienceSourceClient struct{ client *http.Client }

func NewMentionAudienceSourceClient(c platform.PrivateMTLSConfigReview) (*MentionAudienceSourceClient, error) {
	if c.QuietPeerIP == "" {
		return nil, ErrRingReceiverProof
	}
	client, e := platform.NewPrivateMTLSClientReview(c, "app", presence.ChannelMentionAudienceTTL)
	if e != nil {
		return nil, e
	}
	tr, ok := client.Transport.(*http.Transport)
	if !ok {
		return nil, ErrRingReceiverProof
	}
	tr.DisableCompression = true
	return &MentionAudienceSourceClient{client: client}, nil
}
func (c *MentionAudienceSourceClient) Fetch(ctx context.Context, key []byte, verifier platform.Verifier, ticket string, b presence.ChannelMentionAudienceBinding) (presence.ChannelMentionAudienceProof, error) {
	if c == nil {
		return presence.ChannelMentionAudienceProof{}, ErrRingReceiverProof
	}
	return fetchMentionAudienceSource(ctx, c.client, "https://app:8445"+MentionAudiencePath, key, verifier, ticket, b)
}
func (c *MentionAudienceSourceClient) Close() {
	if c != nil && c.client != nil {
		c.client.CloseIdleConnections()
	}
}
