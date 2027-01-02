package messenger

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"phara/internal/platform"
)

type Introspector interface {
	Check(context.Context, string) (bool, error)
}
type RemoteIdentity struct {
	endpoint string
	origin   string
	secret   string
	client   *http.Client
}

func NewRemoteIdentity(origin string, secret []byte) (*RemoteIdentity, error) {
	endpoint, err := platform.InternalEndpoint(origin, "platform", "/internal/platform/introspect")
	if err != nil {
		return nil, err
	}
	if len(secret) != 32 {
		return nil, platform.ErrUnauthorized
	}
	return &RemoteIdentity{endpoint: endpoint, origin: origin, secret: base64.StdEncoding.EncodeToString(secret), client: platform.InternalClient(3 * time.Second)}, nil
}
func (i *RemoteIdentity) Check(ctx context.Context, ticket string) (bool, error) {
	body, err := json.Marshal(struct {
		Ticket string `json:"ticket"`
	}{ticket})
	if err != nil {
		return false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, i.endpoint, bytes.NewReader(body))
	if err != nil {
		return false, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+i.secret)
	response, err := i.client.Do(req)
	if err != nil {
		return false, err
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusNoContent:
		return true, nil
	case http.StatusUnauthorized:
		return false, nil
	default:
		return false, errors.New("identity facade unavailable")
	}
}

type Server struct {
	Store        Store
	Tickets      platform.Verifier
	Webhooks     platform.WebhookVerifier
	Identity     Introspector
	PublicOrigin string
	Hub          *MessageHub
	ReceiptKey   []byte
	Attachments  AttachmentSpace
	Voice        *VoiceController
	VoiceMedia   *LiveKitVoice
	Now          func() time.Time
	ordinaryDirectPresence *ordinaryDirectPresenceRuntime
	ordinaryChannelInfo *ordinaryChannelInfoRuntime
    prospectiveRing *prospectiveRingRuntime // intentionally nil in ordinary startup
	mentionRuntime *ordinaryMentionRuntime
	mentionSource *mentionReviewSendComposition
}

