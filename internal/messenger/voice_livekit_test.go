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
		got <- r.URL.Path == "/rtc" && r.URL.Query().Get("access_token") == joined.Token && r.URL.Query().Get("phara_client_id") == "" && r.Header.Get("Cookie") == "" && r.Header.Get("X-Phara-Capability") == "" && r.Header.Get("Authorization") == ""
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
		child, release, e := v.AuthorizeSignal(r.Context(), cap, "ticket", r.URL.Query().Get("access_token"), r.URL.Query().Get("phara_client_id"), true)
		if e != nil {
			voiceHTTPError(w, e)
			return
		}
		defer release()
		newVoiceProxy(target, "/rtc").ServeHTTP(w, r.WithContext(child))
	}))
	defer gateway.Close()
	address := "ws" + strings.TrimPrefix(gateway.URL, "http") + "/api/messenger/v1/voice/signal/rtc?access_token=" + url.QueryEscape(joined.Token) + "&phara_client_id=" + voiceTabA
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
