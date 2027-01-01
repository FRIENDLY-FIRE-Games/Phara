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
// Own preference routes remain available; the future authoritative DND policy
// is separate and ordinary behavior is unchanged.
type voiceSocialServer struct {
	server Server
	hub    *VoiceSocialHub
}

func (s Server) registerVoiceSocial(mux *http.ServeMux) {
	x := voiceSocialServer{server: s, hub: NewVoiceSocialHub()}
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
	emit, expires, policyVersion, err := x.server.Store.reserveVoiceRing(r.Context(), source, target, input.RequestID)
	if err != nil {
		voiceSocialError(w, err, "30")
		return
	}
	if emit {
		x.hub.ring(source, target, input.RequestID, policyVersion, expires, x.server.now())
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
    PresenceHandle string `json:"presenceHandle,omitempty"`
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
	if err != nil || kind != websocket.TextMessage || !platform.DecodeStrictJSON(raw, &in) || in.Type != "subscribe" || (in.Version != 1 && in.Version != 2 || in.Version == 1 && in.PresenceHandle != "" || in.Version == 2 && (s.prospectiveRing == nil || !validRingPresenceHandle(in.PresenceHandle))) || in.AccountID != cap.Subject || !validVoiceClientID(in.SessionID) || !validVoiceClientID(in.ClientID) {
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
	if err = writeSocket(conn, map[string]any{"type": "ready", "channelId": member.channel, "nextReactionSequence": next}); err != nil {
		return
	}
	_ = conn.SetReadDeadline(time.Now().Add(35 * time.Second))
	conn.SetPongHandler(func(string) error { return conn.SetReadDeadline(time.Now().Add(35 * time.Second)) })
	var readDone <-chan struct{}
    var inbox ringReceiverSocketInbox
    connection := ""
    if in.Version == 2 {
        inbox = startRingReceiverSocketReader(conn)
        readDone = inbox.done
        connection = platform.RandomID()
    } else {
        done:=make(chan struct{})
        readDone=done
        go func(){defer close(done);_,_,_=conn.ReadMessage()}()
    }
    poll := time.NewTicker(2 * time.Second)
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
		case <-inbox.frames:
            return // unexpected application frame outside pending v2 exchange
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
		case <-poll.C:
			if !checkViewer() {
				closeSocket(conn, wsMembership, "voice session")
				return
			}
			x.hub.prune(s.Voice.socialActiveSessions())
		case envelope := <-sub.queue:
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
                if s.prospectiveRing!=nil {
                    if in.Version==2 && !s.prospectiveRing.deliver(ctx,s,x.hub,sub,cap,ticket,in.ClientID,in.PresenceHandle,connection,envelope,conn,inbox){return}
                    continue // no v1 ring fallback after prospective cutover
                }
				if envelope.event.PolicyVersion == nil {
					continue
				}
				err = s.Store.deliverVoiceRing(ctx, member.account, source.account, *envelope.event.PolicyVersion, envelope.event.ExpiresAt, func(deadline time.Time) error {
					if !x.hub.deliverable(sub, envelope, s.now()) || ctx.Err() != nil {
						return nil
					}
					if e := conn.SetWriteDeadline(deadline); e != nil {
						return e
					}
					return conn.WriteJSON(envelope.event)
				})
				if err != nil {
					return
				}
				continue
			}
			if !x.hub.deliverable(sub, envelope, s.now()) {
				continue
			}
			if err = writeSocket(conn, envelope.event); err != nil {
				return
			}
		}
	}
}
