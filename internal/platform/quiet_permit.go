package platform

// REVIEW ONLY: separate directional signed owner-permit protocol. Not a
// normal Event.Valid, gateway, service route or configured production key.
import (
	"encoding/json"
	"net/http"
	"time"
)

type QuietPermitOperation string

const (
	QuietPermitSnapshot   QuietPermitOperation = "snapshot"
	QuietPermitReserve    QuietPermitOperation = "reserve"
	QuietPermitConsume    QuietPermitOperation = "consume"
	quietPermitRequestTTL                      = 2 * time.Second
	quietPermitReceiptTTL                      = time.Second
)

type QuietPermitTarget struct {
	RecipientID  int64  `json:"recipientId"`
	SessionID    string `json:"sessionId"`
	SessionEpoch int64  `json:"sessionEpoch"`
}

func (t QuietPermitTarget) valid() bool {
	return t.RecipientID > 0 && ValidID(t.SessionID) && t.SessionEpoch > 0
}

type QuietPermitDispatch struct {
	DispatchID       string `json:"dispatchId,omitempty"`
	ConnectionID     string `json:"connectionId,omitempty"`
	InstanceID       string `json:"instanceId,omitempty"`
	LeaseID          string `json:"leaseId,omitempty"`
	GlobalGeneration int64  `json:"globalGeneration"`
	OwnGeneration    int64  `json:"ownGeneration"`
}

func (d QuietPermitDispatch) idsValid() bool {
	return ValidID(d.DispatchID) && ValidID(d.ConnectionID) && ValidID(d.InstanceID) && ValidID(d.LeaseID)
}
func (d QuietPermitDispatch) generationValid() bool {
	return d.GlobalGeneration > 0 && d.OwnGeneration >= 0
}
func (d QuietPermitDispatch) emptyIDs() bool {
	return d.DispatchID == "" && d.ConnectionID == "" && d.InstanceID == "" && d.LeaseID == ""
}

type QuietPermitRequest struct {
	Version     int                  `json:"version"`
	Source      string               `json:"source"`
	Audience    string               `json:"audience"`
	Scope       string               `json:"scope"`
	Incarnation string               `json:"incarnation"`
	RequestID   string               `json:"requestId"`
	Operation   QuietPermitOperation `json:"operation"`
	QuietPermitTarget
	QuietPermitDispatch
	RecipientTicket string    `json:"recipientTicket"`
	IssuedAt        time.Time `json:"issuedAt"`
}

func (q QuietPermitRequest) Valid(scope, incarnation string, now time.Time) bool {
	if q.Version != 1 || q.Source != "messenger" || q.Audience != "identity-owner" || !ValidID(scope) || q.Scope != scope || !ValidID(incarnation) || q.Incarnation != incarnation || !ValidID(q.RequestID) || !q.QuietPermitTarget.valid() || len(q.RecipientTicket) < 1 || len(q.RecipientTicket) > 2048 || q.IssuedAt.IsZero() || q.IssuedAt.After(now) || now.Sub(q.IssuedAt) >= quietPermitRequestTTL {
		return false
	}
	switch q.Operation {
	case QuietPermitSnapshot:
		return q.QuietPermitDispatch == (QuietPermitDispatch{})
	case QuietPermitReserve, QuietPermitConsume:
		return q.idsValid() && q.generationValid()
	default:
		return false
	}
}

type QuietPermitReceipt struct {
	Version     int                  `json:"version"`
	Source      string               `json:"source"`
	Audience    string               `json:"audience"`
	Scope       string               `json:"scope"`
	Incarnation string               `json:"incarnation"`
	RequestID   string               `json:"requestId"`
	Operation   QuietPermitOperation `json:"operation"`
	QuietPermitTarget
	QuietPermitDispatch
	AuthorityRevision int64     `json:"authorityRevision"`
	ObservedAt        time.Time `json:"observedAt"`
}

