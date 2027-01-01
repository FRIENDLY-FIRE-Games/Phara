package quietdelivery

// Shared prospective private owner proof. An issued proof is only a fresh
// connection witness, never an alert/ring permit or a device delivery ACK.
// The only signer must obtain the lease and epoch from locked current owner
// records. No wire route, runtime registration or schema installation here.
import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"phara/internal/platform"
)

const RingReceiverV2ProofTTL = 2 * time.Second
const RingReceiverV2ProofDomain = "phara-prospective-ring-receiver-v2\x00"

var ErrRingReceiverProof = errors.New("prospective ring receiver proof unavailable")

type RingReceiverV2OwnerProof struct {
	Scope, Incarnation, DeliveryEpoch, Connection, Challenge string
	Recipient                                                int64
	SessionID                                                string
	SessionEpoch                                             int64
	TicketDigest                                             string
	DeviceLease                                              string
	ObservedAt, ExpiresAt                                    int64
}

// The request crosses only a future independently authenticated private
// transport. Handle is the opaque owner-generated presence handle, not a
// browser-generated device ID. It MUST NOT be logged, stored in the proof,
// or accepted by an ordinary client route.
type RingReceiverV2Request struct {
	Scope, Incarnation, DeliveryEpoch, Connection, Challenge string
	EchoObservedAt, ChallengeExpiresAt                        int64
	Handle                                                   string
}

func (r RingReceiverV2Request) ValidAt(now time.Time) bool {
	n := now.UnixMilli()
	handle, err := base64.RawURLEncoding.Strict().DecodeString(r.Handle)
	return !now.IsZero() && platform.ValidID(r.Scope) && platform.ValidID(r.Incarnation) &&
		platform.ValidID(r.DeliveryEpoch) && r.DeliveryEpoch != r.Incarnation &&
		platform.ValidID(r.Connection) && platform.ValidID(r.Challenge) &&
		r.Connection != r.Challenge && err == nil && len(handle) == 32 && base64.RawURLEncoding.EncodeToString(handle) == r.Handle &&
		r.EchoObservedAt > 0 && r.EchoObservedAt <= n && r.ChallengeExpiresAt > n &&
		r.ChallengeExpiresAt-r.EchoObservedAt <= RingReceiverV2ProofTTL.Milliseconds()
}

// The owner uses DB time after locks and caps proof expiry by *every* current
// authority. This builder does not establish that the lease or epoch exists;
// callers must independently prove those facts in the current transaction.
func BuildRingReceiverV2OwnerProof(now time.Time, r RingReceiverV2Request, cap platform.Capability, ticket, lease string, leaseUntil, sessionUntil time.Time) (RingReceiverV2OwnerProof, error) {
	if !r.ValidAt(now) || cap.ServerScope != r.Scope || cap.Subject <= 0 ||
		!platform.ValidID(cap.SessionID) || cap.SessionEpoch <= 0 || !cap.Has("messenger:access") ||
		cap.ExpiresAt <= now.Unix() || len(ticket) == 0 || len(ticket) > 2048 ||
		!platform.ValidID(lease) || !leaseUntil.After(now) || !sessionUntil.After(now) {
		return RingReceiverV2OwnerProof{}, ErrRingReceiverProof
	}
	until := now.Add(RingReceiverV2ProofTTL)
	for _, bound := range []time.Time{leaseUntil, sessionUntil, time.Unix(cap.ExpiresAt, 0), time.UnixMilli(r.ChallengeExpiresAt)} {
		if bound.Before(until) {
			until = bound
		}
	}
	if until.UnixMilli() <= now.UnixMilli() {
		return RingReceiverV2OwnerProof{}, ErrRingReceiverProof
	}
	hash := sha256.Sum256([]byte(ticket))
	return RingReceiverV2OwnerProof{
		Scope: r.Scope, Incarnation: r.Incarnation, DeliveryEpoch: r.DeliveryEpoch, Connection: r.Connection,
		Challenge: r.Challenge, Recipient: cap.Subject, SessionID: cap.SessionID, SessionEpoch: cap.SessionEpoch,
		TicketDigest: hex.EncodeToString(hash[:]), DeviceLease: lease, ObservedAt: now.UnixMilli(), ExpiresAt: until.UnixMilli(),
	}, nil
}

func RingReceiverV2SigningBytes(p RingReceiverV2OwnerProof) ([]byte, error) {
	body, err := json.Marshal(p)
	if err != nil {
		return nil, ErrRingReceiverProof
	}
	return append([]byte(RingReceiverV2ProofDomain), body...), nil
}

func VerifyRingReceiverV2Signature(key ed25519.PublicKey, p RingReceiverV2OwnerProof, sig []byte) bool {
	if len(key) != ed25519.PublicKeySize || bytes.Equal(key, make([]byte, ed25519.PublicKeySize)) || len(sig) != ed25519.SignatureSize {
		return false
	}
	body, err := RingReceiverV2SigningBytes(p)
	return err == nil && ed25519.Verify(key, body, sig)
}
