package presence

// Review-only group member projection protocol. This is deliberately separate
// from direct-header projection and mention/notification authorization. No
// timestamp, role, session, or generic account data can appear in the response.
import (
	"bytes"
	"crypto/hmac"
	"encoding/json"
	"phara/internal/platform"
	"time"
)

const MembersPresenceMax = 128
const MembersPresenceMaxBytes = 65536
const maxMembersPresenceID = 9007199254740991

type MembersPresenceMember struct{ Account, Membership int64 }
type MembersPresenceAudience struct {
	Channel, Kind string
	Version       int64
	Members       []MembersPresenceMember
}
type MembersPresenceRequest struct {
	ID, Scope, Incarnation, SessionID, TicketDigest string
	Viewer, Epoch, IssuedAt, ExpiresAt              int64
	Audience                                        MembersPresenceAudience
}
type MembersPresenceEntry struct {
	Account    int64      `json:"accountId"`
	Membership int64      `json:"membership"`
	Status     BaseStatus `json:"status,omitempty"`
	Label      *Label     `json:"label,omitempty"`
}
type MembersPresenceResponse struct {
	RequestID, RequestDigest string
	ExpiresAt                int64
	Entries                  []MembersPresenceEntry
}

func validMemberID(n int64) bool { return n > 0 && n <= maxMembersPresenceID }
func (a MembersPresenceAudience) Valid(viewer int64) bool {
	if !platform.ValidID(a.Channel) || (a.Kind != "text" && a.Kind != "voice") || !validMemberID(a.Version) || !validMemberID(viewer) || len(a.Members) < 1 || len(a.Members) > MembersPresenceMax {
		return false
	}
	var last int64
	found := false
	seen := map[int64]bool{}
	for _, m := range a.Members {
		if !validMemberID(m.Account) || !validMemberID(m.Membership) || m.Account <= last || seen[m.Membership] {
			return false
		}
		last = m.Account
		seen[m.Membership] = true
		found = found || m.Account == viewer
	}
	return found
}
func SameMembersPresenceAudience(a, b MembersPresenceAudience) bool {
	if a.Channel != b.Channel || a.Kind != b.Kind || a.Version != b.Version || len(a.Members) != len(b.Members) {
		return false
	}
	for i, m := range a.Members {
		if m != b.Members[i] {
			return false
		}
	}
	return true
}
func (q MembersPresenceRequest) valid(now time.Time) bool {
	n := now.UnixMilli()
	return !now.IsZero() && platform.ValidID(q.ID) && platform.ValidID(q.Scope) && platform.ValidID(q.Incarnation) && platform.ValidID(q.SessionID) && validMemberID(q.Epoch) && q.Audience.Valid(q.Viewer) && len(q.TicketDigest) == 64 && q.IssuedAt > 0 && q.IssuedAt <= n && q.ExpiresAt > n && q.ExpiresAt-q.IssuedAt <= DirectProjectionTTL.Milliseconds()
}
func (q MembersPresenceRequest) Matches(cap platform.Capability) bool {
	return q.Scope == cap.ServerScope && q.Viewer == cap.Subject && q.SessionID == cap.SessionID && q.Epoch == cap.SessionEpoch && cap.Has("messenger:access") && q.ExpiresAt <= cap.ExpiresAt*1000
}
func SignMembersPresenceRequest(keys DirectKeys, now time.Time, cap platform.Capability, ticket, inc string, a MembersPresenceAudience) (MembersPresenceRequest, []byte, []byte, error) {
	q := MembersPresenceRequest{ID: platform.RandomID(), Scope: cap.ServerScope, Incarnation: inc, SessionID: cap.SessionID, TicketDigest: digest([]byte(ticket)), Viewer: cap.Subject, Epoch: cap.SessionEpoch, IssuedAt: now.UnixMilli(), ExpiresAt: now.Add(DirectProjectionTTL).UnixMilli(), Audience: a}
	if exp := cap.ExpiresAt * 1000; exp < q.ExpiresAt {
		q.ExpiresAt = exp
	}
	if !keys.readyValid() || len(ticket) == 0 || len(ticket) > 2048 || !q.valid(now) || !q.Matches(cap) {
		return MembersPresenceRequest{}, nil, nil, ErrProjection
	}
	raw, e := json.Marshal(q)
	if e != nil || len(raw) > MembersPresenceMaxBytes {
		return MembersPresenceRequest{}, nil, nil, ErrProjection
	}
	return q, raw, directMAC(keys.Request, "members-presence-request-v1", raw), nil
}
func VerifyMembersPresenceRequest(keys DirectKeys, now time.Time, ticket string, raw, mac []byte) (MembersPresenceRequest, error) {
	var q MembersPresenceRequest
	if !keys.readyValid() || len(ticket) == 0 || len(ticket) > 2048 || len(raw) == 0 || len(raw) > MembersPresenceMaxBytes || len(mac) != 32 || !hmac.Equal(mac, directMAC(keys.Request, "members-presence-request-v1", raw)) || !platform.DecodeStrictJSON(raw, &q) || !q.valid(now) || q.TicketDigest != digest([]byte(ticket)) {
		return MembersPresenceRequest{}, ErrProjection
	}
	canonical, e := json.Marshal(q)
	if e != nil || !bytes.Equal(raw, canonical) {
		return MembersPresenceRequest{}, ErrProjection
	}
	return q, nil
}
func validMembersEntries(q MembersPresenceRequest, now time.Time, entries []MembersPresenceEntry) bool {
	if len(entries) != len(q.Audience.Members) {
		return false
	}
	for i, x := range entries {
		m := q.Audience.Members[i]
		if x.Account != m.Account || x.Membership != m.Membership || (x.Status != "" && x.Status != Online && x.Status != Away && x.Status != Offline) || !validProjection(Projection{Status: Offline, Label: x.Label}, now) {
			return false
		}
	}
	return true
}
func exactMembersRequest(q MembersPresenceRequest, raw []byte) bool {
	canonical, e := json.Marshal(q)
	return e == nil && len(raw) > 0 && len(raw) <= MembersPresenceMaxBytes && bytes.Equal(raw, canonical)
}
func SignMembersPresenceResponse(keys DirectKeys, now time.Time, q MembersPresenceRequest, request []byte, entries []MembersPresenceEntry) ([]byte, []byte, error) {
	if !keys.readyValid() || !q.valid(now) || !exactMembersRequest(q, request) || !validMembersEntries(q, now, entries) {
		return nil, nil, ErrProjection
	}
	raw, e := json.Marshal(MembersPresenceResponse{RequestID: q.ID, RequestDigest: digest(request), ExpiresAt: q.ExpiresAt, Entries: entries})
	if e != nil || len(raw) > MembersPresenceMaxBytes {
		return nil, nil, ErrProjection
	}
	return raw, directMAC(keys.Response, "members-presence-response-v1", raw), nil
}
func VerifyMembersPresenceResponse(keys DirectKeys, now time.Time, q MembersPresenceRequest, request, body, mac []byte) ([]MembersPresenceEntry, error) {
	var r MembersPresenceResponse
	if !keys.readyValid() || !q.valid(now) || !exactMembersRequest(q, request) || len(body) == 0 || len(body) > MembersPresenceMaxBytes || len(mac) != 32 || !hmac.Equal(mac, directMAC(keys.Response, "members-presence-response-v1", body)) || !platform.DecodeStrictJSON(body, &r) || r.RequestID != q.ID || r.RequestDigest != digest(request) || r.ExpiresAt != q.ExpiresAt || !validMembersEntries(q, now, r.Entries) {
		return nil, ErrProjection
	}
	canonical, e := json.Marshal(r)
	if e != nil || !bytes.Equal(canonical, body) {
		return nil, ErrProjection
	}
	return r.Entries, nil
}

// MembersReadinessKeys separates group readiness from direct readiness and
// projection. A direct-ready proof cannot satisfy the member capability.
func MembersReadinessKeys(base DirectKeys) DirectKeys {
	if !base.readyValid() {
		return DirectKeys{}
	}
	return DirectKeys{Request: directMAC(base.Request, "members-ready-key-v1", nil), Response: directMAC(base.Response, "members-ready-key-v1", nil)}
}
