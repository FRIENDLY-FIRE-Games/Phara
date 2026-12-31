package platform

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const MaxEventBytes = 16 << 10
const ReplayWindow = 5 * time.Minute

var ErrEvent = errors.New("platform event rejected")

type Event struct {
	EventID          string          `json:"eventId"`
	Version          int             `json:"version"`
	Source           string          `json:"source"`
	Audience         string          `json:"audience"`
	ServerScope      string          `json:"serverScope"`
	Type             string          `json:"type"`
	AggregateID      string          `json:"aggregateId"`
	AggregateVersion int64           `json:"aggregateVersion"`
	OccurredAt       time.Time       `json:"occurredAt"`
	Payload          json.RawMessage `json:"payload"`
}

type AccountPayload struct {
	AccountID int64 `json:"accountId"`
}
type SessionPayload struct {
	AccountID    int64  `json:"accountId"`
	SessionID    string `json:"sessionId"`
	SessionEpoch int64  `json:"sessionEpoch"`
}
type TeamPayload struct {
	TeamID int64 `json:"teamId"`
}
type EmojiPayload struct {
	EmojiID string `json:"emojiId"`
}

func uniqueJSON(raw []byte) bool {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var value func(int) bool
	value = func(depth int) bool {
		if depth > 16 {
			return false
		}
		token, err := dec.Token()
		if err != nil {
			return false
		}
		switch token {
		case json.Delim('{'):
			seen := map[string]bool{}
			for dec.More() {
				key, err := dec.Token()
				name, ok := key.(string)
				if err != nil || !ok || seen[name] {
					return false
				}
				seen[name] = true
				if !value(depth + 1) {
					return false
				}
			}
			end, err := dec.Token()
			return err == nil && end == json.Delim('}')
		case json.Delim('['):
			for dec.More() {
				if !value(depth + 1) {
					return false
				}
			}
			end, err := dec.Token()
			return err == nil && end == json.Delim(']')
		default:
			return true
		}
	}
	if !value(0) {
		return false
	}
	_, err := dec.Token()
	return err == io.EOF
}

