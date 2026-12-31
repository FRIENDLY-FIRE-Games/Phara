package messenger

import (
	"context"
	"phara/internal/platform"
	"phara/internal/quietdelivery"
	"sync"
	"sync/atomic"
	"time"
)

// Concrete current voice-social consumer. Only existing optional ring tone and
// notice are affected; no active call, media, message, unread or reaction change.
// A separately checked compiled feature and real owner readiness are required.
type effectiveRingFenceFrame struct {
	Type       string                  `json:"type"`
	EventID    string                  `json:"eventId,omitempty"`
	Nonce      string                  `json:"nonce,omitempty"`
	Kind       platform.QuietFenceKind `json:"kind,omitempty"`
	Generation int64                   `json:"generation,omitempty"`
}

func newEffectiveQuietVoiceReview(ctx context.Context, s Server, client *mentionOwnerTransportReview) (*effectiveQuietVoiceReview, error) {
	if !ordinaryChannelMentionRuntimeApproved || s.Store.DB == nil || s.Identity == nil || s.Voice == nil || s.voiceSocialDisabled() || client == nil || client.config.Scope != s.Store.Scope {
		return nil, quietdelivery.ErrFence
	}
	if _, e := client.readiness(ctx); e != nil {
		return nil, e
	}
	var current bool
	fc := quietdelivery.FenceContext{Scope: s.Store.Scope, Incarnation: client.config.Incarnation}
	if e := s.Store.DB.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM messenger_draft_quiet_fence_context WHERE singleton AND server_scope=$1::uuid AND incarnation=$2::uuid AND phase='open')`, fc.Scope, fc.Incarnation).Scan(&current); e != nil || !current {
		return nil, quietdelivery.ErrFence
	}
	return &effectiveQuietVoiceReview{s: s, fence: quietdelivery.Messenger{DB: s.Store.DB, Context: fc}, client: client, instance: platform.RandomID(), peers: map[string]*effectiveQuietVoicePeer{}}, nil
}

type effectiveQuietVoiceReview struct {
	s        Server
	fence    quietdelivery.Messenger
	client   *mentionOwnerTransportReview
	instance string
	mu       sync.Mutex
	peers    map[string]*effectiveQuietVoicePeer
	sealed   atomic.Bool
}
type effectiveQuietVoicePeer struct {
	owner     *effectiveQuietVoiceReview
	sub       *voiceSocialSubscription
	cap       platform.Capability
	ticket    string
	lease     quietdelivery.ReceiverLease
	blocked   atomic.Bool
	closed    atomic.Bool
	sent      map[string]string // single socket writer only
	waitSince time.Time
	drained   bool
}

func (q *effectiveQuietVoiceReview) bind(ctx context.Context, sub *voiceSocialSubscription, cap platform.Capability, ticket string) (voiceSocialQuietPeer, error) {
	if q.sealed.Load() || sub == nil || sub.member.account != cap.Subject || q.s.voiceSocialDisabled() {
		return nil, quietdelivery.ErrFence
	}
	if _, e := q.client.readiness(ctx); e != nil {
		return nil, e
	}
	snap, e := q.client.Snapshot(ctx, ticket, cap)
	if e != nil {
		return nil, e
	}
	lease, e := q.fence.RegisterReceiver(ctx, cap, q.instance, platform.RandomID(), snap, q.s.now())
	if e != nil {
		return nil, e
	}
	p := &effectiveQuietVoicePeer{owner: q, sub: sub, cap: cap, ticket: ticket, lease: lease, sent: map[string]string{}}
	q.mu.Lock()
	existing := q.peers[sub.member.id]
	if existing == nil {
		q.peers[sub.member.id] = p
	}
	q.mu.Unlock()
	if existing != nil {
		p.close()
		return nil, quietdelivery.ErrFence
	}
	return p, nil
}
func (q *effectiveQuietVoiceReview) reserve(ctx context.Context, target socialParticipant) (*voiceSocialSubscription, string, bool) {
	q.mu.Lock()
	p := q.peers[target.id]
	q.mu.Unlock()
	if q.sealed.Load() || p == nil || p.sub.member != target || p.blocked.Load() || p.closed.Load() || !p.current(ctx) {
		return nil, "", false
	}
	dispatch := platform.RandomID()
	if _, e := q.client.Reserve(ctx, p.ticket, p.cap, p.lease, dispatch); e != nil {
		return nil, "", false
	}
	if p.blocked.Load() || p.closed.Load() || ctx.Err() != nil {
		return nil, "", false
	}
	return p.sub, dispatch, true
}
func (p *effectiveQuietVoicePeer) current(ctx context.Context) bool {
	if p.owner.sealed.Load() || p.closed.Load() {
		return false
	}
	q := p.owner
	now := q.s.now()
	cap, e := q.s.Tickets.Verify(p.ticket, now)
	if e != nil || cap.Subject != p.cap.Subject || cap.SessionID != p.cap.SessionID || cap.SessionEpoch != p.cap.SessionEpoch || cap.ServerScope != p.cap.ServerScope || cap.ExpiresAt != p.cap.ExpiresAt || q.s.voiceSocialDisabled() {
		return false
	}
	revoked, e := q.s.Store.Revoked(ctx, p.cap)
	if e != nil || revoked {
		return false
	}
	current, e := q.s.Identity.Check(ctx, p.ticket)
	if e != nil || !current || ctx.Err() != nil || p.cap.ExpiresAt <= q.s.now().Unix() {
		return false
	}
	// Existing VoiceController revalidates exact current SFU active session and
	// membership. A refreshed signed ticket for the SAME exact session epoch is acceptable; both tickets are independently current.
	q.s.Voice.mu.Lock()
	session := q.s.Voice.sessions[p.sub.member.id]
	same := session != nil && session.cap.ServerScope == p.cap.ServerScope && session.cap.Subject == p.cap.Subject && session.cap.SessionID == p.cap.SessionID && session.cap.SessionEpoch == p.cap.SessionEpoch
	q.s.Voice.mu.Unlock()
	if !same {
		return false
	}
	actual, e := q.s.Voice.socialByID(ctx, p.sub.member.id)
	return e == nil && actual == p.sub.member
}
func (p *effectiveQuietVoicePeer) generations() (int64, int64) {
	return p.lease.Versions.Global, p.lease.Versions.Own
}
func (p *effectiveQuietVoicePeer) close() {
	if !p.closed.CompareAndSwap(false, true) {
		return
	}
	p.blocked.Store(true)
	q := p.owner
	q.mu.Lock()
	if q.peers[p.sub.member.id] == p {
		delete(q.peers, p.sub.member.id)
	}
	q.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = q.fence.CloseReceiver(ctx, p.lease)
}
func (p *effectiveQuietVoicePeer) poll(ctx context.Context, write func(any) error) bool {
	if !p.current(ctx) {
		return false
	}
	q := p.owner
	commands, e := q.fence.PendingCommands(ctx, p.lease)
	if e != nil {
		return false
	}
	if len(commands) > 0 {
		p.blocked.Store(true)
		for _, c := range commands {
			if prior := p.sent[c.EventID]; prior != "" {
				if prior != c.Nonce {
					return false
				}
				continue
			}
			if len(p.sent) >= 8 {
				return false
			}
			p.sent[c.EventID] = c.Nonce
			if e = write(effectiveRingFenceFrame{Type: "fence", EventID: c.EventID, Nonce: c.Nonce, Kind: c.Kind, Generation: c.Generation}); e != nil {
				return false
			}
		}
		return true
	}
	if p.drained {
		return false
	}
	snap, e := q.client.Snapshot(ctx, p.ticket, p.cap)
	if e != nil {
		return false
	}
	if snap.Versions != p.lease.Versions {
		p.blocked.Store(true)
		if p.waitSince.IsZero() {
			p.waitSince = q.s.now()
		}
		return q.s.now().Sub(p.waitSince) <= 3*time.Second
	}
	if p.blocked.Load() || !p.waitSince.IsZero() {
		return false
	}
	return q.fence.RenewReceiver(ctx, p.lease, p.cap, snap, q.s.now()) == nil
}
func (p *effectiveQuietVoicePeer) ack(ctx context.Context, event, nonce string) bool {
	if p.sent[event] != nonce || !p.current(ctx) {
		return false
	}
	if e := p.owner.fence.Acknowledge(ctx, p.lease, event, nonce); e != nil {
		return false
	}
	delete(p.sent, event)
	p.drained = true
	p.blocked.Store(true)
	return true
}
func (p *effectiveQuietVoicePeer) claim(ctx context.Context, dispatch string, recheck func() bool) (time.Time, bool) {
	if p.blocked.Load() || p.closed.Load() || recheck == nil || !p.current(ctx) || !recheck() {
		return time.Time{}, false
	}
	q := p.owner
	// Reserve is not authority. Consume exact server dispatch, then obtain a
	// fresh separately signed current owner snapshot after consume. Preserve
	// existing source/target/DND checks before AND after each network wait.
	permit, e := q.client.Consume(ctx, p.ticket, p.cap, p.lease, dispatch)
	if e != nil || !p.current(ctx) || !recheck() {
		return time.Time{}, false
	}
	snap, e := q.client.SnapshotReceipt(ctx, p.ticket, p.cap)
	if e != nil || !p.current(ctx) || !recheck() {
		return time.Time{}, false
	}
	if e = q.fence.ClaimVerifiedActivity(ctx, p.lease, p.cap, snap, dispatch, permit, q.s.now()); e != nil {
		return time.Time{}, false
	}
	deadline := permit.Receipt().Deadline()
	if next := snap.Receipt().Deadline(); next.Before(deadline) {
		deadline = next
	}
	ok := !p.blocked.Load() && !p.closed.Load() && p.current(ctx) && recheck() && q.s.now().Before(deadline)
	return deadline, ok
}
