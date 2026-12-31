package messenger

// Review-only optional interface. Ordinary Server.registerVoiceSocial never
// assigns it; v1 socket/ring behavior remains unchanged. The only concrete
// implementation is explicit tagged no-media fixture, not ingress authority.
import (
	"context"
	"phara/internal/platform"
	"time"
)

type voiceSocialQuietReview interface {
	bind(context.Context, *voiceSocialSubscription, platform.Capability, string) (voiceSocialQuietPeer, error)
	reserve(context.Context, socialParticipant) (*voiceSocialSubscription, string, bool)
}
type voiceSocialQuietPeer interface {
	generations() (int64, int64)
	poll(context.Context, func(any) error) bool
	ack(context.Context, string, string) bool
	claim(context.Context, string, func() bool) (time.Time, bool)
	close()
}
type voiceSocialQuietAck struct {
	Type    string `json:"type"`
	EventID string `json:"eventId"`
	Nonce   string `json:"nonce"`
}
