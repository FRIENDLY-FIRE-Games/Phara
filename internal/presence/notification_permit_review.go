package presence

// Review-only typed owner notification permit contract. The existing actual
// quiet provider and worker must supply current trusted revision/ACL inputs in
// the same owner transaction. This is not a request DTO, delivery adapter or
// proof of an authenticated worker; no ordinary runtime registers it.
import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"time"

	"phara/internal/platform"
)

const NotificationPermitTTL = 2 * time.Second

type NotificationIntent struct {
	Scope          string `json:"scope"`
	Incarnation    string `json:"incarnation"`
	Channel        string `json:"channel"`
	Message        string `json:"message"`
	MessageVersion int64  `json:"messageVersion"`
	Sender         int64  `json:"sender"`
	Recipient      int64  `json:"recipient"`
	Membership     int64  `json:"membership"`
	DispatchID     string `json:"dispatchId"`
	Surface        string `json:"surface"`
	Reasons        int16  `json:"reasons"`
}

func (i NotificationIntent) valid() bool {
	return platform.ValidID(i.Scope) && platform.ValidID(i.Incarnation) && platform.ValidID(i.Channel) && platform.ValidID(i.Message) && i.MessageVersion == 1 && i.Sender > 0 && i.Recipient > 0 && i.Sender != i.Recipient && i.Membership > 0 && platform.ValidID(i.DispatchID) && (i.Surface == "in-app" || i.Surface == "push" || i.Surface == "sound") && i.Reasons > 0 && i.Reasons & ^int16(MentionReasonAll|MentionReasonHere|MentionReasonPerson) == 0
}

// AvailabilityRevision is independent of quiet global/personal and role/current
// authority revisions. No policy schedule, mode, label or presence history in
// permit; sender must never receive it. Unknown/missing revision cannot allow.
type NotificationRevision struct {
	Availability       int64 `json:"availability"`
	QuietGlobal        int64 `json:"quietGlobal"`
	QuietPersonal      int64 `json:"quietPersonal"`
	Authority          int64 `json:"authority"`
	Preferences        int64 `json:"preferences"`
	PreferencePolicy   int64 `json:"preferencePolicy"`
	EffectiveGlobal    int64 `json:"effectiveGlobal,omitempty"`
	EffectiveRecipient int64 `json:"effectiveRecipient,omitempty"`
}

func (r NotificationRevision) valid() bool {
	return r.Availability > 0 && r.QuietGlobal > 0 && r.QuietPersonal >= 0 && r.Authority >= 0 && r.Preferences > 0 && r.PreferencePolicy > 0 && (r.EffectiveGlobal == 0 && r.EffectiveRecipient == 0 || r.EffectiveGlobal > 0 && r.EffectiveRecipient > 0)
}

type NotificationPermit struct {
	ID        string               `json:"id"`
	Intent    NotificationIntent   `json:"intent"`
	Revision  NotificationRevision `json:"revision"`
	IssuedAt  int64                `json:"issuedAtMs"`
	ExpiresAt int64                `json:"expiresAtMs"`
}

func (p NotificationPermit) valid(now time.Time) bool {
	n := now.UnixMilli()
	return !now.IsZero() && platform.ValidID(p.ID) && p.Intent.valid() && p.Revision.valid() && p.IssuedAt > 0 && p.IssuedAt <= n && p.ExpiresAt > n && p.ExpiresAt-p.IssuedAt <= NotificationPermitTTL.Milliseconds()
}
func permitMAC(key, body []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte("phara-presence-notification-permit-v1\x00"))
	m.Write(body)
	return m.Sum(nil)
}

// A future trusted owner caller must obtain this effective input from actual
// current quiet evaluation, owner presence revision, current ACL/ignore and
// existing preference authorities. This pure function cannot verify those
// sources and is intentionally not an ordinary runtime caller. A here-only
// alert additionally requires known currently derived Online; no catch-up.
func SignNotificationPermitReview(key []byte, now time.Time, intent NotificationIntent, revision NotificationRevision, in EffectiveInput, onlineKnown bool, status BaseStatus) (NotificationPermit, []byte, []byte, error) {
	p := NotificationPermit{ID: platform.RandomID(), Intent: intent, Revision: revision, IssuedAt: now.UnixMilli(), ExpiresAt: now.Add(NotificationPermitTTL).UnixMilli()}
	if len(key) != 32 || !p.valid(now) || !PermitsOptional(OptionalNotification, in) || intent.Reasons == MentionReasonHere && (!onlineKnown || status != Online || in.Mode != Available) {
		return NotificationPermit{}, nil, nil, ErrProjection
	}
	body, e := json.Marshal(p)
	if e != nil {
		return NotificationPermit{}, nil, nil, e
	}
	return p, body, permitMAC(key, body), nil
}

// Verification is not consumption or generation fencing. Future worker must
// reread current exact membership/message/recipient authority and revision,
// atomically consume one-time permit ID locally, then perform bounded receiver
// acknowledgement. Unknown or changed current revision cannot verify.
func VerifyNotificationPermitReview(key []byte, now time.Time, expected NotificationIntent, current NotificationRevision, currentKnown bool, body, mac []byte) (NotificationPermit, error) {
	var p NotificationPermit
	if !currentKnown || len(key) != 32 || len(body) == 0 || len(body) > 4096 || len(mac) != sha256.Size || !hmac.Equal(mac, permitMAC(key, body)) || !platform.DecodeStrictJSON(body, &p) || !p.valid(now) || p.Intent != expected || p.Revision != current {
		return NotificationPermit{}, ErrProjection
	}
	return p, nil
}
