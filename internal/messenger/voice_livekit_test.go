package messenger

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestVoicePrivateRoomServiceSyntheticHTTP(t *testing.T) {
	room := "phara-" + strings.Repeat("a", 32)
	id := "p-" + strings.Repeat("b", 32)
	calls := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != http.MethodPost || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			t.Error("missing private SFU admin token")
		}
		var payload map[string]any
		if json.NewDecoder(r.Body).Decode(&payload) != nil {
			t.Error("bad payload")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/twirp/livekit.RoomService/CreateRoom":
			if payload["name"] != room || payload["maxParticipants"] != float64(8) {
				t.Error("wrong room create", payload)
			}
			_, _ = io.WriteString(w, `{"name":"`+room+`","maxParticipants":8}`)
		case "/twirp/livekit.RoomService/ListParticipants":
			if payload["room"] != room {
				t.Error("wrong room list")
			}
			_, _ = io.WriteString(w, `{"participants":[{"identity":"`+id+`","state":"ACTIVE"},{"identity":"p-`+strings.Repeat("c", 32)+`","state":"JOINED"}]}`)
		case "/twirp/livekit.RoomService/RemoveParticipant":
			if payload["room"] != room || payload["identity"] != id {
				t.Error("bad exact remove")
			}
			_, _ = io.WriteString(w, `{}`)
		default:
			t.Error("arbitrary SFU path", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer upstream.Close()
	u, _ := url.Parse(upstream.URL)
	l := &LiveKitVoice{endpoint: u, key: "voice-key-1", secret: voiceTestSecret, client: upstream.Client(), now: time.Now}
	ctx := context.Background()
	if e := l.EnsureRoom(ctx, room, 8); e != nil {
		t.Fatal(e)
	}
	active, e := l.ActiveParticipants(ctx, room)
	if e != nil || len(active) != 1 || !active[id] {
		t.Fatalf("fake presence: %v %v", active, e)
	}
	if e = l.RemoveParticipant(ctx, room, id); e != nil {
		t.Fatal(e)
	}
	if calls != 3 {
		t.Fatal("wrong room service calls", calls)
	}
	for _, origin := range []string{"https://livekit.example.com:7880", "http://example.com:7880", "http://livekit:7880/twirp", "http://user:pass@livekit:7880", "http://livekit:7880?x=1"} {
		if _, e := NewLiveKitVoice(origin, "voice-key-1", voiceTestSecret); e == nil {
			t.Fatal("nonprivate service accepted", origin)
		}
	}
}
func TestVoiceSignalActualSyntheticWebSocketAndRevocation(t *testing.T) {
	t.Run("browser", func(t *testing.T) { testVoiceSignalActualSynthetic(t, false) })
	t.Run("pinned_android", func(t *testing.T) { testVoiceSignalActualSynthetic(t, true) })
}
func testVoiceSignalActualSynthetic(t *testing.T, android bool) {
	v, f, now, allowed := voiceFixture(t)
	ctx := context.Background()
	cap := voiceCap(1, "44444444-4444-4444-8444-444444444444", *now)
	joined, e := v.Join(ctx, cap, "ticket", voiceChannel, voiceTabA)
	if e != nil {
		t.Fatal(e)
	}
	got := make(chan bool, 1)
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got <- r.URL.Path == "/rtc" && r.URL.Query().Get("access_token") == joined.Token && r.URL.Query().Get("phara_client_id") == "" && r.Header.Get("Cookie") == "" && r.Header.Get("X-Phara-Capability") == "" && r.Header.Get("Authorization") == "" && ((android && r.URL.Query().Get("capabilities") == pinnedAndroidVoiceCapabilities) || (!android && r.URL.Query().Get("capabilities") == ""))
		c, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		for {
			kind, data, err := c.ReadMessage()
			if err != nil {
				return
			}
			if c.WriteMessage(kind, data) != nil {
				return
			}
		}
	}))
	defer upstream.Close()
	target, _ := url.Parse(upstream.URL)
	// The test intentionally uses a synthetic authenticated capability, not a
	// real user or LiveKit instance. Real WebSocket proxying and revocation run.
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q, e := voiceSignalQuery(r.URL.RawQuery)
		if e != nil {
			voiceHTTPError(w, e)
			return
		}
		child, release, e := v.AuthorizeSignal(r.Context(), cap, "ticket", q.Get("access_token"), q.Get("phara_client_id"), true)
		if e != nil {
			voiceHTTPError(w, e)
			return
		}
		defer release()
		newVoiceProxy(target, "/rtc").ServeHTTP(w, r.WithContext(child))
	}))
	defer gateway.Close()
	address := "ws" + strings.TrimPrefix(gateway.URL, "http") + "/api/messenger/v1/voice/signal/rtc?access_token=" + url.QueryEscape(joined.Token) + "&phara_client_id=" + voiceTabA
	if android {
		address += "&sdk=android&version=2.32.0&capabilities=" + url.QueryEscape(pinnedAndroidVoiceCapabilities)
	}
	c, _, e := websocket.DefaultDialer.Dial(address, http.Header{"Cookie": {"synthetic=" + "not-real"}, "X-Phara-Capability": {"synthetic-ticket"}, "Authorization": {"Bearer synthetic"}})
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	if !<-got {
		t.Fatal("wrong SFU path or leaked platform credentials")
	}
	if e = c.WriteMessage(websocket.TextMessage, []byte("synthetic-signalling")); e != nil {
		t.Fatal(e)
	}
	_, body, e := c.ReadMessage()
	if e != nil || string(body) != "synthetic-signalling" {
		t.Fatal("synthetic WS forwarding failed", e, string(body))
	}
	allowed[1] = false
	v.Reconcile(ctx)
	if len(f.removed) != 1 {
		t.Fatal("SFU remove not called")
	}
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, _, e = c.ReadMessage(); e == nil {
		t.Fatal("revoked WebSocket remained open")
	}
	replay, res, e := websocket.DefaultDialer.Dial(address, nil)
	if replay != nil {
		replay.Close()
		t.Fatal("revoked token websocket replay accepted")
	}
	if e == nil || res == nil || res.StatusCode != http.StatusNotFound {
		t.Fatal("unexpected revoked replay", e, res)
	}
}

