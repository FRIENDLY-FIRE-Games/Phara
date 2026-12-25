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
