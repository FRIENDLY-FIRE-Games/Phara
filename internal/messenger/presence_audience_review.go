package messenger

// Review-only local audience boundary. This does not fetch another account's
// activity and is not registered. Existing authenticated server must derive
// viewer from its current capability; never use a request account parameter.
import (
	"context"
	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
)

func directPresenceReviewPeer(viewer int64, c Channel) (int64, error) {
	if viewer <= 0 || !platform.ValidID(c.ID) || c.Kind != "direct" || c.Visibility != "direct" || !c.Member || c.peerID <= 0 || c.peerID == viewer {
		return 0, errChannelNotFound
	}
	return c.peerID, nil
}

type directPresenceAudienceBinding struct{ Peer, Version, ViewerMembership, PeerMembership int64 }

func (s Store) directPresenceReviewBinding(ctx context.Context, viewer int64, channel string) (directPresenceAudienceBinding, error) {
	var out directPresenceAudienceBinding
	if s.DB == nil || viewer <= 0 || !platform.ValidID(channel) {
		return out, errChannelNotFound
	}
	e := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if e := lockChannel(ctx, tx, channel); e != nil {
			return e
		}
		c, e := memberChannel(ctx, tx, viewer, channel)
		if e != nil {
			return e
		}
		peer, e := directPresenceReviewPeer(viewer, c)
		if e != nil || c.Version <= 0 {
			return errChannelNotFound
		}
		out.Peer, out.Version = peer, c.Version
		// Require both exact current membership rows, not just the viewer's
		// direct-pair catalogue entry. Membership row identity fences leave/rejoin.
		e = tx.QueryRow(ctx, `SELECT v.id,p.id FROM messenger_channel_members v JOIN messenger_channel_members p ON p.channel_id=v.channel_id AND p.account_id=$3 AND p.left_at IS NULL WHERE v.channel_id=$1::uuid AND v.account_id=$2 AND v.left_at IS NULL`, channel, viewer, peer).Scan(&out.ViewerMembership, &out.PeerMembership)
		if e != nil || out.ViewerMembership <= 0 || out.PeerMembership <= 0 || out.ViewerMembership == out.PeerMembership {
			return errChannelNotFound
		}
		return nil
	})
	if e != nil {
		return directPresenceAudienceBinding{}, errChannelNotFound
	}
	return out, nil
}
func (s Store) directPresenceReviewAudience(ctx context.Context, viewer int64, channel string) (int64, error) {
	binding, e := s.directPresenceReviewBinding(ctx, viewer, channel)
	return binding.Peer, e
}
