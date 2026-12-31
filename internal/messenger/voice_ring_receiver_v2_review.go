package messenger

// Review-only prospective v2 negotiation. No ordinary caller, registration,
// listener, key/config loader or startup activation. The authenticated owner
// proof must eventually come from a separate verified private transport, not
// the browser, and be independently issued against actual current device lease.
import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"phara/internal/platform"
)

const ringReceiverV2TTL = 2 * time.Second
const ringReceiverV2ProofDomain = "phara-prospective-ring-receiver-v2\x00"

type ringReceiverV2Frame struct {
	Type       string `json:"type"`
	Connection string `json:"connection"`
	Challenge  string `json:"challenge"`
	ExpiresAt  int64  `json:"expiresAt"`
}
type ringReceiverV2Echo struct {
	Type       string `json:"type"`
	Connection string `json:"connection"`
	Challenge  string `json:"challenge"`
}

// Only the private owner may issue this proof after checking the actual
// authenticated opaque device lease; a client-supplied clientId is not this.
// This is connection readiness, NOT recipient policy, delivery or app ACK.
type ringReceiverV2OwnerProof struct {
	Scope, Incarnation, DeliveryEpoch, Connection, Challenge string
	Recipient                                                int64
	SessionID                                                string
	SessionEpoch                                             int64
	TicketDigest                                             string
	DeviceLease                                              string
	ObservedAt, ExpiresAt                                    int64 // Unix milliseconds; independent 2s proof
}

type ringReceiverV2Challenge struct {
	frame                     ringReceiverV2Frame
	started, deadline, echoed time.Time
	consumed, sealed          bool
}

func newRingReceiverV2Challenge(now time.Time) ringReceiverV2Challenge {
	if now.IsZero() {
		return ringReceiverV2Challenge{}
	}
	end := now.Add(ringReceiverV2TTL)
	return ringReceiverV2Challenge{frame: ringReceiverV2Frame{"ring.receiver.challenge.v2", platform.RandomID(), platform.RandomID(), end.UnixMilli()}, started: now, deadline: end}
}
func decodeRingReceiverV2Echo(raw []byte) (ringReceiverV2Echo, bool) {
	var echo ringReceiverV2Echo
	if len(raw) == 0 || len(raw) > 512 || !platform.DecodeStrictJSON(raw, &echo) || echo.Type != "ring.receiver.echo.v2" || !platform.ValidID(echo.Connection) || !platform.ValidID(echo.Challenge) {
		return ringReceiverV2Echo{}, false
	}
	canonical, e := json.Marshal(echo)
	return echo, e == nil && bytes.Equal(canonical, raw)
}
func (c *ringReceiverV2Challenge) consume(now time.Time, echo ringReceiverV2Echo) bool {
	if c == nil || c.consumed || c.started.IsZero() || now.Before(c.started) || !now.Before(c.deadline) || echo.Type != "ring.receiver.echo.v2" || echo.Connection != c.frame.Connection || echo.Challenge != c.frame.Challenge {
		return false
	}
	c.consumed = true
	c.echoed = now
	return true
}

func verifyRingReceiverV2OwnerProof(key ed25519.PublicKey, now time.Time, scope, inc, epoch, ticket string, cap platform.Capability, challenge ringReceiverV2Challenge, proof ringReceiverV2OwnerProof, signature []byte) bool {
	if len(key) != ed25519.PublicKeySize || len(signature) != ed25519.SignatureSize || bytes.Equal(key, make([]byte, ed25519.PublicKeySize)) || now.IsZero() || ticket == "" || !platform.ValidID(scope) || !platform.ValidID(inc) || !platform.ValidID(epoch) || epoch == inc || cap.ServerScope != scope || cap.Subject <= 0 || cap.SessionEpoch <= 0 || !platform.ValidID(cap.SessionID) || !cap.Has("messenger:access") || cap.ExpiresAt <= now.Unix() || !challenge.consumed || now.Before(challenge.started) || !now.Before(challenge.deadline) {
		return false
	}
	ticketHash := sha256.Sum256([]byte(ticket))
	if proof.Scope != scope || proof.Incarnation != inc || proof.DeliveryEpoch != epoch || proof.Connection != challenge.frame.Connection || proof.Challenge != challenge.frame.Challenge || proof.Recipient != cap.Subject || proof.SessionID != cap.SessionID || proof.SessionEpoch != cap.SessionEpoch || proof.TicketDigest != hex.EncodeToString(ticketHash[:]) || !platform.ValidID(proof.DeviceLease) || challenge.echoed.IsZero() || proof.ObservedAt < challenge.echoed.UnixMilli() || proof.ObservedAt > now.UnixMilli() || proof.ExpiresAt <= now.UnixMilli() || proof.ExpiresAt <= proof.ObservedAt || proof.ExpiresAt-proof.ObservedAt > ringReceiverV2TTL.Milliseconds() {
		return false
	}
	body, e := json.Marshal(proof)
	return e == nil && ed25519.Verify(key, append([]byte(ringReceiverV2ProofDomain), body...), signature)
}

// The current actual ordinary authorization is an independent conjunct, never
// a supplied callback/boolean. The same subscription pointer is necessary;
// replacement/disconnect invalidates proof even when account is unchanged.
func currentRingReceiverV2Peer(ctx context.Context, s Server, h *VoiceSocialHub, sub *voiceSocialSubscription, cap platform.Capability, ticket, client string) bool {
	if s.Voice == nil || s.Identity == nil || s.voiceSocialDisabled() || h == nil || sub == nil || ctx.Err() != nil {
		return false
	}
	actual, e := s.Tickets.Verify(ticket, s.now())
	if e != nil || actual.ServerScope != cap.ServerScope || actual.Subject != cap.Subject || actual.SessionID != cap.SessionID || actual.SessionEpoch != cap.SessionEpoch || actual.ExpiresAt != cap.ExpiresAt || actual.Subject != sub.member.account || !actual.Has("messenger:access") {
		return false
	}
	revoked, e := s.Store.Revoked(ctx, actual)
	if e != nil || revoked {
		return false
	}
	live, e := s.Identity.Check(ctx, ticket)
	if e != nil || !live || ctx.Err() != nil {
		return false
	}
	member, e := s.Voice.socialCurrent(ctx, actual, ticket, sub.member.id, client)
	if e != nil || member != sub.member {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.subs[sub.member.id] == sub && ctx.Err() == nil
}

// Only the future serial reader of this exact negotiated socket may call this
// after writing c.frame and reading its canonical echo. A current owner proof
// is independently fetched via protected private transport. This does not
// install a receiver, grant delivery, persist attempt or emit any ACK. Every
// later use must independently recheck the session and fresh owner proof.
func confirmRingReceiverV2Peer(ctx context.Context, s Server, h *VoiceSocialHub, sub *voiceSocialSubscription, cap platform.Capability, ticket, client, inc, epoch string, key ed25519.PublicKey, c *ringReceiverV2Challenge, proof ringReceiverV2OwnerProof, signature []byte) bool {
	if c == nil || !c.consumed || c.sealed {
		return false
	}
	c.sealed = true
	if !currentRingReceiverV2Peer(ctx, s, h, sub, cap, ticket, client) {
		return false
	}
	return verifyRingReceiverV2OwnerProof(key, s.now(), cap.ServerScope, inc, epoch, ticket, cap, *c, proof, signature)
}
