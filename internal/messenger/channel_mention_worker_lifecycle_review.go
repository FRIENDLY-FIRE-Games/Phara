package messenger

// Unregistered durable worker lifecycle. Only in-app opaque acceptance
// adapter is admissible; no native sound, push, user-visible delivery or
// presentation claim. No ordinary caller starts this worker.
import (
	"bytes"
	"context"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
	"phara/internal/presence"
)

type mentionReviewPermitTransport interface {
	readiness(context.Context) (bool, error)
	permit(context.Context, mentionReviewOwnerRequest) (mentionReviewOwnerResponse, error)
}
type mentionReviewConsumedHandoff struct {
	Claim   mentionReviewClaim
	Digest  [32]byte
	Receipt presence.NotificationWorkerReceipt
}

// Actual negotiated app adapter must prove same authenticated socket+current
// owner final admission/ACK and persist the exact app-accepted CAS. A nil
// error or a browser-supplied boolean is NOT itself permission or completion.
type mentionReviewInAppAdapter interface {
	ready(context.Context) error
	socket(http.ResponseWriter, *http.Request, platform.Capability)
	accept(context.Context, mentionReviewConsumedHandoff) error
}
type mentionReviewWorker struct {
	store       Store
	incarnation string
	keys        presence.NotificationWorkerKeys
	owner       mentionReviewPermitTransport
	optional    mentionReviewOptionalAuthority
	app         mentionReviewInAppAdapter
	wake        chan struct{}
	running     atomic.Bool
	starting    atomic.Bool
}

