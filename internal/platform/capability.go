package platform

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"time"
)

const TicketLifetime = 60 * time.Second

var (
	ErrUnauthorized = errors.New("platform authorization rejected")
	idPattern       = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")
	keyPattern      = regexp.MustCompile("^[A-Za-z0-9_-]{1,48}$")
)

func ValidID(value string) bool {
	return idPattern.MatchString(value) && value != "00000000-0000-0000-0000-000000000000"
}
func ValidKeyID(value string) bool { return keyPattern.MatchString(value) }
func RandomID() string {
	var p [16]byte
	if _, err := io.ReadFull(rand.Reader, p[:]); err != nil {
		panic("secure random unavailable")
	}
	p[6] = (p[6] & 0x0f) | 0x40
	p[8] = (p[8] & 0x3f) | 0x80
	const hex = "0123456789abcdef"
	out := make([]byte, 0, 36)
	for i, b := range p {
		if i == 4 || i == 6 || i == 8 || i == 10 {
			out = append(out, '-')
		}
		out = append(out, hex[b>>4], hex[b&15])
	}
	return string(out)
}

type Capability struct {
	Version      int      `json:"version"`
	KeyID        string   `json:"keyId"`
	Issuer       string   `json:"issuer"`
	Audience     string   `json:"audience"`
	ServerScope  string   `json:"serverScope"`
	Subject      int64    `json:"subject"`
	SessionID    string   `json:"sessionId"`
	SessionEpoch int64    `json:"sessionEpoch"`
	IssuedAt     int64    `json:"issuedAt"`
	ExpiresAt    int64    `json:"expiresAt"`
	Permissions  []string `json:"permissions"`
}

func (c Capability) Has(permission string) bool {
	for _, p := range c.Permissions {
		if p == permission {
			return true
		}
	}
	return false
}
func (c Capability) valid(now time.Time, scope, audience string) bool {
	if c.Version != 1 || !ValidKeyID(c.KeyID) || c.Issuer != "identity" || c.Audience != audience || !ValidID(scope) || c.ServerScope != scope || c.Subject <= 0 || !ValidID(c.SessionID) || c.SessionEpoch < 1 || c.IssuedAt <= 0 || c.ExpiresAt <= c.IssuedAt || c.ExpiresAt-c.IssuedAt > int64(TicketLifetime/time.Second) || c.IssuedAt > now.Unix()+5 || c.ExpiresAt <= now.Unix() {
		return false
	}
	if audience != "messenger" || !c.Has("messenger:access") || len(c.Permissions) > 2 {
		return false
	}
	seen := map[string]bool{}
	for _, p := range c.Permissions {
		if seen[p] || p != "messenger:access" && p != "platform:admin" {
			return false
		}
		seen[p] = true
	}
	return true
}

type Signer struct {
	KeyID string
	Key   ed25519.PrivateKey
}

func (s Signer) Issue(c Capability, now time.Time, scope string, sessionExpires time.Time) (string, error) {
	if !ValidKeyID(s.KeyID) || len(s.Key) != ed25519.PrivateKeySize {
		return "", ErrUnauthorized
	}
	expires := now.Add(TicketLifetime)
	if sessionExpires.Before(expires) {
		expires = sessionExpires
	}
	c.Version = 1
	c.KeyID = s.KeyID
	c.Issuer = "identity"
	c.Audience = "messenger"
	c.ServerScope = scope
	c.IssuedAt = now.Unix()
	c.ExpiresAt = expires.Unix()
	if !c.valid(now, scope, "messenger") {
		return "", ErrUnauthorized
	}
	body, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	encoded := "v1." + base64.RawURLEncoding.EncodeToString(body)
	signature := ed25519.Sign(s.Key, []byte(encoded))
	return encoded + "." + base64.RawURLEncoding.EncodeToString(signature), nil
}

type Verifier struct {
	Scope       string
	Audience    string
	Keys        map[string]ed25519.PublicKey
	KeyNotAfter map[string]time.Time
}

func (v Verifier) Verify(ticket string, now time.Time) (Capability, error) {
	var c Capability
	if len(ticket) > 2048 {
		return c, ErrUnauthorized
	}
	parts := strings.Split(ticket, ".")
	if len(parts) != 3 || parts[0] != "v1" {
		return c, ErrUnauthorized
	}
	body, err := base64.RawURLEncoding.Strict().DecodeString(parts[1])
	if err != nil {
		return c, ErrUnauthorized
	}
	signature, err := base64.RawURLEncoding.Strict().DecodeString(parts[2])
	if err != nil || len(signature) != ed25519.SignatureSize {
		return c, ErrUnauthorized
	}
	if !DecodeStrictJSON(body, &c) {
		return Capability{}, ErrUnauthorized
	}
	key := v.Keys[c.KeyID]
	if until, limited := v.KeyNotAfter[c.KeyID]; limited && !now.Before(until) {
		return Capability{}, ErrUnauthorized
	}
	if len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, []byte(parts[0]+"."+parts[1]), signature) || !c.valid(now, v.Scope, v.Audience) {
		return Capability{}, ErrUnauthorized
	}
	return c, nil
}

func DecodeServiceSecret(value string) ([]byte, error) {
	raw, err := base64.StdEncoding.Strict().DecodeString(value)
	if err != nil || len(raw) != 32 {
		return nil, errors.New("platform service key must be 32 bytes encoded as base64")
	}
	return raw, nil
}
