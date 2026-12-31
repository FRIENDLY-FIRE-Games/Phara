package messenger

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"phara/internal/platform"
)

// A dedicated same-origin signaling socket for active voice participants. It
// is not the chat replay socket, never carries media or triggers a device.
// Construction of the mux creates one bounded hub for this server process.
// Explicit accepted canary calls have no optional ring/reaction/socket dispatch.
// Ordinary registration never selects the separate reviewed quiet protocol.
type voiceSocialServer struct {
	server      Server
	hub         *VoiceSocialHub
	quietReview voiceSocialQuietReview
}

func (s Server) registerVoiceSocial(mux *http.ServeMux) {
	x := voiceSocialServer{server: s, hub: NewVoiceSocialHub()}
	if ordinaryChannelMentionRuntimeApproved && s.channelMentionRuntimeReview != nil && s.channelMentionRuntimeReview.quietVoice != nil {
		x.quietReview = s.channelMentionRuntimeReview.quietVoice
	}
	mux.HandleFunc("GET "+voiceBase+"/voice/preferences", x.preferences)
	mux.HandleFunc("PUT "+voiceBase+"/voice/preferences", x.preferences)
	mux.HandleFunc("POST "+voiceBase+"/voice/{room}/ring/{accountId}", x.ring)
	mux.HandleFunc("POST "+voiceBase+"/voice/{room}/reaction", x.reaction)
	mux.HandleFunc("GET "+voiceBase+"/voice/events", x.socket)
}
func voiceSocialError(w http.ResponseWriter, err error, retry string) {
	switch {
	case errors.Is(err, errVoiceSocialRate):
		w.Header().Set("Retry-After", retry)
		response(w, http.StatusTooManyRequests, map[string]string{"error": "voice-social-rate"})
	case errors.Is(err, errChannelInput):
		channelError(w, err)
	default:
		voiceHTTPError(w, err)
	}
}
func (x voiceSocialServer) preferences(w http.ResponseWriter, r *http.Request) {
	cap, ok := x.server.channelRequest(w, r)
	if !ok {
		return
	}
	var p VoiceSocialPreferences
	var err error
	if r.Method == http.MethodPut {
		var input voiceSocialPreferenceInput
		if !readChannelJSON(w, r, &input, 4096) {
			return
		}
		p, err = x.server.Store.PutVoiceSocialPreferences(r.Context(), cap.Subject, input)
	} else {
		p, err = x.server.Store.VoiceSocialPreferences(r.Context(), cap.Subject)
	}
	if err != nil {
		voiceSocialError(w, err, "1")
		return
	}
	response(w, http.StatusOK, p)
}
func (x voiceSocialServer) current(w http.ResponseWriter, r *http.Request, cap platform.Capability, clientID string) (socialParticipant, bool) {
	if x.server.Voice == nil || x.server.voiceSocialDisabled() {
		voiceSocialError(w, errVoiceUnavailable, "1")
		return socialParticipant{}, false
	}
	x.hub.prune(x.server.Voice.socialActiveSessions())
	m, err := x.server.Voice.socialCurrent(r.Context(), cap, r.Header.Get("X-Phara-Capability"), r.PathValue("room"), clientID)
	if err != nil {
		voiceSocialError(w, err, "1")
		return socialParticipant{}, false
	}
	return m, true
}
func (x voiceSocialServer) ring(w http.ResponseWriter, r *http.Request) {
	cap, ok := x.server.channelRequest(w, r)
	if !ok {
		return
	}
	targetAccount, ok := accountPath(r)
	if !ok {
		voiceSocialError(w, errChannelInput, "1")
		return
	}
	var input struct {
		ClientID      string `json:"clientId"`
		RequestID     string `json:"requestId"`
		ParticipantID string `json:"participantId"`
	}
	if !readChannelJSON(w, r, &input, 512) {
		return
	}
	if !platform.ValidID(input.RequestID) || !validParticipantID(input.ParticipantID) {
		voiceSocialError(w, errChannelInput, "1")
		return
	}
	source, ok := x.current(w, r, cap, input.ClientID)
	if !ok {
		return
	}
	target, err := x.server.Voice.socialTarget(r.Context(), source, targetAccount, input.ParticipantID)
	if err != nil {
		voiceSocialError(w, err, "30")
		return
	}
	emit, expires, err := x.server.Store.reserveVoiceRing(r.Context(), source, target, input.RequestID)
	if err != nil {
		voiceSocialError(w, err, "30")
		return
	}
	if emit {
		if x.quietReview == nil {
			x.hub.ring(source, target, input.RequestID, expires, x.server.now())
		} else if sub, dispatch, allowed := x.quietReview.reserve(r.Context(), target); allowed {
			x.hub.ringBound(source, target, input.RequestID, expires, x.server.now(), sub, dispatch)
		}
	}
	// Suppressed, duplicate and accepted requests have the identical response.
	// Do not reveal recipient's private DND/ignore state or whether sound played.
	response(w, http.StatusAccepted, map[string]bool{"accepted": true})
}
func (x voiceSocialServer) reaction(w http.ResponseWriter, r *http.Request) {
	cap, ok := x.server.channelRequest(w, r)
	if !ok {
		return
	}
	var input struct {
		ClientID       string `json:"clientId"`
		RequestID      string `json:"requestId"`
		Emoji          string `json:"emoji"`
		ClientSequence int64  `json:"clientSequence"`
	}
	if !readChannelJSON(w, r, &input, 1024) {
		return
	}
	if !platform.ValidID(input.RequestID) || input.ClientSequence <= 0 || input.ClientSequence > socialMaxSequence || input.Emoji == "" || strings.TrimSpace(input.Emoji) != input.Emoji {
		voiceSocialError(w, errChannelInput, "1")
		return
	}
	source, ok := x.current(w, r, cap, input.ClientID)
	if !ok {
		return
	}
	if err := validateChannelEmoji(r.Context(), x.server.channelIdentity(), input.Emoji); err != nil {
		voiceSocialError(w, err, "1")
		return
	}
	// A custom emoji identity lookup may outlive membership; recheck source
	// again before publication. Socket writer checks everything at consumption.
	current, err := x.server.Voice.socialCurrent(r.Context(), cap, r.Header.Get("X-Phara-Capability"), source.id, input.ClientID)
	if err != nil || current != source {
		if err == nil {
			err = errVoiceDenied
		}
		voiceSocialError(w, err, "1")
		return
	}
	if err = x.hub.reaction(source, input.RequestID, input.ClientSequence, input.Emoji, x.server.now()); err != nil {
		voiceSocialError(w, err, "1")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

type voiceSocialSubscribe struct {
	Type      string `json:"type"`
	Version   int    `json:"version"`
	SessionID string `json:"sessionId"`
	ClientID  string `json:"clientId"`
	AccountID int64  `json:"accountId"`
}

func (x voiceSocialServer) socket(w http.ResponseWriter, r *http.Request) {
	s := x.server
	cap, ok := s.authorize(w, r)
	if !ok {
		return
	}
	if s.Voice == nil || s.voiceSocialDisabled() {
		voiceSocialError(w, errVoiceUnavailable, "1")
		return
	}
	slot, ok := s.Hub.reserveSocket(cap.Subject)
	if !ok {
		w.Header().Set("Retry-After", "5")
		response(w, http.StatusTooManyRequests, map[string]string{"error": "connection-limit"})
		return
	}
	defer s.Hub.Unsubscribe(slot)
	upgrader := websocket.Upgrader{HandshakeTimeout: 5 * time.Second, ReadBufferSize: 2048, WriteBufferSize: 2048, EnableCompression: false, CheckOrigin: func(req *http.Request) bool {
		return req.Header.Get("Origin") == s.PublicOrigin && s.PublicOrigin != ""
	}}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(2048)
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	kind, raw, err := conn.ReadMessage()
	var in voiceSocialSubscribe
	version := 1
	if x.quietReview != nil {
		version = 2
	}
	if err != nil || kind != websocket.TextMessage || !platform.DecodeStrictJSON(raw, &in) || in.Type != "subscribe" || in.Version != version || in.AccountID != cap.Subject || !validVoiceClientID(in.SessionID) || !validVoiceClientID(in.ClientID) {
		closeSocket(conn, websocket.ClosePolicyViolation, "subscribe")
		return
	}
	ticket := r.Header.Get("X-Phara-Capability")
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	member, err := s.Voice.socialCurrent(ctx, cap, ticket, in.SessionID, in.ClientID)
	if err != nil {
		closeSocket(conn, wsMembership, "voice session")
		return
	}
	x.hub.prune(s.Voice.socialActiveSessions())
	sub, next, err := x.hub.subscribe(member)
	if err != nil {
		closeSocket(conn, websocket.CloseTryAgainLater, "social connection")
		return
	}
	defer x.hub.unsubscribe(sub)
	ready := map[string]any{"type": "ready", "channelId": member.channel, "nextReactionSequence": next}
	var quietPeer voiceSocialQuietPeer
	if x.quietReview != nil {
		quietPeer, err = x.quietReview.bind(ctx, sub, cap, ticket)
		if err != nil {
			closeSocket(conn, websocket.ClosePolicyViolation, "quiet receiver unavailable")
			return
		}
		defer quietPeer.close()
		global, own := quietPeer.generations()
		ready["quietProtocol"] = "quiet-v2"
		ready["globalGeneration"] = global
		ready["ownGeneration"] = own
	}
	if err = writeSocket(conn, ready); err != nil {
		return
	}
	_ = conn.SetReadDeadline(time.Now().Add(35 * time.Second))
	conn.SetPongHandler(func(string) error { return conn.SetReadDeadline(time.Now().Add(35 * time.Second)) })
	readDone := make(chan struct{})
	var quietAcks chan voiceSocialQuietAck
	interval := 2 * time.Second
	if quietPeer == nil {
		go func() { defer close(readDone); _, _, _ = conn.ReadMessage() }()
	} else {
		interval = 150 * time.Millisecond
		quietAcks = make(chan voiceSocialQuietAck, 1)
		go func() {
			defer close(readDone)
			for {
				kind, data, e := conn.ReadMessage()
				if e != nil {
					return
				}
				var ack voiceSocialQuietAck
				if kind != websocket.TextMessage || !platform.DecodeStrictJSON(data, &ack) || ack.Type != "fence.ack" || !platform.ValidID(ack.EventID) || !platform.ValidID(ack.Nonce) {
					return
				}
				select {
				case quietAcks <- ack:
				case <-ctx.Done():
					return
				}
			}
		}()
	}
	poll := time.NewTicker(interval)
	defer poll.Stop()
	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	expiry := time.NewTimer(max(time.Until(time.Unix(cap.ExpiresAt, 0)), time.Millisecond))
	defer expiry.Stop()
	checkViewer := func() bool {
		current, e := s.Voice.socialCurrent(ctx, cap, ticket, member.id, in.ClientID)
		return e == nil && current == member
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-readDone:
			return
		case <-sub.done:
			closeSocket(conn, wsMembership, "voice session")
			return
		case <-expiry.C:
			closeSocket(conn, wsRenew, "renew")
			return
		case <-ping.C:
			if conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(2*time.Second)) != nil {
				return
			}
		case ack := <-quietAcks:
			if quietPeer == nil || !checkViewer() || !quietPeer.ack(ctx, ack.EventID, ack.Nonce) {
				return
			}
		case <-poll.C:
			if !checkViewer() {
				closeSocket(conn, wsMembership, "voice session")
				return
			}
			x.hub.prune(s.Voice.socialActiveSessions())
			if quietPeer != nil && !quietPeer.poll(ctx, func(frame any) error { return writeSocket(conn, frame) }) {
				return
			}
		case envelope := <-sub.queue:
			var quietDeadline time.Time
			if !x.hub.deliverable(sub, envelope, s.now()) {
				continue
			}
			if !checkViewer() {
				closeSocket(conn, wsMembership, "voice session")
				return
			}
			// Both source and viewer must still be the same active, scope-authorized
			// participants. Revoked/replaced sessions' queued emoji/rings are dropped.
			source, e := s.Voice.socialByID(ctx, envelope.source.id)
			if e != nil || source != envelope.source {
				continue
			}
			if envelope.event.Type == "voice.ring" {
				p, e := s.Store.VoiceSocialPreferences(ctx, member.account)
				if e != nil || !p.permits(source.account) {
					continue
				}
				if quietPeer != nil {
					// Provider/claim waits can outlive membership, DND or the
					// transient event. Recheck current source/viewer and queue
					// immediately before and after the independent local claim.
					recheck := func() bool {
						if !checkViewer() || !x.hub.deliverable(sub, envelope, s.now()) {
							return false
						}
						a, e := s.Voice.socialByID(ctx, envelope.source.id)
						if e != nil || a != envelope.source {
							return false
						}
						prefs, e := s.Store.VoiceSocialPreferences(ctx, member.account)
						return e == nil && prefs.permits(a.account)
					}
					if !platform.ValidID(envelope.quietDispatch) {
						continue
					}
					deadline, claimed := quietPeer.claim(ctx, envelope.quietDispatch, recheck)
					if !claimed || !recheck() || !s.now().Before(deadline) {
						continue
					}
					quietDeadline = deadline

					global, own := quietPeer.generations()
					envelope.event.QuietGlobalGeneration = &global
					envelope.event.QuietOwnGeneration = &own
				}
			}
			if !x.hub.deliverable(sub, envelope, s.now()) {
				continue
			}
			if !quietDeadline.IsZero() && !s.now().Before(quietDeadline) {
				continue
			}
			if err = writeSocket(conn, envelope.event); err != nil {
				return
			}
		}
	}
}
