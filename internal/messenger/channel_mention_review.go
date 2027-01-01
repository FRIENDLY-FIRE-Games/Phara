package messenger

import "phara/internal/platform"

// Review-only context seam, intentionally not called by ordinary Store/HTTP.
// Eligibility is NOT authorization to send or expand: actual commit-time
// recipient/outbox and owner presence proof are mandatory before registration.
func channelMentionReviewEligible(body MessageBody, channel Channel, scope string, writerAuthorized, composedBody bool) bool {
	if !body.channelMentionReview || len(body.ChannelMentions) == 0 || body.scope != scope ||
		!platform.ValidID(channel.ID) || !channel.Member || !writerAuthorized || !composedBody ||
		(channel.Kind != "text" && channel.Kind != "voice") ||
		(channel.Visibility != "public" && channel.Visibility != "private") {
		return false
	}
	for _, ref := range body.ChannelMentions {
		if ref.Scope != scope || (ref.Kind != "all" && ref.Kind != "here") {
			return false
		}
	}
	return true
}
