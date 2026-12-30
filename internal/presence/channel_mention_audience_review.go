package presence

// Unregistered private Messenger-to-owner audience proof. Purpose-specific
// request authentication and dedicated Ed25519 response key. Never a browser
// list, general presence lookup, notification permit or ordinary public API.
import (
	"bytes"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"slices"
	"time"

	"phara/internal/platform"
)

const ChannelMentionAudienceTTL = 2 * time.Second

// Shared reason bits; future notification permit must import these rather than redefine.
const (
	MentionReasonAll int16 = 1 << iota
	MentionReasonHere
	MentionReasonPerson
)
const ChannelMentionAudienceMax = 1000
const ChannelMentionHereMax = 128
const ChannelMentionAudienceMaxBytes = 160 * 1024
const channelMentionAudienceDomain = "phara-channel-mention-audience-review-v1"
const channelMentionMaxID = 9007199254740991

type ChannelMentionAudienceMember struct{ Account, Membership int64 }
type ChannelMentionAudienceEntry struct {
	Account, Membership int64
	ActiveHuman         bool
	Status              string
}
type ChannelMentionAudienceBinding struct {
	Scope, Incarnation, Channel, Session, Challenge, ClientMessageID string
	ChannelVersion, Viewer, SessionEpoch                             int64
	Kinds                                                            int16
	Members                                                          []ChannelMentionAudienceMember
}
type ChannelMentionAudiencePayload struct {
	Domain, KeyID               string
	Scope, Incarnation, Channel string
	ChannelVersion, Viewer      int64
	Session                     string
	SessionEpoch                int64
	Challenge, ClientMessageID  string
	Kinds                       int16
	IssuedAtMs, ExpiresAtMs     int64
	Entries                     []ChannelMentionAudienceEntry
}
type ChannelMentionAudienceRequest struct {
	Binding                 ChannelMentionAudienceBinding
	TicketDigest            string
	IssuedAtMs, ExpiresAtMs int64
}
type ChannelMentionAudienceProof struct{ Body, Signature []byte }

