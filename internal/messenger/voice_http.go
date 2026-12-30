package messenger

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"phara/internal/platform"
)

const voiceBase = "/api/messenger/v1"

// AuthorizeVoice uses only messenger's own membership store and the existing
// platform capability/introspection facade. Workspace SQL is never accessed.
func (s Server) AuthorizeVoice(ctx context.Context, cap platform.Capability, ticket, channel string) error {
	verified, e := s.Tickets.Verify(ticket, s.now())
	if e != nil || !sameVoicePrincipal(verified, cap) || verified.ServerScope != s.Store.Scope {
		return errVoiceDenied
	}
	revoked, e := s.Store.Revoked(ctx, verified)
	if e != nil {
		return errVoiceUnavailable
	}
	if revoked {
		return errVoiceDenied
	}
	if s.Identity == nil {
		return errVoiceUnavailable
	}
	valid, e := s.Identity.Check(ctx, ticket)
	if e != nil {
		return errVoiceUnavailable
	}
	if !valid {
		return errVoiceDenied
	}
	c, e := s.Store.Channel(ctx, cap.Subject, channel)
	if errors.Is(e, errChannelNotFound) || errors.Is(e, errChannelForbidden) {
		return errVoiceDenied
	}
	if e != nil {
		return errVoiceUnavailable
	}
	if !c.Member || c.Kind != "voice" {
		return errVoiceDenied
	}
	return nil
}
func voiceHTTPError(w http.ResponseWriter, e error) {
	switch {
	case errors.Is(e, errVoiceDenied):
		response(w, http.StatusNotFound, map[string]string{"error": "voice-not-found"})
	case errors.Is(e, errVoiceConflict):
		response(w, http.StatusConflict, map[string]string{"error": "voice-session-conflict"})
	case errors.Is(e, errVoiceLimit):
		response(w, http.StatusTooManyRequests, map[string]string{"error": "voice-capacity"})
	default:
		response(w, http.StatusServiceUnavailable, map[string]string{"error": "voice-unavailable"})
	}
}
func (s Server) registerVoice(mux *http.ServeMux) {
	mux.HandleFunc("GET "+voiceBase+"/voice/status", s.voiceStatus)
	mux.HandleFunc("POST "+voiceBase+"/channels/{id}/voice/join", s.voiceJoin)
	mux.HandleFunc("GET "+voiceBase+"/channels/{id}/voice/presence", s.voicePresence)
	mux.HandleFunc("PUT "+voiceBase+"/channels/{id}/voice/members/{accountId}/moderation", s.voiceModerate)
	mux.HandleFunc("PUT "+voiceBase+"/voice/{room}/state", s.voiceHeartbeat)
	mux.HandleFunc("POST "+voiceBase+"/voice/{room}/leave", s.voiceLeave)
	mux.HandleFunc("POST "+voiceBase+"/voice/{room}/validate", s.voiceValidate)
	mux.HandleFunc("GET "+voiceBase+"/voice/signal/rtc", s.voiceSignal)
	mux.HandleFunc("GET "+voiceBase+"/voice/signal/rtc/validate", s.voiceSignal)
	mux.HandleFunc("GET "+voiceBase+"/voice/signal/rtc/v1", s.voiceSignal)
	mux.HandleFunc("GET "+voiceBase+"/voice/signal/rtc/v1/validate", s.voiceSignal)
}
func (s Server) voiceStatus(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.channelRequest(w, r)
	if !ok { return }
	response(w, http.StatusOK, map[string]bool{"enabled": s.voiceAvailableFor(r.Context(),cap,r.Header.Get("X-Phara-Capability"))})
}
func (s Server) voiceJoin(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.channelRequest(w, r)
	if !ok {
		return
	}
	if s.Voice == nil || s.VoiceMedia == nil {
		voiceHTTPError(w, errVoiceUnavailable)
		return
	}
	var in struct {
		ClientID string `json:"clientId"`
	}
	if !readChannelJSON(w, r, &in, 256) {
		return
	}
	target, e := url.Parse(s.PublicOrigin)
	if e != nil || target.Host == "" || (target.Scheme != "https" && !(target.Scheme == "http" && (target.Hostname() == "localhost" || target.Hostname() == "127.0.0.1"))) {
		voiceHTTPError(w, errVoiceUnavailable)
		return
	}
	if target.Scheme == "https" {
		target.Scheme = "wss"
	} else {
		target.Scheme = "ws"
	}
	target.Path = voiceBase + "/voice/signal"
	target.RawQuery = ""
	target.Fragment = ""
	joined, e := s.Voice.Join(r.Context(), cap, r.Header.Get("X-Phara-Capability"), r.PathValue("id"), in.ClientID)
	if e != nil {
		voiceHTTPError(w, e)
		return
	}
	response(w, http.StatusOK, struct {
		VoiceJoinResult
		SignalURL string `json:"signalUrl"`
	}{joined, target.String()})
}
func (s Server) voicePresence(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.channelRequest(w, r)
	if !ok {
		return
	}
	if s.Voice == nil {
		voiceHTTPError(w, errVoiceUnavailable)
		return
	}
	people, e := s.Voice.Presence(r.Context(), cap, r.Header.Get("X-Phara-Capability"), r.PathValue("id"))
	if e != nil {
		voiceHTTPError(w, e)
		return
	}
	response(w, http.StatusOK, map[string]any{"participants": people})
}
func (s Server) voiceHeartbeat(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.channelRequest(w, r)
	if !ok {
		return
	}
	if s.Voice == nil {
		voiceHTTPError(w, errVoiceUnavailable)
		return
	}
	var in struct {
		ClientID string `json:"clientId"`
		Muted    *bool  `json:"muted"`
		Deafened *bool  `json:"deafened"`
	}
	if !readChannelJSON(w, r, &in, 256) {
		return
	}
	if in.Muted == nil || in.Deafened == nil {
		channelError(w, errChannelInput)
		return
	}
	view, e := s.Voice.Heartbeat(r.Context(), cap, r.Header.Get("X-Phara-Capability"), r.PathValue("room"), in.ClientID, *in.Muted, *in.Deafened)
	if e != nil {
		voiceHTTPError(w, e)
		return
	}
	response(w, http.StatusOK, view)
}
func (s Server) voiceLeave(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.channelRequest(w, r)
	if !ok {
		return
	}
	if s.Voice == nil {
		voiceHTTPError(w, errVoiceUnavailable)
		return
	}
	var in struct {
		ClientID string `json:"clientId"`
	}
	if !readChannelJSON(w, r, &in, 256) {
		return
	}
	if e := s.Voice.Leave(r.Context(), cap, r.PathValue("room"), in.ClientID); e != nil {
		voiceHTTPError(w, e)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

// Browser WebSocket uses the existing gateway cookie to receive a fresh
// capability; the SFU bearer alone never authorizes a handshake. Only two
// known SDK signalling GET routes are forwarded to the private connector.
func (s Server) voiceSignal(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.authorize(w, r)
	if !ok {
		return
	}
	if s.Voice == nil || s.VoiceMedia == nil {
		voiceHTTPError(w, errVoiceUnavailable)
		return
	}
	if len(r.URL.RawQuery) > 16384 {
		voiceHTTPError(w, errVoiceDenied)
		return
	}
	q, e := url.ParseQuery(r.URL.RawQuery)
	if e != nil || len(q["access_token"]) != 1 || len(q["phara_client_id"]) != 1 || !validVoiceClientID(q.Get("phara_client_id")) {
		voiceHTTPError(w, errVoiceDenied)
		return
	}
	allowed := map[string]bool{"access_token": true, "phara_client_id": true, "protocol": true, "auto_subscribe": true, "adaptive_stream": true, "sdk": true, "version": true, "reconnect": true, "sid": true, "os": true, "os_version": true, "device_model": true, "browser": true, "browser_version": true, "network": true, "reconnect_reason": true, "client_protocol": true, "disable_ice_lite": true, "subscriber_allow_pause": true, "last_pong_timestamp": true, "join_request": true}
	for k, values := range q {
		limit := 256
		if k == "access_token" {
			limit = 4096
		} else if k == "join_request" {
			limit = 12000
		}
		if !allowed[k] || len(values) != 1 || len(values[0]) > limit {
			voiceHTTPError(w, errVoiceDenied)
			return
		}
	}
	upgrade := strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
	targetPath := strings.TrimPrefix(r.URL.Path, voiceBase+"/voice/signal")
	switch targetPath {
	case "/rtc", "/rtc/v1":
		if !upgrade {
			voiceHTTPError(w, errVoiceDenied)
			return
		}
	case "/rtc/validate", "/rtc/v1/validate":
		if upgrade {
			voiceHTTPError(w, errVoiceDenied)
			return
		}
	default:
		voiceHTTPError(w, errVoiceDenied)
		return
	}
	ctx, release, e := s.Voice.AuthorizeSignal(r.Context(), cap, r.Header.Get("X-Phara-Capability"), q.Get("access_token"), q.Get("phara_client_id"), upgrade)
	if e != nil {
		voiceHTTPError(w, e)
		return
	}
	defer release()
	proxy := newVoiceProxy(s.VoiceMedia.endpoint, targetPath)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	proxy.ServeHTTP(w, r.WithContext(ctx))
}
func newVoiceProxy(target *url.URL, targetPath string) *httputil.ReverseProxy {
	transport := &http.Transport{Proxy: nil, DialContext: (&net.Dialer{Timeout: 4 * time.Second}).DialContext, ResponseHeaderTimeout: 8 * time.Second, MaxIdleConnsPerHost: 4, DisableKeepAlives: true}
	return &httputil.ReverseProxy{Transport: transport, ErrorLog: log.New(io.Discard, "", 0), Rewrite: func(pr *httputil.ProxyRequest) {
		pr.SetURL(target)
		pr.Out.URL.Path = targetPath
		pr.Out.URL.RawPath = ""
		query := pr.In.URL.Query()
		query.Del("phara_client_id")
		pr.Out.URL.RawQuery = query.Encode()
		pr.Out.Host = target.Host
		for _, header := range []string{"Cookie", "Authorization", "X-Phara-Capability", "X-Phara-Gateway-Key", "X-Phara-Account", "Referer", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto"} {
			pr.Out.Header.Del(header)
		}
	}, ModifyResponse: func(r *http.Response) error {
		if r.StatusCode >= 300 && r.StatusCode < 400 {
			return errVoiceUnavailable
		}
		r.Header.Del("Set-Cookie")
		r.Header.Del("Authorization")
		r.Header.Set("Cache-Control", "no-store")
		return nil
	}, ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) { voiceHTTPError(w, errVoiceUnavailable) }}
}
func (s Server) voiceModerate(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.channelRequest(w, r)
	if !ok {
		return
	}
	if s.Voice == nil {
		voiceHTTPError(w, errVoiceUnavailable)
		return
	}
	target, ok := accountPath(r)
	if !ok {
		channelError(w, errChannelInput)
		return
	}
	var in struct {
		Muted *bool `json:"muted"`
	}
	if !readChannelJSON(w, r, &in, 256) {
		return
	}
	if in.Muted == nil {
		channelError(w, errChannelInput)
		return
	}
	if e := s.Voice.Moderate(r.Context(), cap, r.Header.Get("X-Phara-Capability"), r.PathValue("id"), target, *in.Muted); e != nil {
		voiceHTTPError(w, e)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

// Read-only proof for the packaged native media permission/capture surface.
// A token or reported renderer context alone never grants native device access.
func (s Server) voiceValidate(w http.ResponseWriter, r *http.Request) {
 // First owner-supervised pilot is ordinary web-browser microphone only.
 // Older packaged native proof does not bind source kind; deny it entirely
 // rather than let a live mic-only session grant camera/display permission.
 if s.Voice!=nil&&s.Voice.canary!=nil&&s.Voice.canary.direct!=nil{voiceHTTPError(w,errVoiceDenied);return}

	cap, ok := s.channelRequest(w, r)
	if !ok {
		return
	}
	if s.Voice == nil {
		voiceHTTPError(w, errVoiceUnavailable)
		return
	}
	// Legacy native proof does not bind source kind. A regular mic-only
	// room cannot authorize camera/display capture through that old proof.

	var in struct {
		ClientID string `json:"clientId"`
		Source string `json:"source,omitempty"`
	}
	if !readChannelJSON(w, r, &in, 256) {
		return
	}
	if s.Voice.regularAudioOnly()&&in.Source!="microphone"{voiceHTTPError(w,errVoiceDenied);return}
	if !s.Voice.regularAudioOnly()&&in.Source!=""&&in.Source!="microphone"&&in.Source!="camera"&&in.Source!="display"&&in.Source!="projection"&&in.Source!="screen"{voiceHTTPError(w,errVoiceDenied);return}
	view, e := s.Voice.CurrentVoiceParticipant(r.Context(), cap, r.Header.Get("X-Phara-Capability"), r.PathValue("room"), in.ClientID)
	if e != nil {
		voiceHTTPError(w, e)
		return
	}
	if s.Voice.regularAudioOnly(){if view.AdminMuted{voiceHTTPError(w,errVoiceDenied);return};response(w,http.StatusOK,struct{VoiceSessionView;MediaPolicy string `json:"mediaPolicy"`;Source string `json:"source"`}{VoiceSessionView:view,MediaPolicy:regularVoiceMediaPolicy,Source:"microphone"});return}
	response(w, http.StatusOK, view)
}

// Both session capability advertisement and explicit status use the same
// exact current canary/member authority; outsiders and expired/unknown
// authority receive no voice capability. Legacy synthetic controllers retain
// their prior behavior, with no ordinary startup fallback.
func(s Server) voiceAvailableFor(ctx context.Context,cap platform.Capability,ticket string)bool{
 if s.Voice==nil||s.VoiceMedia==nil{return false}
 if s.Voice.regularAudioOnly(){return !s.Voice.regular.closed.Load()}
 if !s.voiceCanaryOnly(){return true}
 return s.Voice.check(ctx,cap,ticket,s.Voice.canary.permit.channel)==nil
}
