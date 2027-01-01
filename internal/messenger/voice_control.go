package messenger

// Voice control-plane is deliberately separate from durable chat and SFU media.
// A room token is not an entitlement: every signalling connection must also
// resolve a live messenger session, and the SFU signalling port stays private.
import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"phara/internal/platform"
)

var (
	errVoiceUnavailable = errors.New("voice unavailable")
	errVoiceDenied      = errors.New("voice access denied")
	errVoiceConflict    = errors.New("voice session conflict")
	errVoiceLimit       = errors.New("voice capacity reached")
)

const voiceTokenTTL = 60 * time.Second
const voiceHeartbeatTTL = 45 * time.Second

// VoiceRoomTransport only calls a trusted private SFU API. It never deals with
// platform credentials, message storage, device access or user recordings.
type VoiceRoomTransport interface {
	EnsureRoom(context.Context, string, int) error
	RemoveParticipant(context.Context, string, string) error
	ActiveParticipants(context.Context, string) (map[string]bool, error)
	SetMicrophoneAllowed(context.Context, string, string, bool) error
}
type VoiceAuthorization func(context.Context, platform.Capability, string, string) error

type VoiceSessionView struct {
	ID            string `json:"id"`
	ChannelID     string `json:"channelId"`
	AccountID     int64  `json:"accountId"`
	ParticipantID string `json:"participantId"`
	Muted         bool   `json:"muted"`
	Deafened      bool   `json:"deafened"`
	AdminMuted    bool   `json:"adminMuted"`
	Connected     bool   `json:"connected"`
}
type VoicePresenceView struct {
	ChannelID     string `json:"channelId"`
	AccountID     int64  `json:"accountId"`
	ParticipantID string `json:"participantId"`
	Muted         bool   `json:"muted"`
	Deafened      bool   `json:"deafened"`
	AdminMuted    bool   `json:"adminMuted"`
	Connected     bool   `json:"connected"`
}
type VoiceJoinResult struct {
	Session        VoiceSessionView `json:"session"`
	Token          string           `json:"token"`
	TokenExpiresAt time.Time        `json:"tokenExpiresAt"`
	MediaPolicy string `json:"mediaPolicy,omitempty"`
}
type voiceGrant struct {
	RoomJoin             bool     `json:"roomJoin"`
	Room                 string   `json:"room"`
	CanPublish           bool     `json:"canPublish"`
	CanPublishSources    []string `json:"canPublishSources"`
	CanSubscribe         bool     `json:"canSubscribe"`
	CanPublishData       bool     `json:"canPublishData"`
	CanUpdateOwnMetadata bool     `json:"canUpdateOwnMetadata"`
}
type voiceJWT struct {
	Iss       string     `json:"iss"`
	Sub       string     `json:"sub"`
	JTI       string     `json:"jti"`
	NotBefore int64      `json:"nbf"`
	Exp       int64      `json:"exp"`
	Video     voiceGrant `json:"video"`
}
type voiceSession struct {
	view                            VoiceSessionView
	cap                             platform.Capability
	ticket, room, tokenID, clientID string
	expires                         time.Time
	signalCancel                    context.CancelFunc
	signalVersion                   uint64
	ready                           bool
}
type voiceRevocation struct{ room, participant string }
type VoiceController struct {
	mu                        sync.Mutex
	moderationMu              sync.Mutex
	scope, key                string
	secret                    []byte
	authorize                 VoiceAuthorization
	transport                 VoiceRoomTransport
	moderation                VoiceModerationStore
	canary                    *voiceCanaryGate
	regular                   *voiceRegularAudioGate
	now                       func() time.Time
	maxRooms, maxParticipants int
	sessions                  map[string]*voiceSession
	blocked                   map[string]voiceRevocation
	wake                      chan struct{}
	ddnsFence *voiceDDNSLocalFence // local review only, no route
	ddnsJoinRPC,ddnsSignalRPC int
	ddnsSignedThrough time.Time
	ddnsUpgradeAdmitted bool
}

