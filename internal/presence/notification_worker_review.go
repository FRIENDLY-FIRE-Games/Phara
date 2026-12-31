package presence

// Review-only authenticated worker request/receipt. Separate request/response
// directional credentials; no ordinary HTTP route, event allowlist, or key
// configuration. The trusted Messenger worker must derive current visibility
// and optional preference from actual authority, never caller supplied JSON.
import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"time"

	"phara/internal/platform"
)

const NotificationReserve = "reserve"
const NotificationConsume = "consume"

type NotificationWorkerKeys struct{ Request, Response []byte }

func (k NotificationWorkerKeys) valid() bool {
	return len(k.Request) == 32 && len(k.Response) == 32 && !hmac.Equal(k.Request, k.Response)
}

type NotificationWorkerRequest struct {
	ID                   string             `json:"id"`
	Operation            string             `json:"operation"`
	Intent               NotificationIntent `json:"intent"`
	WorkerLease          string             `json:"workerLease"`
	PermitID             string             `json:"permitId,omitempty"`
	Access               Decision           `json:"access"`
	ExistingNotification Decision           `json:"existingNotification"`
	IssuedAt             int64              `json:"issuedAtMs"`
	ExpiresAt            int64              `json:"expiresAtMs"`
}

func (q NotificationWorkerRequest) valid(now time.Time) bool {
	n := now.UnixMilli()
	return !now.IsZero() && platform.ValidID(q.ID) && q.Intent.valid() && platform.ValidID(q.WorkerLease) && ((q.Operation == NotificationReserve && q.PermitID == "") || (q.Operation == NotificationConsume && platform.ValidID(q.PermitID))) && q.Access <= Deny && q.ExistingNotification <= Deny && q.IssuedAt > 0 && q.IssuedAt <= n && q.ExpiresAt > n && q.ExpiresAt-q.IssuedAt <= NotificationPermitTTL.Milliseconds()
}
func workerMAC(key []byte, purpose string, body []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte("phara-presence-notification-worker-v1:" + purpose + "\x00"))
	m.Write(body)
	return m.Sum(nil)
}
func NotificationIntentDigest(i NotificationIntent) ([32]byte, bool) {
	if !i.valid() {
		return [32]byte{}, false
	}
	raw, e := json.Marshal(i)
	if e != nil {
		return [32]byte{}, false
	}
	return sha256.Sum256(append([]byte("phara-notification-intent-v1\x00"), raw...)), true
}

// Caller is a future trusted service, authenticated worker lease and rechecked
// exact recipient/visibility/preferences. Never expose signing to a client.
func SignNotificationWorkerRequest(k NotificationWorkerKeys, now time.Time, op string, i NotificationIntent, lease, permit string, access, existing Decision, leaseDeadline time.Time) (NotificationWorkerRequest, []byte, []byte, error) {
	deadline := now.Add(NotificationPermitTTL)
	if leaseDeadline.Before(deadline) {
		deadline = leaseDeadline
	}
	q := NotificationWorkerRequest{ID: platform.RandomID(), Operation: op, Intent: i, WorkerLease: lease, PermitID: permit, Access: access, ExistingNotification: existing, IssuedAt: now.UnixMilli(), ExpiresAt: deadline.UnixMilli()}
	if !k.valid() || !q.valid(now) {
		return NotificationWorkerRequest{}, nil, nil, ErrProjection
	}
	b, e := json.Marshal(q)
	if e != nil {
		return NotificationWorkerRequest{}, nil, nil, e
	}
	return q, b, workerMAC(k.Request, "request", b), nil
}
func VerifyNotificationWorkerRequest(k NotificationWorkerKeys, now time.Time, body, mac []byte) (NotificationWorkerRequest, error) {
	var q NotificationWorkerRequest
	if !k.valid() || len(body) == 0 || len(body) > 4096 || len(mac) != sha256.Size || !hmac.Equal(mac, workerMAC(k.Request, "request", body)) || !platform.DecodeStrictJSON(body, &q) || !q.valid(now) {
		return NotificationWorkerRequest{}, ErrProjection
	}
	return q, nil
}

type NotificationWorkerReceipt struct {
	RequestID     string             `json:"requestId"`
	RequestDigest string             `json:"requestDigest"`
	Operation     string             `json:"operation"`
	WorkerLease   string             `json:"workerLease"`
	Permit        NotificationPermit `json:"permit"`
}

// Positive receipt only after an actual owner transaction commits reserve or
// consume. A consumed receipt is not a delivery/ACK and is still bounded.
func SignNotificationWorkerReceipt(k NotificationWorkerKeys, now time.Time, q NotificationWorkerRequest, requestBody []byte, p NotificationPermit) ([]byte, []byte, error) {
	var exact NotificationWorkerRequest
	if !k.valid() || !q.valid(now) || !p.valid(now) || q.Intent != p.Intent || q.Operation == NotificationConsume && q.PermitID != p.ID || len(requestBody) == 0 || len(requestBody) > 4096 || !platform.DecodeStrictJSON(requestBody, &exact) || exact != q {
		return nil, nil, ErrProjection
	}
	r := NotificationWorkerReceipt{RequestID: q.ID, RequestDigest: digest(requestBody), Operation: q.Operation, WorkerLease: q.WorkerLease, Permit: p}
	b, e := json.Marshal(r)
	if e != nil {
		return nil, nil, e
	}
	return b, workerMAC(k.Response, "response", b), nil
}

// Receiver still must check current exact membership/message/lease, compare
// current revisions and consume one local writer claim before presentation.
func VerifyNotificationWorkerReceipt(k NotificationWorkerKeys, now time.Time, q NotificationWorkerRequest, requestBody, body, mac []byte) (NotificationWorkerReceipt, error) {
	var r NotificationWorkerReceipt
	var exact NotificationWorkerRequest
	if !k.valid() || !q.valid(now) || len(requestBody) == 0 || len(requestBody) > 4096 || !platform.DecodeStrictJSON(requestBody, &exact) || exact != q || len(body) == 0 || len(body) > 4096 || len(mac) != sha256.Size || !hmac.Equal(mac, workerMAC(k.Response, "response", body)) || !platform.DecodeStrictJSON(body, &r) || r.RequestID != q.ID || r.RequestDigest != digest(requestBody) || r.Operation != q.Operation || r.WorkerLease != q.WorkerLease || !r.Permit.valid(now) || r.Permit.Intent != q.Intent || q.Operation == NotificationConsume && r.Permit.ID != q.PermitID {
		return NotificationWorkerReceipt{}, ErrProjection
	}
	return r, nil
}
