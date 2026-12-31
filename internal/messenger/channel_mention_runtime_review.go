package messenger

// Dormant startup and actual Server composition boundary. Ordinary binaries
// cannot activate this review before numbered durable schema, actual owner
// private transport/key readiness and production worker/recipient approval.
import (
	"context"
	"errors"
	"net/http"

	"phara/internal/platform"
	"phara/internal/presence"
)

const channelMentionSendCapability = "channel-mention-send-v1"
const channelMentionHereCapability = "channel-mention-here-v1"
const channelMentionAppCapability = "channel-mention-app-v2"
const channelMentionSocketPath = "/api/messenger/v1/mentions/ws"

// Must remain false until actual numbered schema, verified separate owner policy
// reserve/consume, supervised worker and current recipient acceptance are integrated.
const ordinaryChannelMentionRuntimeApproved = false

func ChannelMentionReviewStartupGuard(raw string) error {
	switch raw {
	case "", "0":
		return nil
	case "1":
		return errors.New("messenger mention review activation unavailable: durable owner/schema/worker release gate not approved")
	default:
		return errors.New("invalid messenger mention review flag; expected 0")
	}
}

// No normal constructor or environment can install this pointer. A tagged
// synthetic fixture may bind real isolated owner HTTP, disposable schema,
// durable worker wake/poll and current recipient socket admission.
type channelMentionRuntimeReview struct {
	composition *mentionReviewSendComposition
	localReady  func(context.Context) error         // production candidate exact compiled schema manifest
	ownerReady  func(context.Context) (bool, error) // independently verified current owner/lease readiness, here capability
	workerWake  func(string)                        // only committed message ID, never recipients; durable polling independent
	socket      func(http.ResponseWriter, *http.Request, platform.Capability)
	appV2       bool // concrete approved factory only; tagged legacy fixture remains false
	quietVoice  *effectiveQuietVoiceReview
}

func (r *channelMentionRuntimeReview) valid() bool {
	return r != nil && r.composition.valid() && r.ownerReady != nil && r.workerWake != nil && r.socket != nil
}
func (s Server) mentionRuntimeReady(ctx context.Context) (bool, bool) {
	r := s.channelMentionRuntimeReview
	if !ordinaryChannelMentionRuntimeApproved || !r.valid() || s.Store.DB == nil || s.Identity == nil {
		return false, false
	}
	// Actual fixture relation existence and exact current scope. This is not a
	// production schema stamp; normal startup guard cannot activate it.
	var scope string
	var ready bool
	e := s.Store.DB.QueryRow(ctx, "SELECT server_scope::text,to_regclass('messenger_channel_mention_review_rate') IS NOT NULL AND to_regclass('messenger_channel_mention_review_intent') IS NOT NULL AND to_regclass('messenger_channel_mention_review_dispatch') IS NOT NULL FROM messenger_platform_config WHERE singleton").Scan(&scope, &ready)
	if e != nil || !ready || scope != s.Store.Scope {
		return false, false
	}
	if r.localReady != nil && r.localReady(ctx) != nil {
		return false, false
	}
	ownerCtx, cancel := context.WithTimeout(ctx, presence.ChannelMentionAudienceTTL)
	defer cancel()
	here, e := r.ownerReady(ownerCtx)
	if e != nil {
		return false, false
	}
	return true, here
}
func (s Server) mentionReadReady(ctx context.Context) bool {
	if s.channelMentionReadReview {
		return true
	} // independently safe historical read fixture
	ready, _ := s.mentionRuntimeReady(ctx)
	return ready
}
func (s Server) mentionSendComposition(ctx context.Context, raw []byte) *mentionReviewSendComposition {
	// Ordinary valid body and literal text must not depend on owner availability.
	if !s.channelMentionRuntimeReview.valid() {
		return nil
	}
	b, e := normalizeChannelMentionReviewBody(raw, s.Store.Scope)
	if e != nil || len(b.ChannelMentions) == 0 {
		return nil
	}
	_, here, e := mentionReviewKinds(b)
	if e != nil {
		return nil
	}
	ready, hereReady := s.mentionRuntimeReady(ctx)
	if !ready || here && !hereReady {
		return nil
	}
	return s.channelMentionRuntimeReview.composition
}
func (s Server) mentionSocketReview(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.authorize(w, r)
	if !ok {
		return
	}
	ready, _ := s.mentionRuntimeReady(r.Context())
	if !ready {
		unavailable(w)
		return
	}
	// The private runtime handler separately negotiates opaque handle and
	// current signed owner session; ordinary stream ACK is never app acceptance.
	s.channelMentionRuntimeReview.socket(w, r, cap)
}
