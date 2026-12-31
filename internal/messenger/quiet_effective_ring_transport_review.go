package messenger

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"phara/internal/platform"
	"phara/internal/quietdelivery"
	"time"
)

// Current identity-owner permit transport, distinct from message worker and
// fence fanout. It never uses public origin, browser bearer or fixture keys.
func (o *mentionOwnerTransportReview) ringPermit(ctx context.Context, ticket string, cap platform.Capability, op platform.QuietPermitOperation, dispatch platform.QuietPermitDispatch) (platform.VerifiedQuietPermitReceipt, error) {
	var none platform.VerifiedQuietPermitReceipt
	if o == nil || o.client == nil || o.endpoints[mentionOwnerRingPath] == "" || cap.ServerScope != o.config.Scope || !cap.Has("messenger:access") {
		return none, quietdelivery.ErrFence
	}
	now := time.Now()
	current, e := o.config.TicketVerifier.Verify(ticket, now)
	if e != nil || current.Subject != cap.Subject || current.SessionID != cap.SessionID || current.SessionEpoch != cap.SessionEpoch || current.ServerScope != cap.ServerScope || current.ExpiresAt != cap.ExpiresAt {
		return none, quietdelivery.ErrFence
	}
	q := platform.QuietPermitRequest{Version: 1, Source: "messenger", Audience: "identity-owner", Scope: o.config.Scope, Incarnation: o.config.Incarnation, RequestID: platform.RandomID(), Operation: op, QuietPermitTarget: platform.QuietPermitTarget{RecipientID: cap.Subject, SessionID: cap.SessionID, SessionEpoch: cap.SessionEpoch}, QuietPermitDispatch: dispatch, RecipientTicket: ticket, IssuedAt: now}
	raw, h, e := o.config.RingRequest.SignQuietPermitRequest(q, now)
	if e != nil {
		return none, e
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, o.endpoints[mentionOwnerRingPath], bytes.NewReader(raw))
	if e != nil {
		return none, e
	}
	req.Header = h
	r, e := o.client.Do(req)
	if e != nil {
		return none, quietdelivery.ErrFence
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK || r.Header.Get("Cache-Control") != "no-store" {
		return none, quietdelivery.ErrFence
	}
	data, e := io.ReadAll(io.LimitReader(r.Body, platform.MaxEventBytes+1))
	if e != nil || len(data) > platform.MaxEventBytes {
		return none, quietdelivery.ErrFence
	}
	verifier := platform.WebhookVerifier{Scope: o.config.Scope, Keys: map[string][]byte{o.config.RingReceipt.ID: o.config.RingReceipt.Secret}}
	return verifier.VerifyQuietPermitReceipt(r.Header, data, time.Now(), q)
}
func (o *mentionOwnerTransportReview) SnapshotReceipt(ctx context.Context, ticket string, cap platform.Capability) (platform.VerifiedQuietPermitReceipt, error) {
	return o.ringPermit(ctx, ticket, cap, platform.QuietPermitSnapshot, platform.QuietPermitDispatch{})
}
func (o *mentionOwnerTransportReview) Snapshot(ctx context.Context, ticket string, cap platform.Capability) (quietdelivery.OwnerFenceSnapshot, error) {
	v, e := o.SnapshotReceipt(ctx, ticket, cap)
	if e != nil {
		return quietdelivery.OwnerFenceSnapshot{}, e
	}
	r := v.Receipt()
	return quietdelivery.OwnerFenceSnapshot{Context: quietdelivery.FenceContext{Scope: o.config.Scope, Incarnation: o.config.Incarnation}, RecipientID: r.RecipientID, SessionID: r.SessionID, SessionEpoch: r.SessionEpoch, Versions: quietdelivery.FenceVersions{Global: r.GlobalGeneration, Own: r.OwnGeneration}, ObservedAt: r.ObservedAt}, nil
}
func (o *mentionOwnerTransportReview) Reserve(ctx context.Context, ticket string, cap platform.Capability, b quietdelivery.ReceiverLease, dispatch string) (platform.VerifiedQuietPermitReceipt, error) {
	return o.ringPermit(ctx, ticket, cap, platform.QuietPermitReserve, quietdelivery.RingPermitDispatch(b, dispatch))
}
func (o *mentionOwnerTransportReview) Consume(ctx context.Context, ticket string, cap platform.Capability, b quietdelivery.ReceiverLease, dispatch string) (platform.VerifiedQuietPermitReceipt, error) {
	return o.ringPermit(ctx, ticket, cap, platform.QuietPermitConsume, quietdelivery.RingPermitDispatch(b, dispatch))
}