func NewVoiceController(scope, key string, secret []byte, authorize VoiceAuthorization, transport VoiceRoomTransport, maxRooms, maxParticipants int) (*VoiceController, error) {
	// Deliberately conservative limits for an isolated spike. Production changes
	// require measured CPU/network budgets and a separate deployment review.
	if !platform.ValidID(scope) || len(key) < 8 || len(key) > 128 || strings.ContainsAny(key, " \r\n\t") || len(secret) < 32 || len(secret) > 256 || authorize == nil || transport == nil || maxRooms < 1 || maxRooms > 16 || maxParticipants < 2 || maxParticipants > 20 {
		return nil, errVoiceUnavailable
	}
	return &VoiceController{scope: scope, key: key, secret: append([]byte(nil), secret...), authorize: authorize, transport: transport, now: time.Now, maxRooms: maxRooms, maxParticipants: maxParticipants, sessions: map[string]*voiceSession{}, blocked: map[string]voiceRevocation{}, wake: make(chan struct{}, 1)}, nil
}
func validVoiceClientID(id string) bool {
	if len(id) != 32 || strings.ToLower(id) != id {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}
func voiceRandom() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}
func (v *VoiceController) room(channel string) string {
	h := sha256.Sum256([]byte(v.scope + "\x00" + channel))
	return "phara-" + hex.EncodeToString(h[:16])
}
func sameVoicePrincipal(a, b platform.Capability) bool {
	return a.ServerScope == b.ServerScope && a.Subject == b.Subject && a.SessionID == b.SessionID && a.SessionEpoch == b.SessionEpoch
}
func (v *VoiceController) check(ctx context.Context, cap platform.Capability, ticket, channel string) error {
	if cap.ServerScope != v.scope || cap.Subject <= 0 || !platform.ValidID(cap.SessionID) || cap.SessionEpoch < 1 || cap.ExpiresAt <= v.now().Unix() || !platform.ValidID(channel) || ticket == "" {
		return errVoiceDenied
	}
	if !v.canaryAllowed(cap, channel) { return errVoiceDenied }
	if err := v.authorize(ctx, cap, ticket, channel); err != nil {
		return err
	}
	if !v.canaryAllowed(cap, channel) { return errVoiceDenied }
	return nil
}

