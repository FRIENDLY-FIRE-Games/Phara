package messenger

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/platform"
)

type messageSubscription struct {
	channel  string
	account  int64
	wake     chan struct{}
	reserved bool
}
type messageRate struct {
	tokens float64
	at     time.Time
}

// An in-memory coalescing wake bus, not a content queue. Persistent replay
// is always from the transactional PostgreSQL event log. Multiple devices
// and process restarts use their own cursor; NOTIFY only reduces latency.
type MessageHub struct {
	mu                      sync.Mutex
	channels                map[string]map[*messageSubscription]struct{}
	accounts                map[int64]int
	rates                   map[int64]messageRate
	interactionRates        map[int64]messageRate
	attachmentRates         map[int64]messageRate
	attachmentDownloadRates map[int64]messageRate
	attachmentListRates     map[int64]messageRate
	attachmentUploads       chan struct{}
	attachmentDownloads     chan struct{}
	total                   int
}

func NewMessageHub() *MessageHub {
	return &MessageHub{channels: map[string]map[*messageSubscription]struct{}{}, accounts: map[int64]int{}, rates: map[int64]messageRate{}, interactionRates: map[int64]messageRate{}, attachmentRates: map[int64]messageRate{}, attachmentDownloadRates: map[int64]messageRate{}, attachmentListRates: map[int64]messageRate{}, attachmentUploads: make(chan struct{}, attachmentUploadSlots), attachmentDownloads: make(chan struct{}, attachmentDownloadSlots)}
}
func wakeSubscription(sub *messageSubscription) {
	select {
	case sub.wake <- struct{}{}:
	default:
	}
}
func (h *MessageHub) Wake(channel string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for sub := range h.channels[channel] {
		wakeSubscription(sub)
	}
}
func (h *MessageHub) WakeAccount(account int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, group := range h.channels {
		for sub := range group {
			if sub.account == account {
				wakeSubscription(sub)
			}
		}
	}
}

// Reserve before the WebSocket upgrade: unaffiliated pending clients consume
// the same account/global budget as established sockets, not channel presence.
func (h *MessageHub) reserveSocket(account int64) (*messageSubscription, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.total >= 256 || h.accounts[account] >= 8 {
		return nil, false
	}
	sub := &messageSubscription{account: account, wake: make(chan struct{}, 1), reserved: true}
	h.total++
	h.accounts[account]++
	return sub, true
}
func (h *MessageHub) attachSocket(sub *messageSubscription, channel string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !sub.reserved || sub.channel != "" || channel == "" {
		return false
	}
	sub.channel = channel
	if h.channels[channel] == nil {
		h.channels[channel] = map[*messageSubscription]struct{}{}
	}
	h.channels[channel][sub] = struct{}{}
	for item := range h.channels[channel] {
		wakeSubscription(item)
	}
	return true
}
func (h *MessageHub) Subscribe(channel string, account int64) (*messageSubscription, bool) {
	sub, ok := h.reserveSocket(account)
	if !ok {
		return nil, false
	}
	if !h.attachSocket(sub, channel) {
		h.Unsubscribe(sub)
		return nil, false
	}
	return sub, true
}
func (h *MessageHub) Unsubscribe(sub *messageSubscription) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !sub.reserved {
		return
	}
	sub.reserved = false
	h.total--
	h.accounts[sub.account]--
	if h.accounts[sub.account] == 0 {
		delete(h.accounts, sub.account)
	}
	if sub.channel == "" {
		return
	}
	group := h.channels[sub.channel]
	delete(group, sub)
	if len(group) == 0 {
		delete(h.channels, sub.channel)
	} else {
		for item := range group {
			wakeSubscription(item)
		}
	}
}
func (h *MessageHub) Presence(channel string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	seen := map[int64]bool{}
	for sub := range h.channels[channel] {
		seen[sub.account] = true
	}
	return len(seen)
}
func (h *MessageHub) AllowAttachment(account int64, now time.Time) bool {
	return h.allowRate(account, now, 3, .1, h.attachmentRates)
}
func (h *MessageHub) AllowAttachmentDownload(account int64, now time.Time) bool {
	return h.allowRate(account, now, 8, 2, h.attachmentDownloadRates)
}
func (h *MessageHub) AllowAttachmentList(account int64, now time.Time) bool {
	return h.allowRate(account, now, 6, .5, h.attachmentListRates)
}
func (h *MessageHub) ReserveAttachmentUpload() bool {
	select {
	case h.attachmentUploads <- struct{}{}:
		return true
	default:
		return false
	}
}
func (h *MessageHub) ReleaseAttachmentUpload() { <-h.attachmentUploads }
func (h *MessageHub) ReserveAttachmentDownload() bool {
	select {
	case h.attachmentDownloads <- struct{}{}:
		return true
	default:
		return false
	}
}
func (h *MessageHub) ReleaseAttachmentDownload() { <-h.attachmentDownloads }
func (h *MessageHub) AllowSend(account int64, now time.Time) bool {
	return h.allowRate(account, now, 12, 5, h.rates)
}
func (h *MessageHub) AllowInteraction(account int64, now time.Time) bool {
	return h.allowRate(account, now, 30, 12, h.interactionRates)
}
func (h *MessageHub) allowRate(account int64, now time.Time, capacity, refill float64, rates map[int64]messageRate) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(rates) >= 4096 {
		for id, rate := range rates {
			if now.Sub(rate.at) > 2*time.Minute {
				delete(rates, id)
			}
		}
	}
	rate, ok := rates[account]
	if !ok {
		if len(rates) >= 4096 {
			return false
		}
		rate = messageRate{tokens: capacity, at: now}
	}
	rate.tokens = min(capacity, rate.tokens+max(0, now.Sub(rate.at).Seconds()*refill))
	rate.at = now
	allowed := rate.tokens >= 1
	if allowed {
		rate.tokens--
	}
	rates[account] = rate
	return allowed
}
func (h *MessageHub) Run(ctx context.Context, db *pgxpool.Pool) {
	for ctx.Err() == nil {
		connection, err := db.Acquire(ctx)
		if err == nil {
			if _, err = connection.Exec(ctx, `LISTEN messenger_channel_events; LISTEN messenger_context_revision`); err == nil {
				for ctx.Err() == nil {
					notice, err := connection.Conn().WaitForNotification(ctx)
					if err != nil {
						break
					}
					if notice.Channel == "messenger_channel_events" && platform.ValidID(notice.Payload) {
						h.Wake(notice.Payload)
					} else if notice.Channel == "messenger_context_revision" {
						if account, err := strconv.ParseInt(notice.Payload, 10, 64); err == nil && account > 0 {
							h.WakeAccount(account)
						}
					}
				}
			}
			// A LISTEN connection must never be returned subscribed to a shared pool.
			raw := connection.Hijack()
			closeCtx, cancel := context.WithTimeout(context.Background(), time.Second)
			_ = raw.Close(closeCtx)
			cancel()
		}
		timer := time.NewTimer(time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