func validChannelMentionAudienceBinding(b ChannelMentionAudienceBinding) bool {
	if !platform.ValidID(b.Scope) || !platform.ValidID(b.Incarnation) || !platform.ValidID(b.Channel) || !platform.ValidID(b.Session) || !platform.ValidID(b.Challenge) || !platform.ValidID(b.ClientMessageID) || b.ChannelVersion <= 0 || b.ChannelVersion > channelMentionMaxID || b.Viewer <= 0 || b.Viewer > channelMentionMaxID || b.SessionEpoch <= 0 || b.SessionEpoch > channelMentionMaxID || b.Kinds < 1 || b.Kinds > 3 || len(b.Members) == 0 || len(b.Members) > ChannelMentionAudienceMax || b.Kinds&MentionReasonHere != 0 && len(b.Members) > ChannelMentionHereMax {
		return false
	}
	var previous int64
	seen := map[int64]bool{}
	viewer := false
	for _, m := range b.Members {
		if m.Account <= previous || m.Account > channelMentionMaxID || m.Membership <= 0 || m.Membership > channelMentionMaxID || seen[m.Membership] {
			return false
		}
		previous = m.Account
		seen[m.Membership] = true
		viewer = viewer || m.Account == b.Viewer
	}
	return viewer
}
func (q ChannelMentionAudienceRequest) valid(now time.Time) bool {
	n := now.UnixMilli()
	return !now.IsZero() && validChannelMentionAudienceBinding(q.Binding) && len(q.TicketDigest) == 64 && q.IssuedAtMs > 0 && q.IssuedAtMs <= n && q.ExpiresAtMs > n && q.ExpiresAtMs-q.IssuedAtMs <= ChannelMentionAudienceTTL.Milliseconds()
}
func (q ChannelMentionAudienceRequest) Matches(cap platform.Capability) bool {
	b := q.Binding
	return cap.Has("messenger:access") && cap.ServerScope == b.Scope && cap.Subject == b.Viewer && cap.SessionID == b.Session && cap.SessionEpoch == b.SessionEpoch && q.ExpiresAtMs <= cap.ExpiresAt*1000
}
func audienceRequestMAC(key, body []byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(channelMentionAudienceDomain + ":request\x00"))
	h.Write(body)
	return h.Sum(nil)
}
func SignChannelMentionAudienceRequest(key []byte, now time.Time, cap platform.Capability, ticket string, b ChannelMentionAudienceBinding) (ChannelMentionAudienceRequest, []byte, []byte, error) {
	q := ChannelMentionAudienceRequest{Binding: b, TicketDigest: digest([]byte(ticket)), IssuedAtMs: now.UnixMilli(), ExpiresAtMs: now.Add(ChannelMentionAudienceTTL).UnixMilli()}
	if exp := cap.ExpiresAt * 1000; exp < q.ExpiresAtMs {
		q.ExpiresAtMs = exp
	}
	if len(key) != 32 || hmac.Equal(key, make([]byte, 32)) || len(ticket) == 0 || len(ticket) > 2048 || !q.valid(now) || !q.Matches(cap) {
		return ChannelMentionAudienceRequest{}, nil, nil, ErrProjection
	}
	raw, e := json.Marshal(q)
	if e != nil {
		return ChannelMentionAudienceRequest{}, nil, nil, e
	}
	return q, raw, audienceRequestMAC(key, raw), nil
}
func VerifyChannelMentionAudienceRequest(key []byte, now time.Time, ticket string, body, mac []byte) (ChannelMentionAudienceRequest, error) {
	var q ChannelMentionAudienceRequest
	if len(key) != 32 || hmac.Equal(key, make([]byte, 32)) || len(ticket) == 0 || len(ticket) > 2048 || len(body) == 0 || len(body) > ChannelMentionAudienceMaxBytes || len(mac) != sha256.Size || !hmac.Equal(mac, audienceRequestMAC(key, body)) || !platform.DecodeStrictJSON(body, &q) || !q.valid(now) || q.TicketDigest != digest([]byte(ticket)) {
		return ChannelMentionAudienceRequest{}, ErrProjection
	}
	canonical, e := json.Marshal(q)
	if e != nil || !bytes.Equal(body, canonical) {
		return ChannelMentionAudienceRequest{}, ErrProjection
	}
	return q, nil
}
func SameChannelMentionAudienceBinding(a, b ChannelMentionAudienceBinding) bool {
	return a.Scope == b.Scope && a.Incarnation == b.Incarnation && a.Channel == b.Channel && a.Session == b.Session && a.Challenge == b.Challenge && a.ClientMessageID == b.ClientMessageID && a.ChannelVersion == b.ChannelVersion && a.Viewer == b.Viewer && a.SessionEpoch == b.SessionEpoch && a.Kinds == b.Kinds && slices.Equal(a.Members, b.Members)
}
func SignChannelMentionAudienceProof(signer platform.Signer, now time.Time, q ChannelMentionAudienceRequest, entries []ChannelMentionAudienceEntry) (ChannelMentionAudienceProof, error) {
	b := q.Binding
	if !q.valid(now) || !platform.ValidKeyID(signer.KeyID) || len(signer.Key) != ed25519.PrivateKeySize || len(entries) != len(b.Members) {
		return ChannelMentionAudienceProof{}, ErrProjection
	}
	for n, e := range entries {
		m := b.Members[n]
		if e.Account != m.Account || e.Membership != m.Membership || e.Account == b.Viewer && !e.ActiveHuman {
			return ChannelMentionAudienceProof{}, ErrProjection
		}
		switch e.Status {
		case "online", "away", "dnd":
			if !e.ActiveHuman {
				return ChannelMentionAudienceProof{}, ErrProjection
			}
		case "offline":
		case "unknown":
			if e.ActiveHuman && b.Kinds&MentionReasonHere != 0 {
				return ChannelMentionAudienceProof{}, ErrProjection
			}
		default:
			return ChannelMentionAudienceProof{}, ErrProjection
		}
	}
	p := ChannelMentionAudiencePayload{Domain: channelMentionAudienceDomain, KeyID: signer.KeyID, Scope: b.Scope, Incarnation: b.Incarnation, Channel: b.Channel, ChannelVersion: b.ChannelVersion, Viewer: b.Viewer, Session: b.Session, SessionEpoch: b.SessionEpoch, Challenge: b.Challenge, ClientMessageID: b.ClientMessageID, Kinds: b.Kinds, IssuedAtMs: now.UnixMilli(), ExpiresAtMs: q.ExpiresAtMs, Entries: entries}
	raw, e := json.Marshal(p)
	if e != nil || len(raw) > ChannelMentionAudienceMaxBytes {
		return ChannelMentionAudienceProof{}, ErrProjection
	}
	return ChannelMentionAudienceProof{Body: raw, Signature: ed25519.Sign(signer.Key, raw)}, nil
}
