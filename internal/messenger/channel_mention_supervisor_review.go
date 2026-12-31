package messenger

// Review-only supervised mention worker factory. Never registers ordinary
// routes or publishes readiness before exact approved prepare, actual worker
// startup floor and current local/owner/app health. No restart/catch-up loop.
import (
	"context"
	"errors"
	"time"
)

type mentionRuntimeSupervisorReview struct {
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
	seal   func()
	err    error // written once before closing done
}

func (s *mentionRuntimeSupervisorReview) stop(parent context.Context) error {
	if s == nil || s.cancel == nil || s.done == nil {
		return errMentionReviewOwnerOracleRequired
	}
	s.cancel()
	if s.seal != nil {
		s.seal()
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	select {
	case <-s.done:
		if errors.Is(s.err, context.Canceled) {
			return nil
		}
		return s.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func startMentionRuntimeReview(parent context.Context, server Server, c mentionRuntimeConfigReview, optional mentionReviewOptionalAuthority, app mentionReviewInAppAdapter) (*channelMentionRuntimeReview, *mentionRuntimeSupervisorReview, error) {
	// The immutable approved manifest gate is first even before any goroutine.
	// Missing production configuration remains inert and ordinary caller absent.
	if parent.Err() != nil {
		return nil, nil, parent.Err()
	}
	warm, stopWarm := context.WithTimeout(parent, 2*time.Second)
	runtime, worker, e := prepareMentionRuntimeReview(warm, server, c, optional, app)
	stopWarm()
	if e != nil {
		return nil, nil, e
	}
	ctx, cancel := context.WithCancel(parent)
	supervisor := &mentionRuntimeSupervisorReview{ctx: ctx, cancel: cancel, done: make(chan struct{})}
	originalReady, originalWake := runtime.ownerReady, runtime.workerWake
	runtime.ownerReady = func(ctx context.Context) (bool, error) {
		if supervisor.ctx.Err() != nil {
			return false, errMentionReviewOwnerOracleRequired
		}
		return originalReady(ctx)
	}
	runtime.workerWake = func(id string) {
		if supervisor.ctx.Err() == nil {
			originalWake(id)
		}
	}
	if bound, ok := worker.app.(*mentionCurrentAppAdapterReview); ok {
		supervisor.seal = func() {
			bound.seal()
			if runtime.quietVoice != nil {
				runtime.quietVoice.sealed.Store(true)
			}
		}
	}
	go func() {
		defer close(supervisor.done)
		if supervisor.seal != nil {
			defer supervisor.seal()
		}
		supervisor.err = worker.Run(ctx)
	}()
	fail := func(cause error) (*channelMentionRuntimeReview, *mentionRuntimeSupervisorReview, error) {
		cancel()
		if joined := supervisor.stop(context.WithoutCancel(parent)); joined != nil {
			return nil, supervisor, joined
		}
		return nil, nil, cause
	}
	wait, cancelWait := context.WithTimeout(parent, 2*time.Second)
	defer cancelWait()
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	for {
		if worker.running.Load() {
			if runtime.localReady == nil || runtime.localReady(wait) != nil {
				return fail(errMentionReviewOwnerOracleRequired)
			}
			if _, e = runtime.ownerReady(wait); e != nil {
				return fail(e)
			} // Here may legitimately be false.
			if wait.Err() != nil || supervisor.ctx.Err() != nil || !worker.running.Load() {
				return fail(errMentionReviewOwnerOracleRequired)
			}
			return runtime, supervisor, nil // caller may only now consider separately approved registration.
		}
		select {
		case <-wait.Done():
			return fail(wait.Err())
		case <-supervisor.done:
			return fail(errMentionReviewOwnerOracleRequired)
		case <-tick.C:
		}
	}
}
