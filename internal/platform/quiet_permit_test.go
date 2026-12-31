package platform

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"
)

func TestQuietPermitDirectionalStrictRecipientBinding(t *testing.T) {
	now := time.Now().UTC()
	scope, inc := RandomID(), RandomID()
	a := WebhookKey{ID: "permit-in", Secret: bytes.Repeat([]byte{1}, 32)}
	b := WebhookKey{ID: "permit-out", Secret: bytes.Repeat([]byte{2}, 32)}
	in := WebhookVerifier{Scope: scope, Keys: map[string][]byte{a.ID: a.Secret}}
	out := WebhookVerifier{Scope: scope, Keys: map[string][]byte{b.ID: b.Secret}}
	q := QuietPermitRequest{Version: 1, Source: "messenger", Audience: "identity-owner", Scope: scope, Incarnation: inc, RequestID: RandomID(), Operation: QuietPermitConsume, QuietPermitTarget: QuietPermitTarget{RecipientID: 31, SessionID: RandomID(), SessionEpoch: 2}, QuietPermitDispatch: QuietPermitDispatch{DispatchID: RandomID(), ConnectionID: RandomID(), InstanceID: RandomID(), LeaseID: RandomID(), GlobalGeneration: 8, OwnGeneration: 0}, RecipientTicket: "synthetic-ticket-not-authority", IssuedAt: now}
	raw, h, e := a.SignQuietPermitRequest(q, now)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = in.Verify(h, raw, now); e == nil {
		t.Fatal("ordinary webhook accepted permit")
	}
	if _, e = out.VerifyQuietPermitRequest(h, raw, now, inc); e == nil {
		t.Fatal("wrong direction accepted")
	}
	if v, e := in.VerifyQuietPermitRequest(h, raw, now, inc); e != nil || v.Request() != q {
		t.Fatal("valid request rejected", e)
	}
	r := QuietPermitReceipt{Version: 1, Source: "identity-owner", Audience: "messenger", Scope: scope, Incarnation: inc, RequestID: q.RequestID, Operation: q.Operation, QuietPermitTarget: q.QuietPermitTarget, QuietPermitDispatch: q.QuietPermitDispatch, ObservedAt: now}
	rr, rh, e := b.SignQuietPermitReceipt(r, q, now)
	if e != nil {
		t.Fatal(e)
	}
	if v, e := out.VerifyQuietPermitReceipt(rh, rr, now, q); e != nil || v.Receipt() != r {
		t.Fatal("valid receipt rejected", e)
	}
	if _, e = out.VerifyQuietPermitReceipt(rh, rr, now.Add(time.Second), q); e == nil {
		t.Fatal("stale receipt accepted")
	}
	for _, mutate := range []func(*QuietPermitRequest){func(x *QuietPermitRequest) { x.RequestID = RandomID() }, func(x *QuietPermitRequest) { x.RecipientID++ }, func(x *QuietPermitRequest) { x.SessionEpoch++ }, func(x *QuietPermitRequest) { x.ConnectionID = RandomID() }, func(x *QuietPermitRequest) { x.LeaseID = RandomID() }, func(x *QuietPermitRequest) { x.GlobalGeneration++ }, func(x *QuietPermitRequest) { x.DispatchID = RandomID() }, func(x *QuietPermitRequest) { x.Incarnation = RandomID() }} {
		bad := q
		mutate(&bad)
		if _, e = out.VerifyQuietPermitReceipt(rh, rr, now, bad); e == nil {
			t.Fatal("foreign receipt accepted")
		}
	}
	var obj map[string]any
	if json.Unmarshal(rr, &obj) != nil {
		t.Fatal("receipt decode")
	}
	obj["schedule"] = "private"
	leak, _ := json.Marshal(obj)
	lh, _ := b.Sign(leak, now)
	if _, e = out.VerifyQuietPermitReceipt(lh, leak, now, q); e == nil {
		t.Fatal("schedule extension accepted")
	}
	// Snapshot is generation-only, not a consumed permit or an unchecked target.
	sq := q
	sq.RequestID = RandomID()
	sq.Operation = QuietPermitSnapshot
	sq.QuietPermitDispatch = QuietPermitDispatch{}
	sr := r
	sr.RequestID = sq.RequestID
	sr.Operation = QuietPermitSnapshot
	sr.QuietPermitDispatch = QuietPermitDispatch{GlobalGeneration: 8, OwnGeneration: 1}
	srRaw, srH, e := b.SignQuietPermitReceipt(sr, sq, now)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = out.VerifyQuietPermitReceipt(srH, srRaw, now, q); e == nil {
		t.Fatal("snapshot masqueraded as consume")
	}
}