func (r QuietPermitReceipt) Deadline() time.Time { return r.ObservedAt.Add(quietPermitReceiptTTL) }
func (r QuietPermitReceipt) Valid(scope, incarnation string, now time.Time) bool {
	if r.Version != 1 || r.Source != "identity-owner" || r.Audience != "messenger" || !ValidID(scope) || r.Scope != scope || !ValidID(incarnation) || r.Incarnation != incarnation || !ValidID(r.RequestID) || !r.QuietPermitTarget.valid() || !r.generationValid() || r.AuthorityRevision < 0 || r.ObservedAt.IsZero() || r.ObservedAt.After(now) || now.Sub(r.ObservedAt) >= quietPermitReceiptTTL {
		return false
	}
	switch r.Operation {
	case QuietPermitSnapshot:
		return r.emptyIDs()
	case QuietPermitReserve, QuietPermitConsume:
		return r.idsValid()
	default:
		return false
	}
}
func (r QuietPermitReceipt) Matches(q QuietPermitRequest) bool {
	if r.Scope != q.Scope || r.Incarnation != q.Incarnation || r.RequestID != q.RequestID || r.Operation != q.Operation || r.QuietPermitTarget != q.QuietPermitTarget || r.ObservedAt.Before(q.IssuedAt) || r.ObservedAt.Sub(q.IssuedAt) >= quietPermitRequestTTL {
		return false
	}
	if q.Operation == QuietPermitSnapshot {
		return r.emptyIDs()
	}
	return r.QuietPermitDispatch == q.QuietPermitDispatch
}
func quietPermitExact(raw []byte, operation QuietPermitOperation, tail string) bool {
	var object map[string]json.RawMessage
	if !DecodeStrictJSON(raw, &object) {
		return false
	}
	keys := []string{"version", "source", "audience", "scope", "incarnation", "requestId", "operation", "recipientId", "sessionId", "sessionEpoch", "globalGeneration", "ownGeneration", tail}
	if tail == "observedAt" {
		keys = append(keys, "authorityRevision")
	}
	if tail == "issuedAt" {
		keys = append(keys, "recipientTicket")
	}
	if operation != QuietPermitSnapshot {
		keys = append(keys, "dispatchId", "connectionId", "instanceId", "leaseId")
	}
	if len(object) != len(keys) {
		return false
	}
	for _, key := range keys {
		v, ok := object[key]
		if !ok || string(v) == "null" {
			return false
		}
	}
	return true
}

type VerifiedQuietPermitRequest struct{ request QuietPermitRequest }

func (v VerifiedQuietPermitRequest) Request() QuietPermitRequest { return v.request }

type VerifiedQuietPermitReceipt struct{ receipt QuietPermitReceipt }

func (v VerifiedQuietPermitReceipt) Receipt() QuietPermitReceipt { return v.receipt }
func (v WebhookVerifier) VerifyQuietPermitRequest(h http.Header, raw []byte, now time.Time, incarnation string) (VerifiedQuietPermitRequest, error) {
	if _, e := v.verifySignedBody(h, raw, now); e != nil {
		return VerifiedQuietPermitRequest{}, e
	}
	var q QuietPermitRequest
	if !DecodeStrictJSON(raw, &q) || !q.Valid(v.Scope, incarnation, now) || !quietPermitExact(raw, q.Operation, "issuedAt") {
		return VerifiedQuietPermitRequest{}, ErrEvent
	}
	return VerifiedQuietPermitRequest{q}, nil
}
func (v WebhookVerifier) VerifyQuietPermitReceipt(h http.Header, raw []byte, now time.Time, q QuietPermitRequest) (VerifiedQuietPermitReceipt, error) {
	if _, e := v.verifySignedBody(h, raw, now); e != nil {
		return VerifiedQuietPermitReceipt{}, e
	}
	var r QuietPermitReceipt
	if !DecodeStrictJSON(raw, &r) || !r.Valid(v.Scope, q.Incarnation, now) || !r.Matches(q) || !quietPermitExact(raw, r.Operation, "observedAt") {
		return VerifiedQuietPermitReceipt{}, ErrEvent
	}
	return VerifiedQuietPermitReceipt{r}, nil
}
func (k WebhookKey) SignQuietPermitRequest(q QuietPermitRequest, now time.Time) ([]byte, http.Header, error) {
	if !q.Valid(q.Scope, q.Incarnation, now) {
		return nil, nil, ErrEvent
	}
	raw, e := json.Marshal(q)
	if e != nil {
		return nil, nil, ErrEvent
	}
	h, e := k.Sign(raw, now)
	return raw, h, e
}
func (k WebhookKey) SignQuietPermitReceipt(r QuietPermitReceipt, q QuietPermitRequest, now time.Time) ([]byte, http.Header, error) {
	if !r.Valid(q.Scope, q.Incarnation, now) || !r.Matches(q) {
		return nil, nil, ErrEvent
	}
	raw, e := json.Marshal(r)
	if e != nil {
		return nil, nil, ErrEvent
	}
	h, e := k.Sign(raw, now)
	return raw, h, e
}
