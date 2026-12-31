package presence

// Review-only effective app admit/ACK bound to the exact v2 owner socket proof
// and Messenger's actual durable receiver. No ordinary route registration.
import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"phara/internal/platform"
	"time"
)

const MentionAppAdmit = "admit"
const MentionAppAck = "ack"

type MentionCurrentAppBinding struct {
	Socket                                     MentionCurrentSocketRequest
	Proof, ProofMAC                            []byte
	ReceiverInstance, ReceiverLease, Challenge string
}
type MentionCurrentAppRequest struct {
	ID, Operation                string
	Binding                      MentionCurrentAppBinding
	Access, ExistingNotification Decision
	IssuedAt, ExpiresAt          int64
}
type MentionCurrentAppReceipt struct{ RequestDigest, BindingDigest, ID, Operation string }

func MentionCurrentAppBindingDigest(b MentionCurrentAppBinding) ([32]byte, error) {
	raw, e := json.Marshal(b)
	if e != nil {
		return [32]byte{}, e
	}
	return sha256.Sum256(raw), nil
}
func (q MentionCurrentAppRequest) valid(k NotificationWorkerKeys, now time.Time, ticket string) (MentionCurrentSocketProof, bool) {
	b := q.Binding
	n := now.UnixMilli()
	var empty MentionCurrentSocketProof
	if !platform.ValidID(q.ID) || (q.Operation != MentionAppAdmit && q.Operation != MentionAppAck) || !platform.ValidID(b.ReceiverInstance) || !platform.ValidID(b.ReceiverLease) || !platform.ValidID(b.Challenge) || q.Access != Allow || q.ExistingNotification != Allow || q.IssuedAt <= 0 || q.IssuedAt > n || q.ExpiresAt <= n || q.ExpiresAt > b.Socket.ExpiresAt || q.ExpiresAt-q.IssuedAt > NotificationPermitTTL.Milliseconds() || len(ticket) == 0 || len(ticket) > 2048 || b.Socket.TicketDigest != digest([]byte(ticket)) {
		return empty, false
	}
	raw, e := json.Marshal(b.Socket)
	if e != nil {
		return empty, false
	}
	p, e := VerifyMentionCurrentSocketProof(k, now, b.Socket, raw, b.Proof, b.ProofMAC)
	return p, e == nil
}
func SignMentionCurrentAppRequest(k NotificationWorkerKeys, now time.Time, ticket, op string, b MentionCurrentAppBinding, access, existing Decision, deadline time.Time) (MentionCurrentAppRequest, []byte, []byte, error) {
	q := MentionCurrentAppRequest{ID: platform.RandomID(), Operation: op, Binding: b, Access: access, ExistingNotification: existing, IssuedAt: now.UnixMilli(), ExpiresAt: deadline.UnixMilli()}
	if _, ok := q.valid(k, now, ticket); !ok {
		return MentionCurrentAppRequest{}, nil, nil, ErrProjection
	}
	raw, e := json.Marshal(q)
	if e != nil || len(raw) > 8192 {
		return MentionCurrentAppRequest{}, nil, nil, ErrProjection
	}
	return q, raw, workerMAC(k.Request, "app-current-v2-request", raw), nil
}
func VerifyMentionCurrentAppRequest(k NotificationWorkerKeys, now time.Time, ticket string, body, mac []byte) (MentionCurrentAppRequest, MentionCurrentSocketProof, error) {
	var q MentionCurrentAppRequest
	var p MentionCurrentSocketProof
	if !k.valid() || len(body) == 0 || len(body) > 8192 || len(mac) != sha256.Size || !hmac.Equal(mac, workerMAC(k.Request, "app-current-v2-request", body)) || !platform.DecodeStrictJSON(body, &q) {
		return q, p, ErrProjection
	}
	canonical, e := json.Marshal(q)
	if e != nil || !bytes.Equal(body, canonical) {
		return q, p, ErrProjection
	}
	p, ok := q.valid(k, now, ticket)
	if !ok {
		return q, p, ErrProjection
	}
	return q, p, nil
}
func SignMentionCurrentAppReceipt(k NotificationWorkerKeys, now time.Time, ticket string, q MentionCurrentAppRequest, request []byte) ([]byte, []byte, error) {
	canonical, e := json.Marshal(q)
	if e != nil || !bytes.Equal(request, canonical) {
		return nil, nil, ErrProjection
	}
	if _, ok := q.valid(k, now, ticket); !ok {
		return nil, nil, ErrProjection
	}
	binding, e := json.Marshal(q.Binding)
	if e != nil {
		return nil, nil, e
	}
	r := MentionCurrentAppReceipt{RequestDigest: digest(request), BindingDigest: digest(binding), ID: q.ID, Operation: q.Operation}
	raw, e := json.Marshal(r)
	if e != nil {
		return nil, nil, e
	}
	return raw, workerMAC(k.Response, "app-current-v2-response", raw), nil
}
func VerifyMentionCurrentAppReceipt(k NotificationWorkerKeys, now time.Time, ticket string, q MentionCurrentAppRequest, request, body, mac []byte) (MentionCurrentAppReceipt, error) {
	var r MentionCurrentAppReceipt
	canonical, e := json.Marshal(q)
	if e != nil || !bytes.Equal(request, canonical) || len(body) == 0 || len(body) > 4096 || len(mac) != sha256.Size || !hmac.Equal(mac, workerMAC(k.Response, "app-current-v2-response", body)) || !platform.DecodeStrictJSON(body, &r) {
		return r, ErrProjection
	}
	if _, ok := q.valid(k, now, ticket); !ok {
		return r, ErrProjection
	}
	binding, e := json.Marshal(q.Binding)
	if e != nil || r.ID != q.ID || r.Operation != q.Operation || r.RequestDigest != digest(request) || r.BindingDigest != digest(binding) {
		return r, ErrProjection
	}
	canonical, e = json.Marshal(r)
	if e != nil || !bytes.Equal(body, canonical) {
		return r, ErrProjection
	}
	return r, nil
}
