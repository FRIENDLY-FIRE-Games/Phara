package presence

// Review-only current effective socket challenge. Unlike the earlier tagged
// fixture handshake, this binds the complete immutable consumed intent/permit
// so another account with the same generation cannot substitute a dispatch.
// No ordinary route or credential is registered.
import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"phara/internal/platform"
	"time"
)

type MentionCurrentSocketRequest struct {
	Intent                                            NotificationIntent
	Permit                                            NotificationPermit
	WorkerLease, ConsumeRequestID, Challenge, Session string
	SessionEpoch                                      int64
	HandleDigest, TicketDigest                        string
	Access, ExistingNotification                      Decision
	IssuedAt, ExpiresAt                               int64
}
type MentionCurrentSocketProof struct {
	RequestDigest, Scope, Incarnation, DispatchID, WorkerLease, PermitID, ConsumeRequestID, Challenge string
	Recipient                                                                                         int64
	Session                                                                                           string
	SessionEpoch                                                                                      int64
	SocketBinding, PresenceLease, Connection                                                          string
	EffectiveGlobal, EffectiveRecipient                                                               int64
	ObservedAt, ExpiresAt                                                                             int64
}

func (q MentionCurrentSocketRequest) valid(now time.Time) bool {
	n := now.UnixMilli()
	return !now.IsZero() && q.Intent.valid() && q.Intent.Surface == "in-app" && q.Permit.valid(now) && q.Permit.Intent == q.Intent && q.Permit.Revision.EffectiveGlobal > 0 && q.Permit.Revision.EffectiveRecipient > 0 && platform.ValidID(q.WorkerLease) && platform.ValidID(q.ConsumeRequestID) && platform.ValidID(q.Challenge) && platform.ValidID(q.Session) && q.SessionEpoch > 0 && len(q.HandleDigest) == 64 && len(q.TicketDigest) == 64 && q.Access == Allow && q.ExistingNotification == Allow && q.IssuedAt > 0 && q.IssuedAt <= n && q.ExpiresAt > n && q.ExpiresAt <= q.Permit.ExpiresAt && q.ExpiresAt-q.IssuedAt <= NotificationPermitTTL.Milliseconds()
}
func (q MentionCurrentSocketRequest) Matches(cap platform.Capability) bool {
	return q.Intent.Scope == cap.ServerScope && q.Intent.Recipient == cap.Subject && q.Session == cap.SessionID && q.SessionEpoch == cap.SessionEpoch && cap.Has("messenger:access") && q.ExpiresAt <= cap.ExpiresAt*1000
}
func SignMentionCurrentSocketRequest(k NotificationWorkerKeys, now time.Time, cap platform.Capability, ticket, handle string, permit NotificationPermit, worker, consume, challenge string, access, existing Decision, deadline time.Time) (MentionCurrentSocketRequest, []byte, []byte, error) {
	q := MentionCurrentSocketRequest{Intent: permit.Intent, Permit: permit, WorkerLease: worker, ConsumeRequestID: consume, Challenge: challenge, Session: cap.SessionID, SessionEpoch: cap.SessionEpoch, HandleDigest: digest([]byte(handle)), TicketDigest: digest([]byte(ticket)), Access: access, ExistingNotification: existing, IssuedAt: now.UnixMilli(), ExpiresAt: deadline.UnixMilli()}
	if !k.valid() || len(handle) != 43 || len(ticket) == 0 || len(ticket) > 2048 || !q.valid(now) || !q.Matches(cap) {
		return MentionCurrentSocketRequest{}, nil, nil, ErrProjection
	}
	raw, e := json.Marshal(q)
	if e != nil {
		return MentionCurrentSocketRequest{}, nil, nil, e
	}
	return q, raw, workerMAC(k.Request, "socket-current-v2-request", raw), nil
}
func VerifyMentionCurrentSocketRequest(k NotificationWorkerKeys, now time.Time, ticket, handle string, body, mac []byte) (MentionCurrentSocketRequest, error) {
	var q MentionCurrentSocketRequest
	if !k.valid() || len(handle) != 43 || len(ticket) == 0 || len(ticket) > 2048 || len(body) == 0 || len(body) > 8192 || len(mac) != sha256.Size || !hmac.Equal(mac, workerMAC(k.Request, "socket-current-v2-request", body)) || !platform.DecodeStrictJSON(body, &q) || !q.valid(now) || q.HandleDigest != digest([]byte(handle)) || q.TicketDigest != digest([]byte(ticket)) {
		return MentionCurrentSocketRequest{}, ErrProjection
	}
	canonical, e := json.Marshal(q)
	if e != nil || !bytes.Equal(body, canonical) {
		return MentionCurrentSocketRequest{}, ErrProjection
	}
	return q, nil
}
func (p MentionCurrentSocketProof) matches(now time.Time, q MentionCurrentSocketRequest, request []byte) bool {
	n := now.UnixMilli()
	return q.valid(now) && p.RequestDigest == digest(request) && p.Scope == q.Intent.Scope && p.Incarnation == q.Intent.Incarnation && p.DispatchID == q.Intent.DispatchID && p.WorkerLease == q.WorkerLease && p.PermitID == q.Permit.ID && p.ConsumeRequestID == q.ConsumeRequestID && p.Challenge == q.Challenge && p.Recipient == q.Intent.Recipient && p.Session == q.Session && p.SessionEpoch == q.SessionEpoch && platform.ValidID(p.SocketBinding) && platform.ValidID(p.PresenceLease) && platform.ValidID(p.Connection) && p.EffectiveGlobal == q.Permit.Revision.EffectiveGlobal && p.EffectiveRecipient == q.Permit.Revision.EffectiveRecipient && p.ObservedAt >= q.IssuedAt && p.ObservedAt <= n && n-p.ObservedAt < 1000 && p.ExpiresAt == q.ExpiresAt && p.ExpiresAt > n
}
func SignMentionCurrentSocketProof(k NotificationWorkerKeys, now time.Time, q MentionCurrentSocketRequest, request []byte, socket, lease, connection string, observed time.Time) ([]byte, []byte, error) {
	canonical, e := json.Marshal(q)
	if e != nil || !bytes.Equal(request, canonical) || !k.valid() {
		return nil, nil, ErrProjection
	}
	p := MentionCurrentSocketProof{RequestDigest: digest(request), Scope: q.Intent.Scope, Incarnation: q.Intent.Incarnation, DispatchID: q.Intent.DispatchID, WorkerLease: q.WorkerLease, PermitID: q.Permit.ID, ConsumeRequestID: q.ConsumeRequestID, Challenge: q.Challenge, Recipient: q.Intent.Recipient, Session: q.Session, SessionEpoch: q.SessionEpoch, SocketBinding: socket, PresenceLease: lease, Connection: connection, EffectiveGlobal: q.Permit.Revision.EffectiveGlobal, EffectiveRecipient: q.Permit.Revision.EffectiveRecipient, ObservedAt: observed.UnixMilli(), ExpiresAt: q.ExpiresAt}
	if !p.matches(now, q, request) {
		return nil, nil, ErrProjection
	}
	raw, e := json.Marshal(p)
	if e != nil {
		return nil, nil, e
	}
	return raw, workerMAC(k.Response, "socket-current-v2-response", raw), nil
}
func VerifyMentionCurrentSocketProof(k NotificationWorkerKeys, now time.Time, q MentionCurrentSocketRequest, request, body, mac []byte) (MentionCurrentSocketProof, error) {
	var p MentionCurrentSocketProof
	canonical, e := json.Marshal(q)
	if e != nil || !bytes.Equal(request, canonical) || !k.valid() || len(body) == 0 || len(body) > 8192 || len(mac) != sha256.Size || !hmac.Equal(mac, workerMAC(k.Response, "socket-current-v2-response", body)) || !platform.DecodeStrictJSON(body, &p) || !p.matches(now, q, request) {
		return MentionCurrentSocketProof{}, ErrProjection
	}
	canonicalProof, e := json.Marshal(p)
	if e != nil || !bytes.Equal(body, canonicalProof) {
		return MentionCurrentSocketProof{}, ErrProjection
	}
	return p, nil
}
