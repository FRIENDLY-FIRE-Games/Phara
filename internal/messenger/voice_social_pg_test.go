package messenger

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/platform"
)

// Synthetic SFU transport owns only test participant IDs. No real media,
// microphone, screen capture, audio signal or external network is involved.
type socialFixtureTransport struct {
	mu     sync.Mutex
	active map[string]map[string]bool
}

func (f *socialFixtureTransport) EnsureRoom(_ context.Context, room string, _ int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.active[room] == nil {
		f.active[room] = map[string]bool{}
	}
	return nil
}
func (f *socialFixtureTransport) RemoveParticipant(_ context.Context, room, participant string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.active[room], participant)
	return nil
}
func (f *socialFixtureTransport) ActiveParticipants(_ context.Context, room string) (map[string]bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]bool{}
	for id, active := range f.active[room] {
		out[id] = active
	}
	return out, nil
}
func (f *socialFixtureTransport) SetMicrophoneAllowed(context.Context, string, string, bool) error {
	return nil
}
func (f *socialFixtureTransport) connect(room, participant string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.active[room][participant] = true
}

type socialFixtureIdentity struct {
	mu      sync.Mutex
	tickets map[string]bool
}

func (f *socialFixtureIdentity) Check(_ context.Context, ticket string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.tickets[ticket], nil
}
func (f *socialFixtureIdentity) add(ticket string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tickets[ticket] = true
}

