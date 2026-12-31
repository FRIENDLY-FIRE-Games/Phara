package platform

// REVIEW ONLY: separate unregistered quiet invalidation wire. It deliberately
// does not add an Event.Valid case, ordinary webhook route, outbox sender,
// runtime configuration, or migration. The existing HMAC body verifier is
// reused; the eventual deployment must provision distinct directional keys
// (never reuse the ordinary identity webhook or reverse-receipt key).
import (
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"time"
)

type QuietFenceKind string

const (
	QuietFenceGlobal    QuietFenceKind = "global"
	QuietFenceRecipient QuietFenceKind = "recipient"
)
const QuietFenceMaxReceivers = 320

type QuietFenceEvent struct {
	EventID     string         `json:"eventId"`
	Version     int            `json:"version"`
	Source      string         `json:"source"`
	Audience    string         `json:"audience"`
	ServerScope string         `json:"serverScope"`
	Incarnation string         `json:"incarnation"`
	Kind        QuietFenceKind `json:"kind"`
	RecipientID int64          `json:"recipientId,omitempty"`
	Generation  int64          `json:"generation"`
	OccurredAt  time.Time      `json:"occurredAt"`
}

func (e QuietFenceEvent) Valid(scope, incarnation string, now time.Time) bool {
	return ValidID(e.EventID) && e.Version == 1 && e.Source == "identity-owner" && e.Audience == "messenger" && ValidID(scope) && e.ServerScope == scope && ValidID(incarnation) && e.Incarnation == incarnation && e.Generation > 0 && !e.OccurredAt.IsZero() && !e.OccurredAt.After(now.Add(ReplayWindow)) && quietTargetValid(e.Kind, e.RecipientID)
}
func quietTargetValid(kind QuietFenceKind, recipient int64) bool {
	return kind == QuietFenceGlobal && recipient == 0 || kind == QuietFenceRecipient && recipient > 0
}
func quietExactKeys(body []byte, recipient bool, keys ...string) bool {
	var object map[string]json.RawMessage
	if !DecodeStrictJSON(body, &object) {
		return false
	}
	if recipient {
		keys = append(keys, "recipientId")
	}
	if len(object) != len(keys) {
		return false
	}
	for _, key := range keys {
		if _, ok := object[key]; !ok {
			return false
		}
	}
	return true
}

type QuietFenceReceiptStatus string

const (
	QuietFenceInbox        QuietFenceReceiptStatus = "inbox"
	QuietFenceAcknowledged QuietFenceReceiptStatus = "acked"
	QuietFenceUnconfirmed  QuietFenceReceiptStatus = "unconfirmed"
	QuietFenceSuperseded   QuietFenceReceiptStatus = "superseded"
)

// Durable inbox acceptance is not client drain. Only an independently
// returned, authenticated exact terminal receipt may describe drain outcome.
type QuietFenceReceipt struct {
	EventID      string                  `json:"eventId"`
	Version      int                     `json:"version"`
	Source       string                  `json:"source"`
	Audience     string                  `json:"audience"`
	ServerScope  string                  `json:"serverScope"`
	Incarnation  string                  `json:"incarnation"`
	Kind         QuietFenceKind          `json:"kind"`
	RecipientID  int64                   `json:"recipientId,omitempty"`
	Generation   int64                   `json:"generation"`
	Status       QuietFenceReceiptStatus `json:"status"`
	Required     int                     `json:"required"`
	Acknowledged int                     `json:"acknowledged"`
	IssuedAt     time.Time               `json:"issuedAt"`
}

func (r QuietFenceReceipt) Valid(scope, incarnation string, now time.Time) bool {
	if !ValidID(r.EventID) || r.Version != 1 || r.Source != "messenger" || r.Audience != "identity-owner" || !ValidID(scope) || r.ServerScope != scope || !ValidID(incarnation) || r.Incarnation != incarnation || r.Generation <= 0 || !quietTargetValid(r.Kind, r.RecipientID) || r.IssuedAt.IsZero() || r.IssuedAt.After(now.Add(ReplayWindow)) || r.Required < 0 || r.Required > QuietFenceMaxReceivers || r.Acknowledged < 0 || r.Acknowledged > r.Required {
		return false
	}
	switch r.Status {
	case QuietFenceInbox:
		return r.Required == 0 && r.Acknowledged == 0
	case QuietFenceAcknowledged:
		return r.Required > 0 && r.Acknowledged == r.Required
	case QuietFenceUnconfirmed, QuietFenceSuperseded:
		return true
	default:
		return false
	}
}
func (r QuietFenceReceipt) Matches(e QuietFenceEvent) bool {
	return r.EventID == e.EventID && r.ServerScope == e.ServerScope && r.Incarnation == e.Incarnation && r.Kind == e.Kind && r.RecipientID == e.RecipientID && r.Generation == e.Generation
}