// DecodeStrictJSON rejects unknown and duplicate fields, trailing values and excessive nesting.
func DecodeStrictJSON(raw []byte, target any) bool {
	if !uniqueJSON(raw) {
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(target) == nil && dec.Decode(new(any)) == io.EOF
}
func (e Event) Valid(scope string, now time.Time) bool {
	if !ValidID(e.EventID) || e.Version != 1 || e.Source != "identity" || e.Audience != "messenger" || !ValidID(scope) || e.ServerScope != scope || e.AggregateVersion < 1 || e.OccurredAt.IsZero() || e.OccurredAt.After(now.Add(ReplayWindow)) {
		return false
	}
	switch e.Type {
	case "identity.profile.updated", "identity.account.disabled":
		var p AccountPayload
		return DecodeStrictJSON(e.Payload, &p) && p.AccountID > 0 && e.AggregateID == "account:"+strconv.FormatInt(p.AccountID, 10)
	case "identity.session.revoked":
		var p SessionPayload
		return DecodeStrictJSON(e.Payload, &p) && p.AccountID > 0 && p.SessionEpoch > 0 && ValidID(p.SessionID) && e.AggregateID == "session:"+p.SessionID
	case "identity.team.updated":
		var p TeamPayload
		return DecodeStrictJSON(e.Payload, &p) && p.TeamID > 0 && e.AggregateID == "team:"+strconv.FormatInt(p.TeamID, 10)
	case "platform.emoji.updated":
		var p EmojiPayload
		return DecodeStrictJSON(e.Payload, &p) && len(p.EmojiID) == 22 && keyPattern.MatchString(p.EmojiID) && e.AggregateID == "emoji:"+p.EmojiID
	default:
		return false
	}
}

type WebhookKey struct {
	ID     string
	Secret []byte
}
type WebhookVerifier struct {
	Scope       string
	Keys        map[string][]byte
	KeyNotAfter map[string]time.Time
}
type VerifiedEvent struct {
	Event     Event
	Body      []byte
	KeyID     string
	Nonce     string
	Timestamp time.Time
}

const (
	HeaderKey       = "X-Phara-Webhook-Key"
	HeaderTime      = "X-Phara-Webhook-Timestamp"
	HeaderNonce     = "X-Phara-Webhook-Nonce"
	HeaderSignature = "X-Phara-Webhook-Signature"
)

func signWebhook(secret []byte, keyID, timestamp, nonce string, body []byte) []byte {
	h := hmac.New(sha256.New, secret)
	fmt.Fprintf(h, "phara-webhook-v1\n%s\n%s\n%s\n", keyID, timestamp, nonce)
	h.Write(body)
	return h.Sum(nil)
}
func (k WebhookKey) Sign(body []byte, now time.Time) (http.Header, error) {
	if !ValidKeyID(k.ID) || len(k.Secret) != 32 || len(body) == 0 || len(body) > MaxEventBytes {
		return nil, ErrEvent
	}
	timestamp := strconv.FormatInt(now.Unix(), 10)
	nonce := RandomID()
	h := make(http.Header)
	h.Set("Content-Type", "application/json")
	h.Set(HeaderKey, k.ID)
	h.Set(HeaderTime, timestamp)
	h.Set(HeaderNonce, nonce)
	h.Set(HeaderSignature, hex.EncodeToString(signWebhook(k.Secret, k.ID, timestamp, nonce, body)))
	return h, nil
}
func one(h http.Header, name string) string {
	values := h.Values(name)
	if len(values) != 1 {
		return ""
	}
	return values[0]
}

// Verify only the existing exact signed body boundary. Each typed protocol
// still must independently validate its envelope and allowed event types.
// Ordinary Verify remains unchanged in what it accepts.
type verifiedWebhookBody struct {
	KeyID, Nonce string
	Timestamp    time.Time
}

func (v WebhookVerifier) verifySignedBody(h http.Header, body []byte, now time.Time) (verifiedWebhookBody, error) {
	var verified verifiedWebhookBody
	if len(body) == 0 || len(body) > MaxEventBytes || one(h, "Content-Type") != "application/json" {
		return verified, ErrEvent
	}
	kid, stamp, nonce, sig := one(h, HeaderKey), one(h, HeaderTime), one(h, HeaderNonce), one(h, HeaderSignature)
	if !ValidKeyID(kid) || !ValidID(nonce) || len(stamp) > 20 || len(sig) != 64 || strings.ToLower(sig) != sig {
		return verified, ErrEvent
	}
	secret := v.Keys[kid]
	if until, limited := v.KeyNotAfter[kid]; limited && !now.Before(until) {
		return verified, ErrEvent
	}
	if len(secret) != 32 {
		return verified, ErrEvent
	}
	unix, err := strconv.ParseInt(stamp, 10, 64)
	if err != nil || strconv.FormatInt(unix, 10) != stamp {
		return verified, ErrEvent
	}
	t := time.Unix(unix, 0)
	if t.Before(now.Add(-ReplayWindow)) || t.After(now.Add(ReplayWindow)) {
		return verified, ErrEvent
	}
	signature, err := hex.DecodeString(sig)
	if err != nil || !hmac.Equal(signature, signWebhook(secret, kid, stamp, nonce, body)) {
		return verified, ErrEvent
	}
	return verifiedWebhookBody{KeyID: kid, Nonce: nonce, Timestamp: t}, nil
}

func (v WebhookVerifier) Verify(h http.Header, body []byte, now time.Time) (VerifiedEvent, error) {
	signed, err := v.verifySignedBody(h, body, now)
	if err != nil {
		return VerifiedEvent{}, err
	}
	var event Event
	if !DecodeStrictJSON(body, &event) || !event.Valid(v.Scope, now) {
		return VerifiedEvent{}, ErrEvent
	}
	return VerifiedEvent{Event: event, Body: append([]byte(nil), body...), KeyID: signed.KeyID, Nonce: signed.Nonce, Timestamp: signed.Timestamp}, nil
}
