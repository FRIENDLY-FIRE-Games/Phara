//go:build phara_quiet_hours_fixture

package messenger

// Synthetic test binary ONLY. No production config, URL, feature flag or
// gateway registration. Only loopback endpoints and test database are allowed.
import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"

	"phara/internal/platform"
)

const draftQuietProjectionPath = "/internal/platform/draft/notification-quiet-ring"
const draftQuietTimeout = 400 * time.Millisecond

type draftQuietRingGuard struct {
	endpoint string
	key      []byte
	client   *http.Client
}

type draftProjectionResult struct {
	Scope         string    `json:"scope"`
	Recipient     int64     `json:"recipient"`
	Nonce         string    `json:"nonce"`
	OwnVersion    *int64    `json:"ownVersion"`
	PolicyVersion int64     `json:"policyVersion"`
	ObservedAt    time.Time `json:"observedAt"`
	Clear         *bool     `json:"clear"`
}

func (g draftQuietRingGuard) permits(ctx context.Context, s Server, source, target socialParticipant) bool {
	// Normal Server.Handler in this tagged binary still has no configured guard.
	if g.endpoint == "" {
		return true
	}
	ctx, cancel := context.WithTimeout(ctx, draftQuietTimeout)
	defer cancel()
	v := s.Voice
	if v == nil {
		return false
	}
	v.mu.Lock()
	session := v.sessions[target.id]
	if session == nil || session.view.AccountID != target.account || session.view.ChannelID != target.channel || session.view.ParticipantID != target.participant {
		v.mu.Unlock()
		return false
	}
	ticket := session.ticket
	v.mu.Unlock()
	nonce := platform.RandomID()
	raw, err := json.Marshal(map[string]any{"recipientTicket": ticket, "recipient": target.account, "nonce": nonce})
	if err != nil {
		return false
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, g.endpoint, bytes.NewReader(raw))
	if err != nil {
		return false
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+base64.StdEncoding.EncodeToString(g.key))
	start := time.Now()
	response, err := g.client.Do(request)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	if response.StatusCode != 200 || response.Header.Get("Cache-Control") != "no-store" {
		return false
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 2049))
	var result draftProjectionResult
	now := time.Now()
	if err != nil || len(data) > 2048 || !platform.DecodeStrictJSON(data, &result) || result.Scope != s.Store.Scope || result.Recipient != target.account || result.Nonce != nonce || result.OwnVersion == nil || *result.OwnVersion < 0 || result.PolicyVersion <= 0 || result.Clear == nil || !*result.Clear || result.ObservedAt.IsZero() || result.ObservedAt.Before(start.Add(-time.Millisecond)) || result.ObservedAt.After(now) || now.Sub(result.ObservedAt) >= draftQuietTimeout {
		return false
	}
	// Provider lookup was potentially blocking. Do not retain authorization or
	// preference snapshots obtained before it: recheck the actual target/source
	// session, SFU presence, membership and existing DND/ignore after lookup.
	a, ae := v.socialByID(ctx, source.id)
	b, be := v.socialByID(ctx, target.id)
	prefs, pe := s.Store.VoiceSocialPreferences(ctx, target.account)
	// A replacement ticket is not the recipient ticket used for the decision.
	v.mu.Lock()
	current := v.sessions[target.id]
	same := current == session && current != nil && current.ticket == ticket
	v.mu.Unlock()
	return ae == nil && be == nil && pe == nil && a == source && b == target && same && prefs.permits(source.account) && ctx.Err() == nil && time.Since(result.ObservedAt) < draftQuietTimeout
}

// DraftQuietVoiceFixture exposes only a synthetic builder in explicitly tagged
// test binaries. The real HTTP ring and WS handlers are mounted without copying.
type DraftQuietVoiceFixture struct {
	Handler http.Handler
	server  Server
	media   *draftQuietTransport
}

type draftQuietTransport struct {
	mu     sync.Mutex
	active map[string]map[string]bool
}

func (f *draftQuietTransport) EnsureRoom(_ context.Context, room string, _ int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.active[room] == nil {
		f.active[room] = map[string]bool{}
	}
	return nil
}
func (f *draftQuietTransport) RemoveParticipant(_ context.Context, room, participant string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.active[room], participant)
	return nil
}
func (f *draftQuietTransport) ActiveParticipants(_ context.Context, room string) (map[string]bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]bool{}
	for p, on := range f.active[room] {
		out[p] = on
	}
	return out, nil
}
func (*draftQuietTransport) SetMicrophoneAllowed(context.Context, string, string, bool) error {
	return nil
}

func NewDraftQuietVoiceFixture(s Server, endpoint string, key []byte) (*DraftQuietVoiceFixture, error) {
	u, e := url.Parse(endpoint)
	if e != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != draftQuietProjectionPath || net.ParseIP(u.Hostname()) == nil || !net.ParseIP(u.Hostname()).IsLoopback() || len(key) != 32 || s.Store.DB.Config().ConnConfig.Host != "127.0.0.1" || s.Store.DB.Config().ConnConfig.Database != "phara_quiet_dispatch_fixture" {
		return nil, errors.New("not isolated quiet-hours delivery fixture")
	}
	s.Hub = NewMessageHub()
	media := &draftQuietTransport{active: map[string]map[string]bool{}}
	s.Voice, e = NewVoiceController(s.Store.Scope, "quiet-dispatch-fixture", bytes.Repeat([]byte{9}, 32), s.AuthorizeVoice, media, 2, 8)
	if e != nil {
		return nil, e
	}
	x := voiceSocialServer{server: s, hub: NewVoiceSocialHub(), quietGuard: draftQuietRingGuard{endpoint: endpoint, key: append([]byte(nil), key...), client: platform.InternalClient(draftQuietTimeout)}}
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+voiceBase+"/voice/{room}/ring/{accountId}", x.ring)
	mux.HandleFunc("GET "+voiceBase+"/voice/events", x.socket)
	return &DraftQuietVoiceFixture{Handler: mux, server: s, media: media}, nil
}
func (f *DraftQuietVoiceFixture) JoinPair(ctx context.Context, a, b platform.Capability, at, bt, ac, bc string) (VoiceSessionView, VoiceSessionView, error) {
	room, err := f.server.Store.CreateChannel(ctx, a.Subject, channelInput{Kind: "voice", Visibility: "private", Name: "Quiet fixture"})
	if err != nil {
		return VoiceSessionView{}, VoiceSessionView{}, err
	}
	if err = f.server.Store.ChangeMember(ctx, a.Subject, room.ID, b.Subject, true); err != nil {
		return VoiceSessionView{}, VoiceSessionView{}, err
	}
	av, err := f.server.Voice.Join(ctx, a, at, room.ID, ac)
	if err != nil {
		return VoiceSessionView{}, VoiceSessionView{}, err
	}
	bv, err := f.server.Voice.Join(ctx, b, bt, room.ID, bc)
	if err != nil {
		return VoiceSessionView{}, VoiceSessionView{}, err
	}
	f.media.mu.Lock()
	defer f.media.mu.Unlock()
	active := f.media.active[f.server.Voice.room(room.ID)]
	active[av.Session.ParticipantID] = true
	active[bv.Session.ParticipantID] = true
	return av.Session, bv.Session, nil
}
