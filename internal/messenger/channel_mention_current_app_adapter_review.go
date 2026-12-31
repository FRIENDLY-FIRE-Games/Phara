package messenger

// Review-only concrete same-connection in-app adapter. No ordinary caller or
// client UI yet. A durable worker selects exactly one current authenticated
// recipient connection, never enumerates users or queues past a fresh claim.
import (
	"context"
	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5"
	"net/http"
	"phara/internal/platform"
	"phara/internal/presence"
	"phara/internal/quietdelivery"
	"sync"
	"time"
)

const mentionCurrentWaitMax = 128
const mentionCurrentWaitTTL = 10 * time.Second

type mentionCurrentAppFrame struct {
	Type          string `json:"type"`
	Challenge     string `json:"challenge"`
	DispatchID    string `json:"dispatchId"`
	SocketBinding string `json:"socketBinding"`
	ServerScope   string `json:"serverScope"`
	AccountID     int64  `json:"accountId"`
}

func mentionCurrentAppEcho(offer, ack mentionCurrentAppFrame) bool {
	return offer.Type == "mention.app-admission" && platform.ValidID(offer.Challenge) && platform.ValidID(offer.DispatchID) && platform.ValidID(offer.SocketBinding) && platform.ValidID(offer.ServerScope) && offer.AccountID > 0 && ack == (mentionCurrentAppFrame{Type: "mention.app-accepted", Challenge: offer.Challenge, DispatchID: offer.DispatchID, SocketBinding: offer.SocketBinding, ServerScope: offer.ServerScope, AccountID: offer.AccountID})
}

type mentionCurrentCancelFrame struct {
	Type      string                     `json:"type"`
	Admission mentionCurrentAppFrame     `json:"admission"`
	Command   quietdelivery.FenceCommand `json:"command"`
}

func mentionCurrentCancelEcho(sent, reply mentionCurrentCancelFrame) bool {
	return sent.Type == "mention.cancel" && sent.Admission.Type == "mention.app-admission" && platform.ValidID(sent.Command.EventID) && platform.ValidID(sent.Command.Nonce) && sent.Command.Generation > 0 && (sent.Command.Kind == platform.QuietFenceGlobal || sent.Command.Kind == platform.QuietFenceRecipient) && reply == (mentionCurrentCancelFrame{Type: "mention.cancel-ack", Admission: sent.Admission, Command: sent.Command})
}

// Only after exact admission echo on current same socket. Expiry or
// disconnection remains unconfirmed, never physical UI or delivery.
type mentionCurrentBoundSocket interface {
	WriteJSON(v any) error
	ReadMessage() (int, []byte, error)
}

func drainMentionCurrentCancellation(ctx context.Context, conn mentionCurrentBoundSocket, r *mentionEffectiveReceiverReview, offer mentionCurrentAppFrame, currentIdentity func() error) {
	if ctx.Err() != nil || currentIdentity() != nil {
		return
	}
	commands, e := r.receiver.PendingCommands(ctx, r.lease)
	if e != nil {
		return
	}
	for _, command := range commands {
		sent := mentionCurrentCancelFrame{Type: "mention.cancel", Admission: offer, Command: command}
		if ctx.Err() != nil || currentIdentity() != nil || conn.WriteJSON(sent) != nil {
			return
		}
		typ, raw, e := conn.ReadMessage()
		var reply mentionCurrentCancelFrame
		if e != nil || typ != websocket.TextMessage || !platform.DecodeStrictJSON(raw, &reply) || !mentionCurrentCancelEcho(sent, reply) || currentIdentity() != nil {
			return
		}
		if e = r.receiver.Acknowledge(ctx, r.lease, command.EventID, command.Nonce); e != nil {
			return
		}
	}
}

type mentionCurrentPendingJob struct {
	ctx     context.Context
	handoff mentionReviewConsumedHandoff
	result  chan error
}
type mentionCurrentWaiting struct {
	cap     platform.Capability
	until   time.Time
	job     chan mentionCurrentPendingJob
	claimed bool // protected by adapter mutex, one-shot
}
type mentionCurrentAppAdapterReview struct {
	store    Store
	identity Introspector
	owner    *mentionOwnerTransportReview
	optional mentionReviewOptionalAuthority
	origin   string
	life     context.Context
	cancel   context.CancelFunc
	mu       sync.Mutex
	waiting  map[int64]*mentionCurrentWaiting
}