func TestVoiceLiveKitModerationSyntheticHTTP(t *testing.T) {
	room := "phara-" + strings.Repeat("a", 32)
	id := "p-" + strings.Repeat("b", 32)
	updates, mutes := 0, 0
	allowed := false
	badResponse := false
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if json.NewDecoder(r.Body).Decode(&payload) != nil {
			t.Error("bad request")
			return
		}
		if payload["room"] != room || payload["identity"] != id || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			t.Error("wrong scoped admin request")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/twirp/livekit.RoomService/UpdateParticipant":
			updates++
			permission := payload["permission"].(map[string]any)
			sources := permission["canPublishSources"].([]any)
			if permission["canPublishData"] != false || permission["canPublish"] != true || permission["canSubscribe"] != true {
				t.Error("unsafe permission", permission)
			}
			if allowed {
				if len(sources) != 3 {
					t.Error("restore must allow mic only in addition to camera/screen", sources)
				}
				_, _ = io.WriteString(w, `{"identity":"`+id+`","permission":{"canPublish":true,"canSubscribe":true,"canPublishSources":["CAMERA","MICROPHONE","SCREEN_SHARE"]}}`)
			} else {
				if len(sources) != 2 || sources[0] != float64(1) || sources[1] != float64(3) {
					t.Error("mute source permission", sources)
				}
				if badResponse {
					_, _ = io.WriteString(w, `{"identity":"`+id+`","permission":{"canPublish":true,"canSubscribe":true,"canPublishSources":[1,2,3]}}`)
					return
				}
				_, _ = io.WriteString(w, `{"identity":"`+id+`","permission":{"canPublish":true,"canSubscribe":true,"canPublishSources":[1,3]},"tracks":[{"sid":"TR_mic","source":"MICROPHONE","muted":false},{"sid":"TR_camera","source":"CAMERA","muted":false}]}`)
			}
		case "/twirp/livekit.RoomService/MutePublishedTrack":
			mutes++
			if payload["trackSid"] != "TR_mic" || payload["muted"] != true {
				t.Error("must mute mic only, never force unmute")
			}
			_, _ = io.WriteString(w, `{"track":{"sid":"TR_mic","muted":true}}`)
		default:
			t.Error("unexpected private operation", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer upstream.Close()
	url, _ := url.Parse(upstream.URL)
	l := &LiveKitVoice{endpoint: url, key: "voice-key-1", secret: voiceTestSecret, client: upstream.Client(), now: time.Now}
	if e := l.SetMicrophoneAllowed(context.Background(), room, id, false); e != nil {
		t.Fatal(e)
	}
	if updates != 1 || mutes != 1 {
		t.Fatal("mic not actually muted via SFU", updates, mutes)
	}
	allowed = true
	if e := l.SetMicrophoneAllowed(context.Background(), room, id, true); e != nil {
		t.Fatal(e)
	}
	if updates != 2 || mutes != 1 {
		t.Fatal("unmute forced a track")
	}
	allowed = false
	badResponse = true
	if e := l.SetMicrophoneAllowed(context.Background(), room, id, false); e == nil {
		t.Fatal("SFU refused permission change but adapter claimed success")
	}
}

func TestVoiceSignalQueryPinnedAndroidCapabilities(t *testing.T) {
	base := "access_token=synthetic&phara_client_id=" + voiceTabA
	exact := "&sdk=android&version=2.32.0&capabilities=" + url.QueryEscape(pinnedAndroidVoiceCapabilities)
	for _, raw := range []string{base, base + "&sdk=js&version=2.26.3", base + exact, base + "&sdk=android&version=2.32.0&capabilities=CAP_PACKET_TRAILER%2CCAP_COMPRESSION_DEFLATE_RAW"} {
		if _, err := voiceSignalQuery(raw); err != nil {
			t.Fatal("valid query rejected", err)
		}
	}
	for _, raw := range []string{base + "&sdk=android&version=2.32.0", base + "&sdk=%61ndroid&version=2.32.0", base + "&capabilities=" + url.QueryEscape(pinnedAndroidVoiceCapabilities), base + strings.Replace(exact, "android", "js", 1), base + strings.Replace(exact, "2.32.0", "2.32.1", 1), base + "&sdk=android&version=2.32.0&capabilities=CAP_COMPRESSION_DEFLATE_RAW%2CCAP_PACKET_TRAILER", base + exact + "&capabilities=CAP_PACKET_TRAILER", base + exact + "&sdk=android", base + exact + "&version=2.32.0", base + exact + "&unknown=x", base + "&sdk=android&version=2.32.0&capabilities=", base + "&sdk=android&version=2.32.0&capabilities=CAP_PACKET_TRAILER%2CCAP_UNKNOWN", base + exact + "&phara_client_id=" + voiceTabA} {
		if _, err := voiceSignalQuery(raw); err == nil {
			t.Fatal("unapproved query admitted")
		}
	}
}
