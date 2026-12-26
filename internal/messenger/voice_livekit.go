package messenger

// LiveKit OSS v1.14.1 private RoomService adapter. We use its documented
// HTTP/Twirp JSON interface and standard HS256 grants rather than adding the
// full media SDK to the Go service. SFU is an independently deployable process.
import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type LiveKitVoice struct {
	endpoint *url.URL
	key      string
	secret   []byte
	client   *http.Client
	now      func() time.Time
}

// Only a deployment-authored private HTTP origin is accepted. No user supplied
// room URL, no redirects, no public API or cloud endpoint.
func NewLiveKitVoice(origin, key string, secret []byte) (*LiveKitVoice, error) {
	u, e := url.Parse(origin)
	if e != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" || u.Port() != "7880" || (u.Hostname() != "livekit" && u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost") || len(key) < 8 || len(secret) < 32 {
		return nil, errVoiceUnavailable
	}
	return &LiveKitVoice{endpoint: u, key: key, secret: append([]byte(nil), secret...), now: time.Now, client: &http.Client{Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func (l *LiveKitVoice) adminToken(room string, create bool) (string, error) {
	grant := map[string]any{"room": room, "roomAdmin": !create, "roomCreate": create}
	now := l.now()
	claims := map[string]any{"iss": l.key, "nbf": now.Add(-time.Second).Unix(), "exp": now.Add(30 * time.Second).Unix(), "video": grant}
	body, e := json.Marshal(claims)
	if e != nil {
		return "", e
	}
	part := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`)) + "." + base64.RawURLEncoding.EncodeToString(body)
	mac := hmac.New(sha256.New, l.secret)
	_, _ = mac.Write([]byte(part))
	return part + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}
func (l *LiveKitVoice) call(ctx context.Context, method, room string, create bool, payload any, target any) error {
	if !strings.HasPrefix(room, "phara-") || len(room) != 38 {
		return errVoiceDenied
	}
	token, e := l.adminToken(room, create)
	if e != nil {
		return errVoiceUnavailable
	}
	raw, e := json.Marshal(payload)
	if e != nil {
		return errVoiceUnavailable
	}
	u := *l.endpoint
	u.Path = "/twirp/livekit.RoomService/" + method
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(raw))
	if e != nil {
		return errVoiceUnavailable
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, e := l.client.Do(req)
	if e != nil {
		return errVoiceUnavailable
	}
	defer res.Body.Close()
	body, e := io.ReadAll(io.LimitReader(res.Body, 256*1024+1))
	if e != nil || len(body) > 256*1024 {
		return errVoiceUnavailable
	}
	if res.StatusCode == http.StatusNotFound && (method == "RemoveParticipant" || method == "ListParticipants") {
		var twirp struct {
			Code string `json:"code"`
		}
		// A routing/proxy 404 does not prove a participant was removed.
		if json.Unmarshal(body, &twirp) == nil && twirp.Code == "not_found" {
			return nil
		}
	}
	if res.StatusCode != http.StatusOK {
		return errVoiceUnavailable
	}
	if target != nil && json.Unmarshal(body, target) != nil {
		return errVoiceUnavailable
	}
	return nil
}
func (l *LiveKitVoice) EnsureRoom(ctx context.Context, room string, max int) error {
	if max < 2 || max > 20 {
		return errVoiceLimit
	}
	var result struct {
		Name                 string `json:"name"`
		MaxParticipants      int    `json:"maxParticipants"`
		MaxParticipantsSnake int    `json:"max_participants"`
	}
	if e := l.call(ctx, "CreateRoom", room, true, map[string]any{"name": room, "maxParticipants": max, "emptyTimeout": 60, "departureTimeout": 15}, &result); e != nil {
		return e
	}
	if result.MaxParticipants == 0 {
		result.MaxParticipants = result.MaxParticipantsSnake
	}
	if result.Name != room || result.MaxParticipants != max {
		return errVoiceUnavailable
	}
	return nil
}
func (l *LiveKitVoice) RemoveParticipant(ctx context.Context, room, participant string) error {
	if len(participant) != 34 || !strings.HasPrefix(participant, "p-") {
		return errVoiceDenied
	}
	return l.call(ctx, "RemoveParticipant", room, false, map[string]string{"room": room, "identity": participant}, nil)
}
func (l *LiveKitVoice) ActiveParticipants(ctx context.Context, room string) (map[string]bool, error) {
	var result struct {
		Participants []struct {
			Identity string          `json:"identity"`
			State    json.RawMessage `json:"state"`
		} `json:"participants"`
	}
	if e := l.call(ctx, "ListParticipants", room, false, map[string]string{"room": room}, &result); e != nil {
		return nil, e
	}
	if len(result.Participants) > 20 {
		return nil, errors.New("SFU capacity policy mismatch")
	}
	active := map[string]bool{}
	for _, p := range result.Participants {
		if len(p.Identity) == 34 && strings.HasPrefix(p.Identity, "p-") && (string(p.State) == `"ACTIVE"` || string(p.State) == "2") {
			active[p.Identity] = true
		}
	}
	return active, nil
}

// SetMicrophoneAllowed updates actual SFU publication permissions. Removing
// microphone permission is followed by explicit mute of every existing mic
// track if still present. Unmute never starts a track or forcibly unmutes it.
func (l *LiveKitVoice) SetMicrophoneAllowed(ctx context.Context, room, participant string, allowed bool) error {
	if len(participant) != 34 || !strings.HasPrefix(participant, "p-") {
		return errVoiceDenied
	}
	sources := []int{1, 3}
	if allowed {
		sources = []int{1, 2, 3}
	}
	type permission struct {
		CanPublish             bool              `json:"canPublish"`
		CanSubscribe           bool              `json:"canSubscribe"`
		CanPublishData         bool              `json:"canPublishData"`
		CanPublishSources      []json.RawMessage `json:"canPublishSources"`
		CanPublishSnake        bool              `json:"can_publish"`
		CanSubscribeSnake      bool              `json:"can_subscribe"`
		CanPublishDataSnake    bool              `json:"can_publish_data"`
		CanPublishSourcesSnake []json.RawMessage `json:"can_publish_sources"`
	}
	var result struct {
		Identity   string     `json:"identity"`
		Permission permission `json:"permission"`
		Tracks     []struct {
			SID    string          `json:"sid"`
			Source json.RawMessage `json:"source"`
			Muted  bool            `json:"muted"`
		} `json:"tracks"`
	}
	payload := map[string]any{"room": room, "identity": participant, "permission": map[string]any{"canPublish": true, "canSubscribe": true, "canPublishData": false, "canUpdateMetadata": false, "canPublishSources": sources}}
	if e := l.call(ctx, "UpdateParticipant", room, false, payload, &result); e != nil {
		return e
	}
	if len(result.Permission.CanPublishSources) == 0 {
		result.Permission.CanPublishSources = result.Permission.CanPublishSourcesSnake
	}
	if result.Identity != participant || !(result.Permission.CanPublish || result.Permission.CanPublishSnake) || !(result.Permission.CanSubscribe || result.Permission.CanSubscribeSnake) || result.Permission.CanPublishData || result.Permission.CanPublishDataSnake || len(result.Permission.CanPublishSources) != len(sources) {
		return errVoiceUnavailable
	}
	seen := map[int]bool{}
	for _, source := range result.Permission.CanPublishSources {
		n := voiceSourceNumber(source)
		if n != 1 && n != 2 && n != 3 || seen[n] {
			return errVoiceUnavailable
		}
		seen[n] = true
	}
	for _, n := range sources {
		if !seen[n] {
			return errVoiceUnavailable
		}
	}
	if allowed {
		return nil
	}
	if len(result.Tracks) > 16 {
		return errVoiceUnavailable
	}
	for _, track := range result.Tracks {
		if voiceSourceNumber(track.Source) != 2 || track.Muted {
			continue
		}
		if track.SID == "" || len(track.SID) > 128 {
			return errVoiceUnavailable
		}
		var muted struct {
			Track struct {
				SID   string `json:"sid"`
				Muted bool   `json:"muted"`
			} `json:"track"`
		}
		if e := l.call(ctx, "MutePublishedTrack", room, false, map[string]any{"room": room, "identity": participant, "trackSid": track.SID, "muted": true}, &muted); e != nil {
			return e
		}
		if muted.Track.SID != track.SID || !muted.Track.Muted {
			return errVoiceUnavailable
		}
	}
	return nil
}
func voiceSourceNumber(raw json.RawMessage) int {
	switch string(raw) {
	case `1`, `"CAMERA"`:
		return 1
	case `2`, `"MICROPHONE"`:
		return 2
	case `3`, `"SCREEN_SHARE"`:
		return 3
	case `4`, `"SCREEN_SHARE_AUDIO"`:
		return 4
	}
	return 0
}