func newMentionCurrentAppAdapterReview(server Server, owner *mentionOwnerTransportReview, optional mentionReviewOptionalAuthority) (*mentionCurrentAppAdapterReview, error) {
	if server.Store.DB == nil || server.Identity == nil || owner == nil || optional == nil || server.Store.Scope != owner.config.Scope || server.PublicOrigin == "" {
		return nil, errMentionReviewOwnerOracleRequired
	}
	origin, e := platform.PublicOrigin(server.PublicOrigin)
	if e != nil || origin != server.PublicOrigin {
		return nil, errMentionReviewOwnerOracleRequired
	}
	life, cancel := context.WithCancel(context.Background())
	return &mentionCurrentAppAdapterReview{store: server.Store, identity: server.Identity, owner: owner, optional: optional, origin: origin, life: life, cancel: cancel, waiting: make(map[int64]*mentionCurrentWaiting)}, nil
}
func (a *mentionCurrentAppAdapterReview) seal() {
	if a != nil && a.cancel != nil {
		a.cancel()
	}
}
func (a *mentionCurrentAppAdapterReview) ready(ctx context.Context) error {
	if a == nil || a.life == nil || a.life.Err() != nil || a.store.DB == nil || a.owner == nil || a.identity == nil || a.optional == nil {
		return errMentionReviewOwnerOracleRequired
	}
	var current bool
	e := a.store.DB.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM messenger_draft_quiet_fence_context WHERE singleton AND server_scope=$1::uuid AND incarnation=$2::uuid AND phase='open' AND global_generation>0)`, a.store.Scope, a.owner.config.Incarnation).Scan(&current)
	if e != nil || !current {
		return errMentionReviewOwnerOracleRequired
	}
	return nil
}
func (a *mentionCurrentAppAdapterReview) socket(w http.ResponseWriter, r *http.Request, authenticated platform.Capability) {
	if a == nil || a.life == nil || a.owner == nil || a.identity == nil || a.life.Err() != nil || r.Method != http.MethodGet || r.URL.Path != channelMentionSocketPath || r.URL.RawPath != "" || r.URL.RawQuery != "" || r.URL.ForceQuery || r.Header.Get("Origin") != a.origin {
		denied(w)
		return
	}
	tickets := r.Header.Values("X-Phara-Capability")
	if len(tickets) != 1 {
		denied(w)
		return
	}
	ticket := tickets[0]
	cap, e := a.owner.config.TicketVerifier.Verify(ticket, time.Now())
	if e != nil || cap.Subject != authenticated.Subject || cap.SessionID != authenticated.SessionID || cap.SessionEpoch != authenticated.SessionEpoch || cap.ServerScope != a.store.Scope || !cap.Has("messenger:access") {
		denied(w)
		return
	}
	if revoked, e := a.store.Revoked(r.Context(), cap); e != nil || revoked {
		denied(w)
		return
	}
	if ok, e := a.identity.Check(r.Context(), ticket); e != nil || !ok {
		denied(w)
		return
	}
	entry := &mentionCurrentWaiting{cap: cap, until: time.Now().Add(mentionCurrentWaitTTL), job: make(chan mentionCurrentPendingJob, 1)}
	a.mu.Lock()
	if len(a.waiting) >= mentionCurrentWaitMax || a.waiting[cap.Subject] != nil || a.life.Err() != nil {
		a.mu.Unlock()
		unavailable(w)
		return
	}
	a.waiting[cap.Subject] = entry
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		if a.waiting[cap.Subject] == entry {
			delete(a.waiting, cap.Subject)
		}
		a.mu.Unlock()
	}()
	upgrader := websocket.Upgrader{HandshakeTimeout: time.Second, CheckOrigin: func(r *http.Request) bool { return r.Header.Get("Origin") == a.origin }}
	conn, e := upgrader.Upgrade(w, r, nil)
	if e != nil {
		return
	}
	defer conn.Close()
	timer := time.NewTimer(time.Until(entry.until))
	defer timer.Stop()
	select {
	case <-a.life.Done():
		return
	case <-r.Context().Done():
		return
	case <-timer.C:
		return
	case job := <-entry.job:
		ctx, cancel := context.WithCancel(job.ctx)
		defer cancel()
		stop := context.AfterFunc(r.Context(), cancel)
		defer stop()
		stopLife := context.AfterFunc(a.life, cancel)
		defer stopLife()
		e = a.acceptOnCurrentConnection(ctx, conn, ticket, cap, job.handoff)
		select {
		case job.result <- e:
		default:
		}
	}
}
func (a *mentionCurrentAppAdapterReview) accept(ctx context.Context, h mentionReviewConsumedHandoff) error {
	if a == nil || a.life == nil || a.owner == nil || a.life.Err() != nil || h.Claim.Binding.Key.Scope != a.store.Scope || h.Claim.Binding.Key.Incarnation != a.owner.config.Incarnation || h.Claim.Binding.Surface != "in-app" || !time.Now().Before(h.Claim.LeaseUntil) {
		return errMentionReviewOwnerOracleRequired
	}
	recipient := h.Claim.Binding.Key.Recipient
	a.mu.Lock()
	entry := a.waiting[recipient]
	if entry == nil || entry.claimed || !time.Now().Before(entry.until) || entry.cap.ExpiresAt <= time.Now().Unix() {
		a.mu.Unlock()
		return errMentionReviewOwnerOracleRequired
	}
	entry.claimed = true
	a.mu.Unlock()
	job := mentionCurrentPendingJob{ctx: ctx, handoff: h, result: make(chan error, 1)}
	select {
	case entry.job <- job:
	case <-ctx.Done():
		return ctx.Err()
	case <-a.life.Done():
		return errMentionReviewOwnerOracleRequired
	}
	select {
	case e := <-job.result:
		return e
	case <-ctx.Done():
		return ctx.Err()
	case <-a.life.Done():
		return errMentionReviewOwnerOracleRequired
	}
}
func (a *mentionCurrentAppAdapterReview) acceptOnCurrentConnection(parent context.Context, conn *websocket.Conn, ticket string, cap platform.Capability, h mentionReviewConsumedHandoff) error {
	if conn == nil || cap.Subject != h.Claim.Binding.Key.Recipient {
		return errMentionReviewOwnerOracleRequired
	}
	deadline := h.Claim.LeaseUntil
	if x := time.UnixMilli(h.Receipt.Permit.ExpiresAt); x.Before(deadline) {
		deadline = x
	}
	ctx, cancel := context.WithDeadline(parent, deadline)
	defer cancel()
	stopClose := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stopClose()
	conn.SetReadLimit(2048)
	if e := conn.SetReadDeadline(deadline); e != nil {
		return e
	}
	if e := conn.SetWriteDeadline(deadline); e != nil {
		return e
	}
	var hello struct {
		Type        string `json:"type"`
		Handle      string `json:"handle"`
		ServerScope string `json:"serverScope"`
		AccountID   int64  `json:"accountId"`
	}
	typ, raw, e := conn.ReadMessage()
	if e != nil || typ != websocket.TextMessage || !platform.DecodeStrictJSON(raw, &hello) || hello.Type != "mention.connect" || hello.ServerScope != cap.ServerScope || hello.AccountID != cap.Subject || len(hello.Handle) != 43 {
		return errMentionReviewOwnerOracleRequired
	}
	currentIdentity := func() error {
		if cap.ExpiresAt <= time.Now().Unix() {
			return errMentionReviewOwnerOracleRequired
		}
		if revoked, e := a.store.Revoked(ctx, cap); e != nil || revoked {
			return errMentionReviewOwnerOracleRequired
		}
		if ok, e := a.identity.Check(ctx, ticket); e != nil || !ok {
			return errMentionReviewOwnerOracleRequired
		}
		return nil
	}
	if e = currentIdentity(); e != nil {
		return e
	}
	if _, e = a.owner.readiness(ctx); e != nil {
		return e
	}
	return a.acceptCurrentBoundConnection(ctx, conn, ticket, cap, h, hello.Handle, deadline, currentIdentity)
}

// Caller has authenticated the current socket and checked owner readiness. The tagged disposable fixture exercises only this bound transaction kernel without signing general readiness.
func (a *mentionCurrentAppAdapterReview) acceptCurrentBoundConnection(ctx context.Context, conn mentionCurrentBoundSocket, ticket string, cap platform.Capability, h mentionReviewConsumedHandoff, handle string, deadline time.Time, currentIdentity func() error) error {
	var e error
	var now time.Time
	e = pgx.BeginFunc(ctx, a.store.DB, func(tx pgx.Tx) error {
		var e error
		now, e = a.store.checkMentionReviewConsumed(ctx, tx, h.Claim, a.owner.config.Incarnation, h.Digest, a.optional)
		return e
	})
	if e != nil {
		return e
	}
	q, request, mac, e := presence.SignMentionCurrentSocketRequest(a.owner.config.WorkerKeys, now, cap, ticket, handle, h.Receipt.Permit, h.Claim.LeaseID, h.Receipt.RequestID, platform.RandomID(), presence.Allow, presence.Allow, deadline)
	if e != nil {
		return e
	}
	proof, proofMAC, e := a.owner.socketCurrent(ctx, ticket, handle, q, request, mac)
	if e != nil {
		return e
	}
	receiver, e := a.store.registerMentionEffectiveReceiverReview(ctx, h, a.owner.config.WorkerKeys, a.owner.config.TicketVerifier, ticket, q, request, proof, proofMAC, a.optional)
	if e != nil {
		return e
	}
	defer receiver.close(context.WithoutCancel(ctx))
	binding := presence.MentionCurrentAppBinding{Socket: q, Proof: proof, ProofMAC: proofMAC, ReceiverInstance: receiver.lease.InstanceID, ReceiverLease: receiver.lease.LeaseID, Challenge: platform.RandomID()}
	check := func() error {
		if e := currentIdentity(); e != nil {
			return e
		}
		return pgx.BeginFunc(ctx, a.store.DB, func(tx pgx.Tx) error { return receiver.check(ctx, tx, a.optional) })
	}
	ownerCall := func(op string) error {
		if e := check(); e != nil {
			return e
		}
		q, body, mac, e := presence.SignMentionCurrentAppRequest(a.owner.config.WorkerKeys, time.Now(), ticket, op, binding, presence.Allow, presence.Allow, deadline)
		if e != nil {
			return e
		}
		raw, sig, e := a.owner.appCurrent(ctx, ticket, q, body, mac)
		if e != nil {
			return e
		}
		if _, e = presence.VerifyMentionCurrentAppReceipt(a.owner.config.WorkerKeys, time.Now(), ticket, q, body, raw, sig); e != nil {
			return e
		}
		return check()
	}
	if e = ownerCall(presence.MentionAppAdmit); e != nil {
		return e
	}
	offer := mentionCurrentAppFrame{Type: "mention.app-admission", Challenge: binding.Challenge, DispatchID: h.Claim.Binding.DispatchID, SocketBinding: receiver.proof.SocketBinding, ServerScope: cap.ServerScope, AccountID: cap.Subject}
	if e = conn.WriteJSON(offer); e != nil {
		return e
	}
	var echo mentionCurrentAppFrame
	typ, raw, e := conn.ReadMessage()
	if e != nil || typ != websocket.TextMessage || !platform.DecodeStrictJSON(raw, &echo) || !mentionCurrentAppEcho(offer, echo) {
		return errMentionReviewOwnerOracleRequired
	}
	committed := false
	defer func() {
		if !committed {
			drainMentionCurrentCancellation(ctx, conn, receiver, offer, currentIdentity)
		}
	}()
	if e = ownerCall(presence.MentionAppAck); e != nil {
		return e
	}
	// Only authenticated same-connection admission echo, exact signed owner ACK and actual
	// current local fence/visibility can write this one-use app-accepted state.
	e = pgx.BeginFunc(ctx, a.store.DB, func(tx pgx.Tx) error {
		if e := receiver.check(ctx, tx, a.optional); e != nil {
			return e
		}
		tag, e := tx.Exec(ctx, `UPDATE messenger_channel_mention_review_dispatch SET state='app-accepted',acknowledged_at=clock_timestamp() WHERE dispatch_id=$1::uuid AND surface='in-app' AND lease_id=$2::uuid AND lease_until>clock_timestamp() AND state='consumed' AND permit_digest=$3`, h.Claim.Binding.DispatchID, h.Claim.LeaseID, h.Digest[:])
		if e != nil || tag.RowsAffected() != 1 {
			return errMentionReviewOwnerOracleRequired
		}
		return nil
	})
	if e != nil {
		return e
	}
	// Echo only means the active app accepted the opaque admission. Do not
	// offer user-visible text until the owner ACK and local one-use CAS commit.
	// A later transport loss or current fence denial never catches up/replays.
	if e = currentIdentity(); e != nil {
		return e
	}
	if e = receiver.receiver.CheckActivityFence(ctx, receiver.lease, receiver.cap, receiver.snapshot, receiver.permit, time.Now()); e != nil {
		return e
	}
	committed = true
	offer.Type = "mention.app-committed"
	return conn.WriteJSON(offer)
}