func (s Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}
func response(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func denied(w http.ResponseWriter) {
	response(w, http.StatusUnauthorized, map[string]string{"error": "messenger-session"})
}
func unavailable(w http.ResponseWriter) {
	response(w, http.StatusServiceUnavailable, map[string]string{"error": "messenger-unavailable"})
}

func (s Server) Handler() http.Handler {
	if s.Hub == nil {
		s.Hub = NewMessageHub()
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { response(w, http.StatusOK, map[string]bool{"ok": true}) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if s.Store.Ready(r.Context()) != nil {
			unavailable(w)
			return
		}
		response(w, http.StatusOK, map[string]bool{"ok": true})
	})
	mux.HandleFunc("GET /api/messenger/session", s.session)
	mux.HandleFunc("GET /api/messenger/v1/session", s.session)
	mux.HandleFunc("POST /internal/webhooks/v1/events", s.webhook)
	s.registerChannels(mux)
	s.registerOrdinaryChannelInfo(mux)
	if s.ordinaryDirectPresence != nil {
		mux.HandleFunc(directPresenceReviewPattern, s.ordinaryDirectPresenceHTTP)
		if s.ordinaryDirectPresence.members {
            mux.HandleFunc(membersPresenceReviewPattern,s.ordinaryMembersPresenceHTTP)
            mux.HandleFunc("GET "+ordinaryMembersLocalReadyPath,s.ordinaryMembersLocalReadyHTTP)
        }
	}
	s.registerMessages(mux)
	if s.mentionRuntime!=nil{mux.HandleFunc("GET "+ordinaryMentionReceiverPath,s.mentionReceiverReviewHTTP)}
	if s.mentionSource!=nil{mux.HandleFunc("GET /api/messenger/v1/mentions",s.ordinaryMentionInboxHTTP)}
	s.registerMessageActions(mux)
	s.registerDiscussionReview(mux)
	s.registerInteractions(mux)
	s.registerVoice(mux)
	s.registerVoiceSocial(mux)
	s.registerAdminOverview(mux)
	return mux
}
func (s Server) authorize(w http.ResponseWriter, r *http.Request) (platform.Capability, bool) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead || strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		origins := r.Header.Values("Origin")
		if s.PublicOrigin == "" || len(origins) != 1 || origins[0] != s.PublicOrigin {
			response(w, http.StatusForbidden, map[string]string{"error": "origin"})
			return platform.Capability{}, false
		}
	}
	values := r.Header.Values("X-Phara-Capability")
	if len(values) != 1 {
		denied(w)
		return platform.Capability{}, false
	}
	ticket := values[0]
	capability, err := s.Tickets.Verify(ticket, s.now())
	if err != nil || capability.ServerScope != s.Store.Scope {
		denied(w)
		return platform.Capability{}, false
	}
	bound := r.Header.Values("X-Phara-Account")
	if len(bound) > 1 || len(bound) == 1 && bound[0] != strconv.FormatInt(capability.Subject, 10) {
		denied(w)
		return platform.Capability{}, false
	}
	revoked, err := s.Store.Revoked(r.Context(), capability)
	if err != nil {
		unavailable(w)
		return platform.Capability{}, false
	}
	if revoked {
		denied(w)
		return platform.Capability{}, false
	}
	if s.Identity == nil {
		unavailable(w)
		return platform.Capability{}, false
	}
	valid, err := s.Identity.Check(r.Context(), ticket)
	if err != nil {
		unavailable(w)
		return platform.Capability{}, false
	}
	if !valid || capability.ExpiresAt <= s.now().Unix() {
		denied(w)
		return platform.Capability{}, false
	}
	return capability, true
}
func (s Server) session(w http.ResponseWriter, r *http.Request) {
	capability, ok := s.authorize(w, r)
	if !ok {
		return
	}
	capabilities := []string{"platform-session-v1", "webhook-v1", "channels-v1", "durable-chat-v1", "receipts-v1", "message-actions-v1", channelFilesCapability}
	if s.ordinaryDiscussionsReady(r.Context()) {
		capabilities = append(capabilities, discussionsReviewCapability)
	}
	if s.ordinaryChannelInfoReady(r.Context()) {
		capabilities = append(capabilities, "channel-favorites-v1", "channel-info-metadata-v1")
	}
	if s.ordinaryDirectPresenceReady(r.Context()) {
		capabilities = append(capabilities, ordinaryDirectReadCapability)
	}
	if s.ordinaryMembersPresenceReady(r.Context()) { capabilities=append(capabilities,ordinaryMembersReadCapability) }
	capabilities=append(capabilities,s.ordinaryMentionCapabilities(r.Context(),capability.Subject)...)
	if s.Attachments != nil {
		capabilities = append(capabilities, "message-attachments-v1", "message-images-v1")
	}
	if s.voiceAvailableFor(r.Context(),capability,r.Header.Get("X-Phara-Capability")) {
		capabilities = append(capabilities, "voice-v1")
		if !s.voiceSocialDisabled() { capabilities = append(capabilities, "voice-social-v1"); if s.prospectiveRing != nil && s.prospectiveRing.owner != nil { capabilities=append(capabilities,"voice-ring-dnd-v2") } }
	}
	response(w, http.StatusOK, struct {
		AccountID    int64    `json:"accountId"`
		ServerScope  string   `json:"serverScope"`
		Admin        bool     `json:"platformAdmin"`
		Capabilities []string `json:"capabilities"`
	}{capability.Subject, capability.ServerScope, capability.Has("platform:admin"), capabilities})
}
func (s Server) webhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, platform.MaxEventBytes))
	if err != nil {
		response(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "event-limit"})
		return
	}
	verified, err := s.Webhooks.Verify(r.Header, body, s.now())
	if err != nil {
		response(w, http.StatusUnauthorized, map[string]string{"error": "event-auth"})
		return
	}
	receipt, err := s.Store.Receive(r.Context(), verified, s.now())
	if errors.Is(err, platform.ErrEvent) {
		response(w, http.StatusConflict, map[string]string{"error": "event-conflict"})
		return
	}
	if err != nil {
		unavailable(w)
		return
	}
	if s.Hub != nil {
		switch verified.Event.Type {
		case "identity.session.revoked":
			var payload platform.SessionPayload
			if json.Unmarshal(verified.Event.Payload, &payload) == nil {
				s.Hub.WakeAccount(payload.AccountID)
			}
		case "identity.account.disabled":
			var payload platform.AccountPayload
			if json.Unmarshal(verified.Event.Payload, &payload) == nil {
				s.Hub.WakeAccount(payload.AccountID)
			}
		}
	}
	if s.Voice != nil && receipt.Applied {
		switch verified.Event.Type {
		case "identity.session.revoked":
			var payload platform.SessionPayload
			if json.Unmarshal(verified.Event.Payload, &payload) == nil {
				s.Voice.Invalidate(payload.AccountID, "", payload.SessionID, payload.SessionEpoch)
			}
		case "identity.account.disabled":
			var payload platform.AccountPayload
			if json.Unmarshal(verified.Event.Payload, &payload) == nil {
				s.Voice.Invalidate(payload.AccountID, "", "", 0)
			}
		}
	}
	response(w, http.StatusOK, receipt)
}
