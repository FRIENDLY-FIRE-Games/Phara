package quietdelivery

// Review-only implementation, kept unregistered. Ordinary server startup has
// no constructor/route for this transport; explicit tagged wrappers are below.
import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"io"
	"net/http"
	"phara/internal/platform"
	"time"
)

const runtimePath = "/quiet-fixture/exchange"
const runtimeLimit = 3 * platform.MaxEventBytes
const runtimeTimeout = 1500 * time.Millisecond

type signedRuntimeReceipt struct {
	Body   []byte      `json:"body"`
	Header http.Header `json:"header"`
}
type runtimeReply struct {
	Inbox    signedRuntimeReceipt  `json:"inbox"`
	Terminal *signedRuntimeReceipt `json:"terminal,omitempty"`
}
type runtimeExchange struct {
	endpoint string
	client   *http.Client
	context  FenceContext
	key      platform.WebhookKey
	verifier platform.WebhookVerifier
}

// A fresh signed event is accepted idempotently; the optional terminal is a
// separate signed receipt, never inferred from HTTP status or inbox acceptance.
func syntheticExchangeHandler(m Messenger, forward platform.WebhookVerifier, reverse platform.WebhookKey) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodPost || r.URL.Path != runtimePath || r.URL.RawQuery != "" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		raw, err := io.ReadAll(io.LimitReader(r.Body, platform.MaxEventBytes+1))
		if err != nil || len(raw) > platform.MaxEventBytes {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), runtimeTimeout)
		defer cancel()
		now := time.Now()
		v, err := forward.VerifyQuietFence(r.Header, raw, now, m.Context.Incarnation)
		if err != nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		inbox, err := m.Receive(ctx, v, now)
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		sign := func(receipt platform.QuietFenceReceipt) (signedRuntimeReceipt, error) {
			body, h, e := reverse.SignQuietReceipt(receipt, m.Context.Scope, m.Context.Incarnation, time.Now())
			return signedRuntimeReceipt{body, h}, e
		}
		reply := runtimeReply{}
		reply.Inbox, err = sign(inbox)
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if _, err = m.SweepExpired(ctx); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		terminal, err := m.ReadTerminalReceipt(ctx, v.Event().EventID, time.Now())
		if err == nil {
			signed, e := sign(terminal)
			if e != nil {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			reply.Terminal = &signed
		} else if !errors.Is(err, pgx.ErrNoRows) {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(reply)
	})
}

func (x runtimeExchange) exchange(ctx context.Context, event platform.QuietFenceEvent) (platform.VerifiedQuietReceipt, *platform.VerifiedQuietReceipt, error) {
	var none platform.VerifiedQuietReceipt
	now := time.Now()
	raw, h, e := x.key.SignQuietFence(event, x.context.Scope, x.context.Incarnation, now)
	if e != nil {
		return none, nil, e
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, x.endpoint, bytes.NewReader(raw))
	if e != nil {
		return none, nil, e
	}
	req.Header = h
	response, e := x.client.Do(req)
	if e != nil {
		return none, nil, ErrFence
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || response.Header.Get("Cache-Control") != "no-store" {
		return none, nil, ErrFence
	}
	data, e := io.ReadAll(io.LimitReader(response.Body, runtimeLimit+1))
	var reply runtimeReply
	if e != nil || len(data) > runtimeLimit || !platform.DecodeStrictJSON(data, &reply) {
		return none, nil, ErrFence
	}
	return x.verifyReply(event, reply, time.Now())
}
func (x runtimeExchange) verifyReply(event platform.QuietFenceEvent, reply runtimeReply, now time.Time) (platform.VerifiedQuietReceipt, *platform.VerifiedQuietReceipt, error) {
	var none platform.VerifiedQuietReceipt
	verify := func(r signedRuntimeReceipt) (platform.VerifiedQuietReceipt, error) {
		v, e := x.verifier.VerifyQuietReceipt(r.Header, r.Body, now, x.context.Incarnation)
		if e != nil || !v.Receipt().Matches(event) {
			return none, ErrFence
		}
		return v, nil
	}
	inbox, e := verify(reply.Inbox)
	if e != nil || inbox.Receipt().Status != platform.QuietFenceInbox {
		return none, nil, ErrFence
	}
	if reply.Terminal == nil {
		return inbox, nil, nil
	}
	terminal, e := verify(*reply.Terminal)
	if e != nil || terminal.Receipt().Status == platform.QuietFenceInbox {
		return none, nil, ErrFence
	}
	return inbox, &terminal, nil
}

// Same claim -> bounded send -> exact lease finish pattern as platform.Sender,
// but actual signed inbox completion is mandatory. A non-response can retry
// with a new lease; terminal is never promoted before durable inbox completion.
func (x runtimeExchange) sendClaim(ctx context.Context, o Owner, d Delivery) error {
	inbox, terminal, e := x.exchange(ctx, d.Event)
	if e != nil {
		if finish := o.FailDelivery(ctx, d, false); finish != nil {
			return finish
		}
		return e
	}
	if e = o.CompleteInbox(ctx, d, inbox, time.Now()); e != nil {
		return e
	}
	if terminal != nil {
		return o.RecordDrain(ctx, *terminal, time.Now())
	}
	return nil
}
func (x runtimeExchange) sendOne(ctx context.Context, o Owner) (bool, error) {
	d, ok, e := o.Claim(ctx)
	if e != nil || !ok {
		return ok, e
	}
	return true, x.sendClaim(ctx, o, d)
}

// Durable polling can resume after process replacement without an in-memory
// pending map. Multiple pollers only replay an exact immutable terminal.
func (x runtimeExchange) poll(ctx context.Context, o Owner) (int, error) {
	pending, e := o.pendingDrains(ctx)
	if e != nil {
		return 0, e
	}
	finished := 0
	for _, event := range pending {
		_, terminal, e := x.exchange(ctx, event)
		if e != nil {
			continue
		}
		if terminal != nil {
			if e = o.RecordDrain(ctx, *terminal, time.Now()); e != nil {
				return finished, e
			}
			finished++
		}
	}
	return finished, nil
}