// SetModerationStore is configured once before Run; the durable production
// adapter must be installed with M006 before enabling H.
func (v *VoiceController) SetModerationStore(store VoiceModerationStore) { v.moderation = store }
func (v *VoiceController) muted(ctx context.Context, channel string, account int64) (bool, error) {
	if v.moderation == nil {
		return false, nil
	}
	return v.moderation.VoiceMuted(ctx, channel, account)
}
func voicePublishSources(muted bool) []string {
	if muted {
		return []string{"camera", "screen_share"}
	}
	return []string{"microphone", "camera", "screen_share"}
}
func sameVoiceSources(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
func (v *VoiceController) issue(s *voiceSession) (VoiceJoinResult, error) {
	if v.ddnsFence!=nil{return VoiceJoinResult{},errVoiceUnavailable}
	if v.regularAudioOnly() && v.regular.closed.Load() { return VoiceJoinResult{}, errVoiceDenied }
	now := v.now()
	expiry := now.Add(voiceTokenTTL)
	if capExpiry := time.Unix(s.cap.ExpiresAt, 0); capExpiry.Before(expiry) {
		expiry = capExpiry
	}
	if v.canary != nil {
		deadline, ok := v.canary.deadline(s.cap, s.view.ChannelID, now)
		if !ok { return VoiceJoinResult{}, errVoiceDenied }
		if deadline.Before(expiry) { expiry = deadline }
	}
	if !expiry.After(now) || expiry.Unix() <= now.Unix() {
		return VoiceJoinResult{}, errVoiceDenied
	}
	id, err := voiceRandom()
	if err != nil {
		return VoiceJoinResult{}, errVoiceUnavailable
	}
	canPublish, sources := v.publication(s.view.AdminMuted)
	claims := voiceJWT{Iss: v.key, Sub: s.view.ParticipantID, JTI: id, NotBefore: now.Add(-time.Second).Unix(), Exp: expiry.Unix(), Video: voiceGrant{RoomJoin: true, Room: s.room, CanPublish: canPublish, CanPublishSources: sources, CanSubscribe: true}}
	token, err := v.sign(claims)
	if err != nil {
		return VoiceJoinResult{}, errVoiceUnavailable
	}
	if expiry.After(v.ddnsSignedThrough){v.ddnsSignedThrough=expiry}
	s.tokenID = id
	policy:="";if v.regularAudioOnly(){policy=regularVoiceMediaPolicy}else if v.canary!=nil&&v.canary.direct!=nil{policy="supervised-direct-audio-only"}
	return VoiceJoinResult{Session: s.view, Token: token, TokenExpiresAt: expiry,MediaPolicy:policy}, nil
}
func (v *VoiceController) sign(c voiceJWT) (string, error) {
	body, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	part := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`)) + "." + base64.RawURLEncoding.EncodeToString(body)
	mac := hmac.New(sha256.New, v.secret)
	_, _ = mac.Write([]byte(part))
	return part + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}
func (v *VoiceController) parse(token string) (voiceJWT, error) {
	var c voiceJWT
	if len(token) > 4096 {
		return c, errVoiceDenied
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return c, errVoiceDenied
	}
	header, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil || string(header) != `{"alg":"HS256","typ":"JWT"}` {
		return c, errVoiceDenied
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return c, errVoiceDenied
	}
	m := hmac.New(sha256.New, v.secret)
	_, _ = m.Write([]byte(parts[0] + "." + parts[1]))
	if !hmac.Equal(m.Sum(nil), sig) {
		return c, errVoiceDenied
	}
	body, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || json.Unmarshal(body, &c) != nil {
		return c, errVoiceDenied
	}
	now := v.now().Unix()
	if c.Iss != v.key || c.Sub == "" || c.JTI == "" || c.NotBefore > now || c.Exp <= now || c.Exp-c.NotBefore > int64(voiceTokenTTL/time.Second)+2 || !c.Video.RoomJoin || !c.Video.CanSubscribe || c.Video.CanPublishData || c.Video.CanUpdateOwnMetadata || (!v.matchesPublication(c.Video, false) && !v.matchesPublication(c.Video, true)) {
		return c, errVoiceDenied
	}
	return c, nil
}
func (v *VoiceController) Join(ctx context.Context, cap platform.Capability, ticket, channel, clientID string) (VoiceJoinResult, error) {
	if !validVoiceClientID(clientID) {
		return VoiceJoinResult{}, errVoiceDenied
	}
	if err := v.check(ctx, cap, ticket, channel); err != nil {
		return VoiceJoinResult{}, err
	}
	adminMuted, err := v.muted(ctx, channel, cap.Subject)
	if err != nil {
		return VoiceJoinResult{}, err
	}
	v.mu.Lock()
	rooms := map[string]int{}
	room := v.room(channel)
	// Block new admission if a previous revoked participant could not yet be
	// removed from the SFU. Retry revocation independently, never claim success.
	if v.ddnsFence!=nil || len(v.blocked) > 0 {
		v.mu.Unlock()
		return VoiceJoinResult{}, errVoiceUnavailable
	}
	for _, s := range v.sessions {
		rooms[s.room]++
		if (v.canary != nil || v.regularAudioOnly()) && s.cap.Subject == cap.Subject && !sameVoicePrincipal(s.cap, cap) {
			v.mu.Unlock(); return VoiceJoinResult{}, errVoiceConflict
		}
		if s.cap.ServerScope == cap.ServerScope && s.cap.Subject == cap.Subject && s.cap.SessionID == cap.SessionID {
			if !sameVoicePrincipal(s.cap, cap) || s.clientID != clientID {
				v.mu.Unlock()
				return VoiceJoinResult{}, errVoiceConflict
			}
			if s.view.ChannelID != channel || !s.ready || !s.expires.After(v.now()) || s.view.AdminMuted != adminMuted {
				v.mu.Unlock()
				return VoiceJoinResult{}, errVoiceConflict
			}
			s.cap = cap
			s.ticket = ticket
			s.expires = v.now().Add(voiceHeartbeatTTL)
			result, err := v.issue(s)
			v.mu.Unlock()
			return result, err
		}
	}
	if rooms[room] >= v.maxParticipants || (rooms[room] == 0 && len(rooms) >= v.maxRooms) {
		v.mu.Unlock()
		return VoiceJoinResult{}, errVoiceLimit
	}
	id, e := voiceRandom()
	if e != nil {
		v.mu.Unlock()
		return VoiceJoinResult{}, errVoiceUnavailable
	}
	participant, e := voiceRandom()
	if e != nil {
		v.mu.Unlock()
		return VoiceJoinResult{}, errVoiceUnavailable
	}
	s := &voiceSession{view: VoiceSessionView{ID: id, ChannelID: channel, AccountID: cap.Subject, ParticipantID: "p-" + participant, Muted: true, AdminMuted: adminMuted}, cap: cap, ticket: ticket, room: room, clientID: clientID, expires: v.now().Add(voiceHeartbeatTTL)}
	v.sessions[id] = s
	v.ddnsJoinRPC++
	v.mu.Unlock()
	defer func(){v.mu.Lock();v.ddnsJoinRPC--;v.mu.Unlock()}()
	if err := v.transport.EnsureRoom(ctx, room, v.maxParticipants); err != nil {
		v.discard(id)
		return VoiceJoinResult{}, errVoiceUnavailable
	}
	if err := v.check(ctx, cap, ticket, channel); err != nil {
		v.discard(id)
		return VoiceJoinResult{}, err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.ddnsFence!=nil || v.sessions[id] != s {
		return VoiceJoinResult{}, errVoiceDenied
	}
	s.ready = true
	result, err := v.issue(s)
	if err != nil {
		delete(v.sessions, id)
	}
	return result, err
}
func (v *VoiceController) discard(id string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	delete(v.sessions, id)
}
func (v *VoiceController) sessionFor(cap platform.Capability, id, clientID string) (*voiceSession, error) {
	s := v.sessions[id]
	if s == nil || !s.ready || !sameVoicePrincipal(s.cap, cap) || s.clientID != clientID || !s.expires.After(v.now()) {
		return nil, errVoiceDenied
	}
	return s, nil
}

// CurrentVoiceParticipant proves the active per-tab participant to other
// independent transient voice features; never resolves a guessed foreign ID.
func (v *VoiceController) CurrentVoiceParticipant(ctx context.Context, cap platform.Capability, ticket, id, clientID string) (VoiceSessionView, error) {
	v.mu.Lock()
	s, err := v.sessionFor(cap, id, clientID)
	if err != nil {
		v.mu.Unlock()
		return VoiceSessionView{}, err
	}
	channel, room, participant := s.view.ChannelID, s.room, s.view.ParticipantID
	v.mu.Unlock()
	if err = v.check(ctx, cap, ticket, channel); err != nil {
		return VoiceSessionView{}, err
	}
	active, err := v.transport.ActiveParticipants(ctx, room)
	if err != nil {
		return VoiceSessionView{}, errVoiceUnavailable
	}
	if !active[participant] {
		return VoiceSessionView{}, errVoiceDenied
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	current, err := v.sessionFor(cap, id, clientID)
	if err != nil || current != s || !v.canaryAllowed(cap, channel) {
		return VoiceSessionView{}, errVoiceDenied
	}
	view := current.view
	view.Connected = true
	return view, nil
}
func (v *VoiceController) Heartbeat(ctx context.Context, cap platform.Capability, ticket, id, clientID string, muted, deafened bool) (VoiceSessionView, error) {
	v.mu.Lock()
	s, err := v.sessionFor(cap, id, clientID)
	if err != nil {
		v.mu.Unlock()
		return VoiceSessionView{}, err
	}
	channel := s.view.ChannelID
	v.mu.Unlock()
	if err = v.check(ctx, cap, ticket, channel); err != nil {
		v.revoke(ctx, id)
		return VoiceSessionView{}, err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	s, err = v.sessionFor(cap, id, clientID)
	if err != nil {
		return VoiceSessionView{}, err
	}
	if !v.canaryAllowed(cap, channel) { return VoiceSessionView{}, errVoiceDenied }
	s.cap = cap
	s.ticket = ticket
	s.expires = v.now().Add(voiceHeartbeatTTL)
	s.view.Deafened = deafened
	s.view.Muted = muted || deafened || s.view.AdminMuted
	return s.view, nil
}
func (v *VoiceController) Leave(ctx context.Context, cap platform.Capability, id, clientID string) error {
	v.mu.Lock()
	s := v.sessions[id]
	if s == nil || !sameVoicePrincipal(s.cap, cap) || s.clientID != clientID {
		v.mu.Unlock()
		return errVoiceDenied
	}
	v.mu.Unlock()
	return v.revoke(ctx, id)
}

// Invalidate synchronously cancels signalling after a committed membership or
// identity revocation. A single bounded wake coalesces private SFU removal.
// Moderate is only called after authenticated actor membership and a durable
// creator-only transaction. Future joins consult the same committed state.
func (v *VoiceController) Moderate(ctx context.Context, cap platform.Capability, ticket, channel string, target int64, muted bool) error {
	if v.moderation == nil {
		return errVoiceUnavailable
	}
	v.moderationMu.Lock()
	defer v.moderationMu.Unlock()
	if err := v.check(ctx, cap, ticket, channel); err != nil {
		return err
	}
	// A moderation target must be an actual connected participant, not a
	// guessed account or a pending token. Membership and role are checked again
	// in the durable transaction after this private SFU query.
	active, err := v.transport.ActiveParticipants(ctx, v.room(channel))
	if err != nil {
		return errVoiceUnavailable
	}
	v.mu.Lock()
	targetActive := false
	for _, session := range v.sessions {
		if session.ready && session.view.ChannelID == channel && session.cap.Subject == target && session.expires.After(v.now()) && active[session.view.ParticipantID] {
			targetActive = true
			break
		}
	}
	v.mu.Unlock()
	if !targetActive {
		return errVoiceDenied
	}
	if err := v.moderation.SetVoiceMuted(ctx, cap.Subject, channel, target, muted, cap.Has("platform:admin")); err != nil {
		return err
	}
	type change struct{ id, room, participant string }
	changes := []change{}
	v.mu.Lock()
	for id, s := range v.sessions {
		if s.view.ChannelID == channel && s.cap.Subject == target {
			if s.view.AdminMuted == muted {
				continue
			}
			s.view.AdminMuted = muted
			if muted {
				s.view.Muted = true
			}
			s.tokenID = ""
			changes = append(changes, change{id, s.room, s.view.ParticipantID})
		}
	}
	v.mu.Unlock()
	failed := false
	for _, c := range changes {
		// The ordinary SFU permission updater includes camera/screenshare. For
		// mic-only modes revoke instead, then a fresh grant uses durable mute state.
		if v.canary != nil || v.regularAudioOnly() {
			if err := v.revoke(ctx, c.id); err != nil { failed = true }; continue
		}
		if err := v.transport.SetMicrophoneAllowed(ctx, c.room, c.participant, !muted); err != nil {
			failed = true
			_ = v.revoke(ctx, c.id)
		}
	}
	if failed {
		return errVoiceUnavailable
	}
	return nil
}
func (v *VoiceController) Invalidate(account int64, channel, session string, epoch int64) {
	v.mu.Lock()
	for id, s := range v.sessions {
		if s.cap.Subject != account || (channel != "" && s.view.ChannelID != channel) || (session != "" && (s.cap.SessionID != session || s.cap.SessionEpoch > epoch)) {
			continue
		}
		delete(v.sessions, id)
		if s.signalCancel != nil {
			s.signalCancel()
		}
		v.blocked[id] = voiceRevocation{s.room, s.view.ParticipantID}
	}
	v.mu.Unlock()
	select {
	case v.wake <- struct{}{}:
	default:
	}
}
func (v *VoiceController) markRevokedLocked(id string, predicate func(*voiceSession) bool) (voiceRevocation, bool) {
	s := v.sessions[id]
	if s == nil || (predicate != nil && !predicate(s)) {
		return voiceRevocation{}, false
	}
	delete(v.sessions, id)
	if s.signalCancel != nil {
		s.signalCancel()
	}
	r := voiceRevocation{s.room, s.view.ParticipantID}
	v.blocked[id] = r
	return r, true
}
func (v *VoiceController) completeRemoval(ctx context.Context, id string, r voiceRevocation) error {
	if err := v.transport.RemoveParticipant(ctx, r.room, r.participant); err != nil {
		return errVoiceUnavailable
	}
	v.mu.Lock()
	delete(v.blocked, id)
	v.mu.Unlock()
	return nil
}
func (v *VoiceController) revoke(ctx context.Context, id string) error {
	v.mu.Lock()
	r, ok := v.markRevokedLocked(id, nil)
	v.mu.Unlock()
	if !ok {
		return nil
	}
	return v.completeRemoval(ctx, id, r)
}

// AuthorizeSignal is used by the private SFU reverse proxy before every
// handshake. An expired/replayed/removed grant cannot create a new connection.
func (v *VoiceController) AuthorizeSignal(ctx context.Context, cap platform.Capability, ticket, token, clientID string, upgrade bool) (context.Context, func(), error) {
	claims, err := v.parse(token)
	if err != nil {
		return nil, nil, err
	}
	v.mu.Lock()
	var id string
	var s *voiceSession
	for key, candidate := range v.sessions {
		if candidate.view.ParticipantID == claims.Sub {
			id = key
			s = candidate
			break
		}
	}
	if v.ddnsFence!=nil || s == nil || !s.ready || !sameVoicePrincipal(s.cap, cap) || s.clientID != clientID || s.view.ParticipantID != claims.Sub || s.tokenID != claims.JTI || s.room != claims.Video.Room || !s.expires.After(v.now()) {
		v.mu.Unlock()
		return nil, nil, errVoiceDenied
	}
	channel := s.view.ChannelID
	v.mu.Unlock()
	if err = v.check(ctx, cap, ticket, channel); err != nil {
		v.revoke(ctx, id)
		return nil, nil, err
	}
	adminMuted, moderationErr := v.muted(ctx, channel, cap.Subject)
	if moderationErr != nil || !v.matchesPublication(claims.Video, adminMuted) {
		return nil, nil, errVoiceDenied
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.ddnsFence!=nil || v.sessions[id] != s || s.tokenID != claims.JTI || !s.expires.After(v.now()) || s.view.AdminMuted != adminMuted || !v.canaryAllowed(cap, channel) {
		return nil, nil, errVoiceDenied
	}
	s.cap = cap
	s.ticket = ticket
	if !upgrade {
		return ctx, v.trackVoiceDDNSSignalLocked(false,nil), nil
	}
	if s.signalCancel != nil {
		return nil, nil, errVoiceConflict
	}
	child, cancel := context.WithCancel(ctx)
	s.signalCancel = cancel
	s.signalVersion++
	version := s.signalVersion
	return child, v.trackVoiceDDNSSignalLocked(true,func(){
		cancel()
		if v.sessions[id] == s && s.signalVersion == version {
			s.signalCancel = nil
		}
	}), nil
}
func (v *VoiceController) Presence(ctx context.Context, cap platform.Capability, ticket, channel string) ([]VoicePresenceView, error) {
	if err := v.check(ctx, cap, ticket, channel); err != nil {
		return nil, err
	}
	active, err := v.transport.ActiveParticipants(ctx, v.room(channel))
	if err != nil {
		return nil, errVoiceUnavailable
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	result := []VoicePresenceView{}
	for _, s := range v.sessions {
		if s.ready && s.view.ChannelID == channel && s.expires.After(v.now()) {
			view := s.view
			result = append(result, VoicePresenceView{ChannelID: view.ChannelID, AccountID: view.AccountID, ParticipantID: view.ParticipantID, Muted: view.Muted, Deafened: view.Deafened, Connected: active[view.ParticipantID], AdminMuted: view.AdminMuted})
		}
	}
	return result, nil
}

// Reconcile is bounded by the configured admission capacity and uses current
// platform authorization. A stale/failed identity check closes signalling and
// requests actual participant removal, not just a UI flag.
func (v *VoiceController) Reconcile(ctx context.Context) {
	type check struct {
		id              string
		cap             platform.Capability
		ticket, channel string
		expires         time.Time
	}
	v.mu.Lock()
	checks := make([]check, 0, len(v.sessions))
	for id, s := range v.sessions {
		checks = append(checks, check{id, s.cap, s.ticket, s.view.ChannelID, s.expires})
	}
	retry := make(map[string]voiceRevocation, len(v.blocked))
	for id, r := range v.blocked {
		retry[id] = r
	}
	v.mu.Unlock()
	for id, r := range retry {
		if ctx.Err() != nil {
			return
		}
		if v.transport.RemoveParticipant(ctx, r.room, r.participant) == nil {
			v.mu.Lock()
			delete(v.blocked, id)
			v.mu.Unlock()
		}
	}
	for _, s := range checks {
		if ctx.Err() != nil {
			return
		}
		if !s.expires.After(v.now()) || v.check(ctx, s.cap, s.ticket, s.channel) != nil {
			// A heartbeat might have replaced a short-lived capability while a
			// remote check was in flight. Never revoke from an obsolete snapshot.
			v.mu.Lock()
			r, revoked := v.markRevokedLocked(s.id, func(current *voiceSession) bool {
				return current.ticket == s.ticket && current.expires.Equal(s.expires)
			})
			v.mu.Unlock()
			if revoked {
				_ = v.completeRemoval(ctx, s.id, r)
			}
		}
	}
}
func (v *VoiceController) Run(ctx context.Context) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			v.closeAll()
			return
		case <-ticker.C:
			v.Reconcile(ctx)
		case <-v.wake:
			v.Reconcile(ctx)
		}
	}
}

// Shutdown closes all signalling first, then attempts bounded private removal.
// A restarted messenger has no valid old sessions even if SFU is unavailable.
func (v *VoiceController) closeAll() {
	v.mu.Lock()
	ids := make([]string, 0, len(v.sessions))
	for id, s := range v.sessions {
		ids = append(ids, id)
		if s.signalCancel != nil {
			s.signalCancel()
		}
	}
	v.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, id := range ids {
		_ = v.revoke(ctx, id)
	}
	v.Reconcile(ctx)
}
func (v *VoiceController) String() string {
	return fmt.Sprintf("voice controller (scope-bound, rooms=%d, participants=%d)", v.maxRooms, v.maxParticipants)
}
