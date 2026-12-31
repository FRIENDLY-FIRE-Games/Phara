package messenger

import (
	"context"
	"strings"
	"sync"
	"time"

	"phara/internal/platform"
)

const (
	voiceReactionTTL       = time.Second
	maxSocialSubscriptions = 320
	maxSocialPending       = 16
	socialMaxSequence      = int64(9007199254740991)
)

// Only internal opaque voice-session IDs are retained here. The public event
// carries the independently generated participant tile ID, never session/client
// IDs, capability tickets, SFU tokens or device information.
type socialParticipant struct {
	id, channel, participant string
	account                  int64
}
type VoiceSocialEvent struct {
	Type                  string    `json:"type"`
	ChannelID             string    `json:"channelId"`
	ParticipantID         string    `json:"participantId"`
	AccountID             int64     `json:"accountId"`
	Sequence              int64     `json:"sequence"`
	ExpiresAt             time.Time `json:"expiresAt"`
	Emoji                 string    `json:"emoji,omitempty"`
	RingID                string    `json:"ringId,omitempty"`
	QuietGlobalGeneration *int64    `json:"quietGlobalGeneration,omitempty"`
	QuietOwnGeneration    *int64    `json:"quietOwnGeneration,omitempty"`
}
type socialEnvelope struct {
	event          VoiceSocialEvent
	source, target socialParticipant
	quietDispatch  string
}
type voiceSocialSubscription struct {
	member       socialParticipant
	queue        chan socialEnvelope
	done         chan struct{}
	ringSequence int64 // private target-connection stream, not room reaction sequence
}
type voiceSocialRoom struct {
	sequence int64
	subs     map[string]*voiceSocialSubscription
	latest   map[string]int64
}
type reactionWatermark struct {
	sequence         int64
	requestID, emoji string
	participant      string
	account          int64
}
type reactionRate struct {
	tokens float64
	at     time.Time
}

// Voice social signaling is transient and bounded, separate from durable chat
// replay and SFU streams. One process owns the G/H voice sessions. Restart
// invalidates all sessions, subscriptions and reaction watermarks.
type VoiceSocialHub struct {
	mu         sync.Mutex
	rooms      map[string]*voiceSocialRoom
	subs       map[string]*voiceSocialSubscription
	watermarks map[string]reactionWatermark
	rates      map[int64]reactionRate
}

func NewVoiceSocialHub() *VoiceSocialHub {
	return &VoiceSocialHub{rooms: map[string]*voiceSocialRoom{}, subs: map[string]*voiceSocialSubscription{}, watermarks: map[string]reactionWatermark{}, rates: map[int64]reactionRate{}}
}
func validParticipantID(id string) bool {
	return strings.HasPrefix(id, "p-") && validVoiceClientID(strings.TrimPrefix(id, "p-"))
}

