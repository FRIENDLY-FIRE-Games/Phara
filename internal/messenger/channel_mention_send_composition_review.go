package messenger

// Deliberately unregistered send composition seam. Ordinary HTTP and Store
// callers always pass nil; only an explicit isolated review caller can supply
// the authenticated owner audience transport and current incarnation.
import (
	"context"
	"crypto/ed25519"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
)

type mentionReviewSendComposition struct {
	incarnation  string
	inboxOnly    bool // terminal suppression, never queue any ordinary inbox intent for delivery
	audienceKeys map[string]ed25519.PublicKey
	// Internal service transport only. Ticket is exact sender capability;
	// expected members come from a server transaction, never client input.
	audience  func(context.Context, string, mentionReviewAudienceBinding) (mentionReviewSignedOwner, error)
	committed func(string, mentionReviewAudienceBinding, []mentionCommittedTarget)
}

func (g *mentionReviewSendComposition) valid() bool {
	if g == nil || g.inboxOnly && g.committed != nil || !platform.ValidID(g.incarnation) || g.audience == nil || len(g.audienceKeys) == 0 || len(g.audienceKeys) > 8 {
		return false
	}
	for id, key := range g.audienceKeys {
		if !platform.ValidKeyID(id) || len(key) != ed25519.PublicKeySize {
			return false
		}
	}
	return true
}
func (g *mentionReviewSendComposition) snapshot(ctx context.Context, tx pgx.Tx, s Store, cap platform.Capability, channel string, input MessageInput, body MessageBody, access messageAccess) (mentionReviewAudienceBinding, error) {
	if !g.valid() || !cap.Has("messenger:access") || cap.ServerScope != s.Scope || cap.ExpiresAt <= time.Now().Unix() || !platform.ValidID(input.ClientMessageID) || input.Reference != nil && (input.Reference.Kind == "forward" || input.Reference.Kind == "quote") {
		return mentionReviewAudienceBinding{}, errMentionReviewUnavailable
	}
	c, e := memberChannel(ctx, tx, cap.Subject, channel)
	if e != nil || !channelMentionReviewEligible(body, c, s.Scope, true, true) || c.Version != access.ChannelVersion {
		return mentionReviewAudienceBinding{}, errMentionReviewUnavailable
	}
	members, e := readMentionReviewMembers(ctx, tx, channel, "")
	if e != nil {
		return mentionReviewAudienceBinding{}, e
	}
	all, here, e := mentionReviewKinds(body)
	if e != nil {
		return mentionReviewAudienceBinding{}, e
	}
	var kinds int16
	if all {
		kinds |= mentionReviewAll
	}
	if here {
		kinds |= mentionReviewHere
	}
	return mentionReviewAudienceBinding{Scope: s.Scope, Incarnation: g.incarnation, Channel: channel, Session: cap.SessionID, Challenge: platform.RandomID(), ClientMessageID: input.ClientMessageID, ChannelVersion: access.ChannelVersion, Viewer: cap.Subject, SessionEpoch: cap.SessionEpoch, Kinds: kinds, Members: members}, nil
}
