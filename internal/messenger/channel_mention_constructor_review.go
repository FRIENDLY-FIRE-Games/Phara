package messenger

// Future release constructor, unregistered. Nothing in ordinary startup can
// call or install it. Empty compiled manifest pins intentionally deny until
// separately approved numbered additive migrations and real owner/app transport.
import (
	"context"

	"phara/internal/platform"
	"phara/internal/presence"
)

const approvedMentionMessengerManifest = ""
const approvedMentionOwnerManifest = ""

type mentionRuntimeConfigReview struct {
	Requested         bool
	MessengerSchema   int
	MessengerManifest string
	Owner             mentionOwnerTransportConfigReview
}

func validateMentionRuntimeConfigReview(c mentionRuntimeConfigReview, scope string) error {
	if !c.Requested {
		return errMentionReviewOwnerOracleRequired
	}
	if !platform.ValidID(scope) || c.Owner.Scope != scope || !platform.ValidID(c.Owner.Incarnation) || c.MessengerSchema <= 9 || c.MessengerSchema != schemaVersion || c.Owner.OwnerSchema <= 71 || !presence.ValidMentionRuntimeManifest(c.MessengerManifest) || !presence.ValidMentionRuntimeManifest(c.Owner.OwnerManifest) || c.MessengerManifest != approvedMentionMessengerManifest || c.Owner.OwnerManifest != approvedMentionOwnerManifest {
		return errMentionReviewOwnerOracleRequired
	}
	return nil
}
func prepareMentionRuntimeReview(ctx context.Context, s Server, c mentionRuntimeConfigReview, optional mentionReviewOptionalAuthority, app mentionReviewInAppAdapter) (*channelMentionRuntimeReview, *mentionReviewWorker, error) {
	// Before touching database/network/keys, enforce immutable compiled release
	// pins. No environment override or test fixture can lift these.
	if e := validateMentionRuntimeConfigReview(c, s.Store.Scope); e != nil || optional == nil || app != nil || s.Identity == nil {
		return nil, nil, errMentionReviewOwnerOracleRequired
	}
	localReady := func(ctx context.Context) error {
		digest, e := s.Store.mentionRuntimeManifestReview(ctx, c.MessengerSchema)
		if e != nil || digest != c.MessengerManifest {
			return errMentionReviewOwnerOracleRequired
		}
		return nil
	}
	if e := localReady(ctx); e != nil {
		return nil, nil, e
	}
	owner, e := newMentionOwnerTransportReview(c.Owner)
	if e != nil {
		return nil, nil, e
	}
	boundApp, e := newMentionCurrentAppAdapterReview(s, owner, optional)
	if e != nil {
		return nil, nil, e
	}
	app = boundApp
	if e = app.ready(ctx); e != nil {
		boundApp.seal()
		return nil, nil, e
	}
	if _, e = owner.readiness(ctx); e != nil {
		boundApp.seal()
		return nil, nil, e
	}
	var quietVoice *effectiveQuietVoiceReview
	if s.Voice != nil && !s.voiceSocialDisabled() {
		quietVoice, e = newEffectiveQuietVoiceReview(ctx, s, owner)
		if e != nil {
			boundApp.seal()
			return nil, nil, e
		}
	}
	worker := &mentionReviewWorker{store: s.Store, incarnation: c.Owner.Incarnation, keys: owner.config.WorkerKeys, owner: owner, optional: optional, app: app, wake: make(chan struct{}, 1)}
	runtime := &channelMentionRuntimeReview{composition: &mentionReviewSendComposition{incarnation: c.Owner.Incarnation, audienceKeys: owner.config.AudienceProofKeys, audience: owner.audience}, localReady: localReady, ownerReady: func(ctx context.Context) (bool, error) {
		if !worker.running.Load() {
			return false, errMentionReviewOwnerOracleRequired
		}
		if e := app.ready(ctx); e != nil {
			return false, e
		}
		return owner.readiness(ctx)
	}, workerWake: worker.Wake, socket: app.socket, appV2: true, quietVoice: quietVoice}
	// Caller must still run worker under supervised service context and
	// explicitly install runtime only after approved release. No side effects
	// from constructor; current compiled manifests make it unreachable.
	return runtime, worker, nil
}