// Verify the caller's exact current tab/session AND actual connected SFU
// participant. A pending token grant or stale presence snapshot is insufficient.
func (v *VoiceController) socialCurrent(ctx context.Context, cap platform.Capability, ticket, id, clientID string) (socialParticipant, error) {
	if !validVoiceClientID(id) || !validVoiceClientID(clientID) {
		return socialParticipant{}, errVoiceDenied
	}
	v.mu.Lock()
	s, e := v.sessionFor(cap, id, clientID)
	if e != nil {
		v.mu.Unlock()
		return socialParticipant{}, e
	}
	view := s.view
	room := s.room
	v.mu.Unlock()
	if e = v.check(ctx, cap, ticket, view.ChannelID); e != nil {
		return socialParticipant{}, e
	}
	active, e := v.transport.ActiveParticipants(ctx, room)
	if e != nil {
		return socialParticipant{}, errVoiceUnavailable
	}
	if !active[view.ParticipantID] {
		return socialParticipant{}, errVoiceDenied
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	current, e := v.sessionFor(cap, id, clientID)
	if e != nil || current != s || current.view.ChannelID != view.ChannelID || current.view.ParticipantID != view.ParticipantID {
		return socialParticipant{}, errVoiceDenied
	}
	return socialParticipant{id, view.ChannelID, view.ParticipantID, view.AccountID}, nil
}
func (v *VoiceController) socialByID(ctx context.Context, id string) (socialParticipant, error) {
	v.mu.Lock()
	s := v.sessions[id]
	if s == nil {
		v.mu.Unlock()
		return socialParticipant{}, errVoiceDenied
	}
	cap, ticket, clientID := s.cap, s.ticket, s.clientID
	v.mu.Unlock()
	return v.socialCurrent(ctx, cap, ticket, id, clientID)
}
func (v *VoiceController) socialTarget(ctx context.Context, source socialParticipant, targetAccount int64, participantID string) (socialParticipant, error) {
	if targetAccount <= 0 || targetAccount == source.account || !validParticipantID(participantID) {
		return socialParticipant{}, errVoiceDenied
	}
	v.mu.Lock()
	var id string
	for key, s := range v.sessions {
		if s.view.ChannelID == source.channel && s.view.AccountID == targetAccount && s.view.ParticipantID == participantID {
			if id != "" {
				v.mu.Unlock()
				return socialParticipant{}, errVoiceDenied
			}
			id = key
		}
	}
	v.mu.Unlock()
	if id == "" {
		return socialParticipant{}, errVoiceDenied
	}
	target, e := v.socialByID(ctx, id)
	if e != nil {
		return socialParticipant{}, e
	}
	if target.account != targetAccount || target.participant != participantID || target.channel != source.channel || target.id == source.id {
		return socialParticipant{}, errVoiceDenied
	}
	return target, nil
}
func (v *VoiceController) socialActiveSessions() map[string]int64 {
	v.mu.Lock()
	defer v.mu.Unlock()
	out := map[string]int64{}
	for id, s := range v.sessions {
		if s.ready && s.expires.After(v.now()) {
			out[id] = s.view.AccountID
		}
	}
	return out
}
func (h *VoiceSocialHub) prune(active map[string]int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	accounts := map[int64]bool{}
	for _, account := range active {
		accounts[account] = true
	}
	for id, sub := range h.subs {
		if active[id] != sub.member.account {
			h.removeLocked(sub)
		}
	}
	for id, w := range h.watermarks {
		if active[id] != w.account {
			delete(h.watermarks, id)
		}
	}
	for _, room := range h.rooms {
		for id := range room.latest {
			if _, ok := active[id]; !ok {
				delete(room.latest, id)
			}
		}
	}
	for id := range h.rates {
		if !accounts[id] {
			delete(h.rates, id)
		}
	}
}
func (h *VoiceSocialHub) subscribe(member socialParticipant) (*voiceSocialSubscription, int64, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.subs) >= maxSocialSubscriptions || h.subs[member.id] != nil {
		return nil, 0, errVoiceConflict
	}
	r := h.rooms[member.channel]
	if r == nil {
		r = &voiceSocialRoom{subs: map[string]*voiceSocialSubscription{}, latest: map[string]int64{}}
		h.rooms[member.channel] = r
	}
	sub := &voiceSocialSubscription{member: member, queue: make(chan socialEnvelope, maxSocialPending), done: make(chan struct{})}
	r.subs[member.id] = sub
	h.subs[member.id] = sub
	return sub, h.watermarks[member.id].sequence + 1, nil
}
func (h *VoiceSocialHub) removeLocked(sub *voiceSocialSubscription) {
	if h.subs[sub.member.id] != sub {
		return
	}
	delete(h.subs, sub.member.id)
	close(sub.done)
	if r := h.rooms[sub.member.channel]; r != nil {
		delete(r.subs, sub.member.id)
		if len(r.subs) == 0 {
			delete(h.rooms, sub.member.channel)
		}
	}
}
func (h *VoiceSocialHub) unsubscribe(sub *voiceSocialSubscription) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.removeLocked(sub)
}
func (h *VoiceSocialHub) allowReactionLocked(account int64, now time.Time) bool {
	r, ok := h.rates[account]
	if !ok {
		r = reactionRate{tokens: 4, at: now}
	}
	r.tokens = min(4, r.tokens+max(0, now.Sub(r.at).Seconds()*4))
	r.at = now
	allowed := r.tokens >= 1
	if allowed {
		r.tokens--
	}
	h.rates[account] = r
	return allowed
}
func (h *VoiceSocialHub) nextRoomEvent(r *voiceSocialRoom) int64 {
	if r.sequence >= socialMaxSequence {
		return 0
	}
	r.sequence++
	return r.sequence
}
func enqueueSocial(sub *voiceSocialSubscription, event socialEnvelope) {
	select {
	case sub.queue <- event:
	default: /* transient, never block or resurrect expired data */
	}
}
func (h *VoiceSocialHub) reaction(source socialParticipant, requestID string, clientSequence int64, emoji string, now time.Time) error {
	if !platform.ValidID(requestID) || clientSequence <= 0 || clientSequence > socialMaxSequence || emoji == "" {
		return errChannelInput
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	w := h.watermarks[source.id]
	if w.sequence > 0 && w.participant != source.participant {
		return errVoiceDenied
	}
	if clientSequence < w.sequence {
		return nil
	}
	if clientSequence == w.sequence {
		if w.requestID != requestID || w.emoji != emoji {
			return errVoiceConflict
		}
		return nil
	}
	if len(h.watermarks) >= maxSocialSubscriptions && w.sequence == 0 {
		return errVoiceLimit
	}
	if !h.allowReactionLocked(source.account, now) {
		return errVoiceSocialRate
	}
	// Highest client sequence survives socket reconnect and emoji expiry for the
	// whole actual voice session. An old request can never recreate a reaction.
	h.watermarks[source.id] = reactionWatermark{clientSequence, requestID, emoji, source.participant, source.account}
	r := h.rooms[source.channel]
	if r == nil {
		return nil
	}
	seq := h.nextRoomEvent(r)
	if seq == 0 {
		return errVoiceLimit
	}
	r.latest[source.id] = seq
	event := socialEnvelope{source: source, event: VoiceSocialEvent{Type: "voice.reaction", ChannelID: source.channel, ParticipantID: source.participant, AccountID: source.account, Sequence: seq, ExpiresAt: now.Add(voiceReactionTTL).UTC(), Emoji: emoji}}
	for _, sub := range r.subs {
		enqueueSocial(sub, event)
	}
	return nil
}
func (h *VoiceSocialHub) ring(source, target socialParticipant, requestID string, expires, now time.Time) {
	h.ringBound(source, target, requestID, expires, now, nil, "")
}
func (h *VoiceSocialHub) ringBound(source, target socialParticipant, requestID string, expires, now time.Time, expected *voiceSocialSubscription, dispatch string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	sub := h.subs[target.id]
	if sub == nil || sub.member != target || source.channel != target.channel || !expires.After(now) || expected == nil && dispatch != "" || expected != nil && (sub != expected || !platform.ValidID(dispatch)) {
		return
	}
	if sub.ringSequence >= socialMaxSequence {
		return
	}
	sub.ringSequence++
	// A targeted ring must not create visible gaps in the room emoji sequence.
	enqueueSocial(sub, socialEnvelope{source: source, target: target, quietDispatch: dispatch, event: VoiceSocialEvent{Type: "voice.ring", ChannelID: source.channel, ParticipantID: source.participant, AccountID: source.account, Sequence: sub.ringSequence, ExpiresAt: expires.UTC(), RingID: requestID}})
}
func (h *VoiceSocialHub) deliverable(sub *voiceSocialSubscription, event socialEnvelope, now time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.subs[sub.member.id] != sub || !event.event.ExpiresAt.After(now) || sub.member.channel != event.source.channel || event.event.ChannelID != sub.member.channel {
		return false
	}
	r := h.rooms[sub.member.channel]
	if r == nil {
		return false
	}
	switch event.event.Type {
	case "voice.ring":
		return event.target == sub.member
	case "voice.reaction":
		return r.latest[event.source.id] == event.event.Sequence
	default:
		return false
	}
}