func TestM007VoiceSocialHTTPAndWebSocket(t *testing.T) {
	dsn := os.Getenv("PHARA_TEST_MESSENGER_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires disposable local messenger fixture")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil || cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.Database != "phara_messenger_fixture" {
		t.Fatal("expected disposable loopback messenger fixture")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	admin, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := "m007_" + strings.ReplaceAll(platform.RandomID(), "-", "")
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if _, e := admin.Exec(cleanup, "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE"); e != nil {
			t.Error(e)
		}
	}()
	local := cfg.Copy()
	local.ConnConfig.RuntimeParams["search_path"] = schema
	db, err := pgxpool.NewWithConfig(ctx, local)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := Store{DB: db, Scope: platform.RandomID()}
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	var version int
	if err = db.QueryRow(ctx, `SELECT max(version) FROM messenger_schema_migrations`).Scan(&version); err != nil || version != schemaVersion {
		t.Fatal("current messenger migration sequence not applied", version, err)
	}
	room, err := store.CreateChannel(ctx, 1, channelInput{Kind: "voice", Visibility: "private", Name: "Voice social fixture"})
	if err != nil {
		t.Fatal(err)
	}
	for _, account := range []int64{2, 4} {
		if err = store.ChangeMember(ctx, 1, room.ID, account, true); err != nil {
			t.Fatal(err)
		}
	}
	otherRoom, err := store.CreateChannel(ctx, 3, channelInput{Kind: "voice", Visibility: "private", Name: "Other fixture"})
	if err != nil {
		t.Fatal(err)
	}
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	signer := platform.Signer{KeyID: "social-test", Key: priv}
	verifier := platform.Verifier{Scope: store.Scope, Audience: "messenger", Keys: map[string]ed25519.PublicKey{"social-test": pub}}
	identity := &socialFixtureIdentity{tickets: map[string]bool{}}
	transport := &socialFixtureTransport{active: map[string]map[string]bool{}}
	const origin = "http://127.0.0.1:8080"
	server := Server{Store: store, Identity: identity, Tickets: verifier, PublicOrigin: origin}
	v, err := NewVoiceController(store.Scope, "voice-social-fixture-key", voiceTestSecret, server.AuthorizeVoice, transport, 2, 8)
	if err != nil {
		t.Fatal(err)
	}
	server.Voice = v
	type actor struct {
		cap            platform.Capability
		ticket, client string
		view           VoiceSessionView
		header         http.Header
	}
	actorFor := func(account int64, client, channel string, admin bool) actor {
		t.Helper()
		permissions := []string{"messenger:access"}
		if admin {
			permissions = append(permissions, "platform:admin")
		}
		cap := platform.Capability{Subject: account, SessionID: platform.RandomID(), SessionEpoch: 1, Permissions: permissions}
		ticket, err := signer.Issue(cap, time.Now(), store.Scope, time.Now().Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		cap, err = verifier.Verify(ticket, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		identity.add(ticket)
		h := make(http.Header)
		h.Set("X-Phara-Capability", ticket)
		h.Set("X-Phara-Account", fmt.Sprint(account))
		h.Set("Origin", origin)
		h.Set("Content-Type", "application/json")
		a := actor{cap: cap, ticket: ticket, client: client, header: h}
		if channel != "" {
			join, e := v.Join(ctx, cap, ticket, channel, client)
			if e != nil {
				t.Fatal(e)
			}
			a.view = join.Session
			transport.connect(v.room(channel), join.Session.ParticipantID)
		}
		return a
	}
	a := actorFor(1, voiceTabA, room.ID, false)
	b := actorFor(2, voiceTabB, room.ID, false)
	c := actorFor(3, voiceTabC, otherRoom.ID, false)
	d := actorFor(4, strings.Repeat("d", 32), room.ID, false)
	outsider := actorFor(5, strings.Repeat("e", 32), "", true)
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()
	const base = "/api/messenger/v1"
	call := func(method, path string, a actor, body any, want int) []byte {
		t.Helper()
		var raw []byte
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		req, e := http.NewRequestWithContext(ctx, method, httpServer.URL+base+path, bytes.NewReader(raw))
		if e != nil {
			t.Fatal(e)
		}
		req.Header = a.header.Clone()
		res, e := http.DefaultClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		payload, e := io.ReadAll(res.Body)
		if e != nil || res.StatusCode != want {
			t.Fatalf("%s %s got %d want %d %s %v", method, path, res.StatusCode, want, payload, e)
		}
		if res.Header.Get("Cache-Control") != "no-store" {
			t.Fatal("social response cacheable")
		}
		return payload
	}
	type feed struct {
		conn   *websocket.Conn
		events chan VoiceSocialEvent
		done   chan struct{}
	}
	subscribe := func(a actor, wantNext int64) *feed {
		t.Helper()
		conn, _, e := websocket.DefaultDialer.DialContext(ctx, "ws"+strings.TrimPrefix(httpServer.URL, "http")+base+"/voice/events", a.header)
		if e != nil {
			t.Fatal(e)
		}
		if e = conn.WriteJSON(voiceSocialSubscribe{"subscribe", 1, a.view.ID, a.client, a.cap.Subject}); e != nil {
			t.Fatal(e)
		}
		_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		var hello struct {
			Type      string `json:"type"`
			ChannelID string `json:"channelId"`
			Next      int64  `json:"nextReactionSequence"`
		}
		if e = conn.ReadJSON(&hello); e != nil || hello.Type != "ready" || hello.ChannelID != a.view.ChannelID || hello.Next != wantNext {
			conn.Close()
			t.Fatal("social hello", hello, e)
		}
		_ = conn.SetReadDeadline(time.Time{})
		f := &feed{conn, make(chan VoiceSocialEvent, 8), make(chan struct{})}
		go func() {
			defer close(f.done)
			for {
				var event VoiceSocialEvent
				if conn.ReadJSON(&event) != nil {
					return
				}
				select {
				case f.events <- event:
				case <-ctx.Done():
					return
				}
			}
		}()
		t.Cleanup(func() { conn.Close() })
		return f
	}
	fa, fb, fc := subscribe(a, 1), subscribe(b, 1), subscribe(c, 1)
	event := func(f *feed, kind string) VoiceSocialEvent {
		t.Helper()
		select {
		case got := <-f.events:
			if got.Type != kind || !got.ExpiresAt.After(time.Now()) || got.ParticipantID == "" {
				t.Fatal("bad transient event", got)
			}
			return got
		case <-time.After(2 * time.Second):
			t.Fatal("expected social event", kind)
			return VoiceSocialEvent{}
		}
	}
	none := func(f *feed) {
		t.Helper()
		select {
		case got := <-f.events:
			t.Fatal("unexpected event", got)
		case <-time.After(80 * time.Millisecond):
		}
	}
	reactionPath := "/voice/" + a.view.ID + "/reaction"
	r1, r2 := platform.RandomID(), platform.RandomID()
	reactionBody := func(id string, seq int, emoji string) map[string]any {
		return map[string]any{"clientId": a.client, "requestId": id, "clientSequence": seq, "emoji": emoji}
	}
	call("POST", reactionPath, a, reactionBody(r1, 1, "🍉"), 204)
	first := event(fa, "voice.reaction")
	_ = event(fb, "voice.reaction")
	none(fc)
	call("POST", reactionPath, a, reactionBody(r2, 2, "🍕"), 204)
	second := event(fa, "voice.reaction")
	_ = event(fb, "voice.reaction")
	if second.Sequence <= first.Sequence || second.Emoji != "🍕" || second.ParticipantID != a.view.ParticipantID || second.ExpiresAt.After(time.Now().Add(time.Second)) {
		t.Fatal("latest emoji/expiry", second)
	}
	call("POST", reactionPath, a, reactionBody(r1, 1, "🍉"), 204)
	none(fa)
	none(fb)
	call("POST", reactionPath, a, reactionBody(r2, 2, "🥬"), 409)
	call("POST", reactionPath, outsider, reactionBody(platform.RandomID(), 3, "🍉"), 404)
	fa.conn.Close()
	select {
	case <-fa.done:
	case <-time.After(time.Second):
		t.Fatal("first subscription not closed")
	}
	time.Sleep(50 * time.Millisecond)
	fa = subscribe(a, 3)
	none(fa)
	ringPath := fmt.Sprintf("/voice/%s/ring/%d", a.view.ID, b.cap.Subject)
	ringID := platform.RandomID()
	ringBody := map[string]any{"clientId": a.client, "requestId": ringID, "participantId": b.view.ParticipantID}
	accepted := call("POST", ringPath, a, ringBody, 202)
	if !bytes.Contains(accepted, []byte(`"accepted":true`)) {
		t.Fatal("ring response")
	}
	ring := event(fb, "voice.ring")
	if ring.RingID != ringID || ring.ParticipantID != a.view.ParticipantID || ring.PolicyVersion == nil || *ring.PolicyVersion != 0 {
		t.Fatal("wrong target event", ring)
	}
	none(fa)
	none(fc)
	call("POST", ringPath, a, ringBody, 202)
	none(fb)
	call("POST", ringPath, a, map[string]any{"clientId": a.client, "requestId": platform.RandomID(), "participantId": b.view.ParticipantID}, 429)
	// The private target ring cannot consume room reaction sequence numbers.
	time.Sleep(250 * time.Millisecond)
	call("POST", reactionPath, a, reactionBody(platform.RandomID(), 3, "🥬"), 204)
	third := event(fa, "voice.reaction")
	_ = event(fb, "voice.reaction")
	if third.Sequence != second.Sequence+1 {
		t.Fatal("private ring leaked through room sequence", second.Sequence, third.Sequence)
	}
	call("POST", fmt.Sprintf("/voice/%s/ring/%d", a.view.ID, c.cap.Subject), a, map[string]any{"clientId": a.client, "requestId": platform.RandomID(), "participantId": c.view.ParticipantID}, 404)
	call("PUT", "/voice/preferences", b, map[string]any{"version": 0, "ringEnabled": true, "doNotDisturb": true, "ignoredAccountIds": []int64{}}, 200)
	call("PUT", "/voice/preferences", b, map[string]any{"version": 0, "ringEnabled": true, "doNotDisturb": false, "ignoredAccountIds": []int64{}}, 409)
	suppressed := call("POST", fmt.Sprintf("/voice/%s/ring/%d", d.view.ID, b.cap.Subject), d, map[string]any{"clientId": d.client, "requestId": platform.RandomID(), "participantId": b.view.ParticipantID}, 202)
	if string(suppressed) != string(accepted) {
		t.Fatal("private DND leaked in response")
	}
	none(fb)
	// A previously admitted revision must never become eligible after DND off.
	call("PUT", "/voice/preferences", b, map[string]any{"version": 1, "ringEnabled": true, "doNotDisturb": false, "ignoredAccountIds": []int64{}}, 200)
	writes := 0
	write := func(time.Time) error { writes++; return nil }
	if err = store.deliverVoiceRing(ctx, b.cap.Subject, a.cap.Subject, 0, time.Now().Add(time.Second), write); err != nil || writes != 0 {
		t.Fatal("stale pre-DND reservation delivered", err, writes)
	}
	// A concurrent recipient update owns the existing transaction lock; an
	// optional notification must drop rather than wait or write behind it.
	lockedTx, lockErr := db.Begin(ctx)
	if lockErr != nil {
		t.Fatal(lockErr)
	}
	if lockErr = lockVoiceSocialAccount(ctx, lockedTx, b.cap.Subject); lockErr != nil {
		_ = lockedTx.Rollback(ctx)
		t.Fatal(lockErr)
	}
	if err = store.deliverVoiceRing(ctx, b.cap.Subject, a.cap.Subject, 2, time.Now().Add(time.Second), write); err != nil || writes != 0 {
		_ = lockedTx.Rollback(ctx)
		t.Fatal("ring leaked while policy update owns lock", err, writes)
	}
	if lockErr = lockedTx.Rollback(ctx); lockErr != nil {
		t.Fatal(lockErr)
	}
	if err = store.deliverVoiceRing(ctx, b.cap.Subject, a.cap.Subject, 2, time.Now().Add(time.Second), write); err != nil || writes != 1 {
		t.Fatal("current reservation not delivered", err, writes)
	}
	if err = store.ChangeMember(ctx, 1, room.ID, 2, false); err != nil {
		t.Fatal(err)
	}
	time.Sleep(250 * time.Millisecond)
	call("POST", reactionPath, a, reactionBody(platform.RandomID(), 4, "🍇"), 204)
	_ = event(fa, "voice.reaction")
	none(fb)
	call("POST", fmt.Sprintf("/voice/%s/reaction", b.view.ID), b, map[string]any{"clientId": b.client, "requestId": platform.RandomID(), "clientSequence": 1, "emoji": "🍉"}, 404)
	var count int
	if err = db.QueryRow(ctx, `SELECT count(*) FROM messenger_voice_ring_requests WHERE channel_id=$1::uuid`, room.ID).Scan(&count); err != nil || count != 2 {
		t.Fatal("ring dedupe/opt-out audit wrong", count, err)
	}
}