func (w *mentionReviewWorker) valid() bool {
	return w != nil && w.store.DB != nil && platform.ValidID(w.store.Scope) && platform.ValidID(w.incarnation) && w.owner != nil && w.optional != nil && w.app != nil && len(w.keys.Request) == 32 && len(w.keys.Response) == 32 && !bytes.Equal(w.keys.Request, w.keys.Response) && !bytes.Equal(w.keys.Request, make([]byte, 32)) && !bytes.Equal(w.keys.Response, make([]byte, 32)) && w.wake != nil
}
func (w *mentionReviewWorker) Wake(_ string) {
	if w == nil || w.wake == nil {
		return
	}
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

func (w *mentionReviewWorker) Run(ctx context.Context) error {
	if !w.valid() {
		return errMentionReviewOwnerOracleRequired
	}
	if !w.starting.CompareAndSwap(false, true) {
		return errMentionReviewOwnerOracleRequired
	}
	defer w.starting.Store(false)
	var floor time.Time
	if e := w.store.DB.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&floor); e != nil {
		return e
	}
	w.running.Store(true)
	defer w.running.Store(false)
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		case <-w.wake:
		}
		// Bounded housekeeping: no old/current consumed/pending expired row can
		// become a fresh claim. No recipient data or failure reason in wake/logs.
		if e := w.suppressExpired(ctx); e != nil {
			continue
		}
		for n := 0; n < 8; n++ {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			var c mentionReviewClaim
			var ok bool
			e := pgx.BeginFunc(ctx, w.store.DB, func(tx pgx.Tx) error {
				var e error
				c, ok, e = w.store.claimNextMentionReviewInAppSince(ctx, tx, w.incarnation, floor)
				return e
			})
			if e != nil || !ok {
				break
			}
			// Failed owner/app never falls back to another surface or later retry.
			_ = w.process(ctx, c)
		}
	}
}
func (w *mentionReviewWorker) suppressExpired(ctx context.Context) error {
	// Limit work per poll; immutable dispatch rows are never reopened. Pending
	// or consumed stale lease from crash becomes terminal, no ACK fabricated.
	_, e := w.store.DB.Exec(ctx, "WITH stale AS(SELECT d.dispatch_id,d.surface FROM messenger_channel_mention_review_dispatch d JOIN messenger_channel_mention_review_intent i ON i.dispatch_id=d.dispatch_id WHERE i.scope=$1::uuid AND i.incarnation=$2::uuid AND d.state IN('pending','consumed') AND (d.lease_until IS NULL OR d.lease_until<=clock_timestamp()) ORDER BY d.dispatch_id,d.surface LIMIT 64 FOR UPDATE OF d SKIP LOCKED) UPDATE messenger_channel_mention_review_dispatch d SET state='suppressed' FROM stale WHERE d.dispatch_id=stale.dispatch_id AND d.surface=stale.surface", w.store.Scope, w.incarnation)
	return e
}
func (w *mentionReviewWorker) process(parent context.Context, claim mentionReviewClaim) (result error) {
	if !w.valid() || claim.Binding.Surface != "in-app" {
		return errMentionReviewOwnerOracleRequired
	}
	ctx, cancel := context.WithDeadline(parent, claim.LeaseUntil)
	defer cancel()
	var digest [32]byte
	consumed := false
	accepted := false
	// Lost owner response, revoked ACL, unknown preferences, expired lease or
	// process cancellation: terminally close independently of cancelled call.
	// If DB unavailable, next bounded sweep closes the expired one-shot lease.
	defer func() {
		if accepted {
			return
		}
		clean, stop := context.WithTimeout(context.WithoutCancel(parent), time.Second)
		defer stop()
		_ = pgx.BeginFunc(clean, w.store.DB, func(tx pgx.Tx) error {
			if consumed {
				return w.store.closeMentionReviewConsumed(clean, tx, claim, w.incarnation, digest)
			}
			return w.store.suppressMentionReviewClaim(clean, tx, claim, w.incarnation)
		})
	}()
	here, e := w.owner.readiness(ctx)
	if e != nil || claim.Binding.Reasons == mentionReviewHere && !here {
		return errMentionReviewOwnerOracleRequired
	}
	if e = w.app.ready(ctx); e != nil {
		return errMentionReviewOwnerOracleRequired
	}
	build := func(op, permit string) (mentionReviewOwnerRequest, error) {
		var q mentionReviewOwnerRequest
		e := pgx.BeginFunc(ctx, w.store.DB, func(tx pgx.Tx) error {
			var e error
			q, e = w.store.buildMentionReviewOwnerRequest(ctx, tx, claim, w.incarnation, w.keys, op, permit, w.optional)
			return e
		})
		return q, e
	}
	reserve, e := build(presence.NotificationReserve, "")
	if e != nil {
		return e
	}
	reservedResponse, e := w.owner.permit(ctx, reserve)
	if e != nil {
		return e
	}
	reserved, e := verifyMentionReviewReceipt(w.keys, time.Now(), claim, presence.NotificationReserve, reserve, reservedResponse)
	if e != nil {
		return e
	}
	consume, e := build(presence.NotificationConsume, reserved.Permit.ID)
	if e != nil {
		return e
	}
	consumedResponse, e := w.owner.permit(ctx, consume)
	if e != nil {
		return e
	}
	receipt, e := verifyMentionReviewReceipt(w.keys, time.Now(), claim, presence.NotificationConsume, consume, consumedResponse)
	if e != nil {
		return e
	}
	e = pgx.BeginFunc(ctx, w.store.DB, func(tx pgx.Tx) error {
		var e error
		digest, e = w.store.consumeMentionReviewClaim(ctx, tx, claim, w.incarnation, w.keys, reserve, reservedResponse, consume, consumedResponse, w.optional)
		return e
	})
	if e != nil {
		return e
	}
	consumed = true
	if e = w.app.accept(ctx, mentionReviewConsumedHandoff{claim, digest, receipt}); e != nil {
		return e
	}
	// No bool/transport return is proof. Only the exact authenticated app
	// adapter's durable app-accepted CAS may complete this lifecycle; no
	// presented/native claim. Production adapter/route still unavailable.
	e = w.store.DB.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM messenger_channel_mention_review_dispatch d JOIN messenger_channel_mention_review_intent i ON i.dispatch_id=d.dispatch_id WHERE i.scope=$1::uuid AND i.incarnation=$2::uuid AND d.dispatch_id=$3::uuid AND d.surface='in-app' AND d.lease_id=$4::uuid AND d.permit_digest=$5 AND d.state='app-accepted' AND d.acknowledged_at IS NOT NULL)", claim.Binding.Key.Scope, w.incarnation, claim.Binding.DispatchID, claim.LeaseID, digest[:]).Scan(&accepted)
	if e != nil || !accepted {
		return errMentionReviewOwnerOracleRequired
	}
	return nil
}
