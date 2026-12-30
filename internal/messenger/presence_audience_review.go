package messenger

// Review-only local audience boundary. This does not fetch another account's
// activity and is not registered. Existing authenticated server must derive
// viewer from its current capability; never use a request account parameter.
import (
	"context"
	"phara/internal/platform"
)

func directPresenceReviewPeer(viewer int64, c Channel) (int64, error) {
	if viewer <= 0 || !platform.ValidID(c.ID) || c.Kind != "direct" || c.Visibility != "direct" || !c.Member || c.peerID <= 0 || c.peerID == viewer {
		return 0, errChannelNotFound
	}
	return c.peerID, nil
}
func (s Store) directPresenceReviewAudience(ctx context.Context, viewer int64, channel string) (int64, error) {
	// Existing query verifies active viewer membership, channel not archived,
	// and derives peer from the actual direct pair account_low/account_high.
	c, e := s.Channel(ctx, viewer, channel)
	if e != nil {
		return 0, e
	}
	return directPresenceReviewPeer(viewer, c)
}