// Authenticated envelopes can only be constructed by this package's exact
// verifier. Cross-package storage receives immutable copies, not raw tokens.
type VerifiedQuietFence struct {
	event        QuietFenceEvent
	bodyHash     [32]byte
	keyID, nonce string
	timestamp    time.Time
}
type VerifiedQuietReceipt struct {
	receipt      QuietFenceReceipt
	bodyHash     [32]byte
	keyID, nonce string
	timestamp    time.Time
}

func (v VerifiedQuietFence) Event() QuietFenceEvent { return v.event }
func (v VerifiedQuietFence) Proof() ([32]byte, string, string, time.Time) {
	return v.bodyHash, v.keyID, v.nonce, v.timestamp
}
func (v VerifiedQuietReceipt) Receipt() QuietFenceReceipt { return v.receipt }
func (v VerifiedQuietReceipt) Proof() ([32]byte, string, string, time.Time) {
	return v.bodyHash, v.keyID, v.nonce, v.timestamp
}

// These separate verifier entry points are never called by the normal
// platform receiver. A new incarnation is NOT learned from a webhook.
func (v WebhookVerifier) VerifyQuietFence(h http.Header, body []byte, now time.Time, incarnation string) (VerifiedQuietFence, error) {
	signed, e := v.verifySignedBody(h, body, now)
	if e != nil {
		return VerifiedQuietFence{}, e
	}
	var event QuietFenceEvent
	if !DecodeStrictJSON(body, &event) || !event.Valid(v.Scope, incarnation, now) || !quietExactKeys(body, event.Kind == QuietFenceRecipient, "eventId", "version", "source", "audience", "serverScope", "incarnation", "kind", "generation", "occurredAt") {
		return VerifiedQuietFence{}, ErrEvent
	}
	return VerifiedQuietFence{event, sha256.Sum256(body), signed.KeyID, signed.Nonce, signed.Timestamp}, nil
}
func (v WebhookVerifier) VerifyQuietReceipt(h http.Header, body []byte, now time.Time, incarnation string) (VerifiedQuietReceipt, error) {
	signed, e := v.verifySignedBody(h, body, now)
	if e != nil {
		return VerifiedQuietReceipt{}, e
	}
	var receipt QuietFenceReceipt
	if !DecodeStrictJSON(body, &receipt) || !receipt.Valid(v.Scope, incarnation, now) || !quietExactKeys(body, receipt.Kind == QuietFenceRecipient, "eventId", "version", "source", "audience", "serverScope", "incarnation", "kind", "generation", "status", "required", "acknowledged", "issuedAt") {
		return VerifiedQuietReceipt{}, ErrEvent
	}
	return VerifiedQuietReceipt{receipt, sha256.Sum256(body), signed.KeyID, signed.Nonce, signed.Timestamp}, nil
}
func (k WebhookKey) SignQuietFence(e QuietFenceEvent, scope, incarnation string, now time.Time) ([]byte, http.Header, error) {
	if !e.Valid(scope, incarnation, now) {
		return nil, nil, ErrEvent
	}
	body, err := json.Marshal(e)
	if err != nil {
		return nil, nil, ErrEvent
	}
	h, err := k.Sign(body, now)
	return body, h, err
}
func (k WebhookKey) SignQuietReceipt(r QuietFenceReceipt, scope, incarnation string, now time.Time) ([]byte, http.Header, error) {
	if !r.Valid(scope, incarnation, now) {
		return nil, nil, ErrEvent
	}
	body, err := json.Marshal(r)
	if err != nil {
		return nil, nil, ErrEvent
	}
	h, err := k.Sign(body, now)
	return body, h, err
}
