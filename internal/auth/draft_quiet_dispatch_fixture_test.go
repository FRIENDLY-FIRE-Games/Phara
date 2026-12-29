//go:build phara_quiet_hours_fixture

package auth

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/messenger"
	"phara/internal/platform"
)

func testDraftQuietDispatchFixture(t *testing.T, ctx context.Context, db *pgxpool.Pool) {
	t.Helper()
	// Real restricted role cannot use SELECT ... FOR UPDATE/SHARE on identity
	// tables. Prove this without changing any production grants or migration.
	tx, e := db.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = tx.Exec(ctx, `CREATE ROLE quiet_projection_reader NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT; GRANT SELECT(id,activated_at,is_first_admin) ON phara_accounts TO quiet_projection_reader; GRANT SELECT(account_id,expires_at,platform_session_id,platform_session_epoch,mfa_verified) ON phara_web_sessions TO quiet_projection_reader; SET LOCAL ROLE quiet_projection_reader`); e != nil {
		t.Fatal(e)
	}
	var existingID int64
	if e = tx.QueryRow(ctx, `SELECT id FROM phara_accounts LIMIT 1`).Scan(&existingID); e != nil {
		t.Fatal("restricted identity SELECT must work", e)
	}
	var permissionError *pgconn.PgError
	if _, e = tx.Exec(ctx, `SELECT id FROM phara_accounts LIMIT 1 FOR UPDATE`); !errors.As(e, &permissionError) || permissionError.Code != "42501" {
		t.Fatal("restricted role unexpectedly locks accounts")
	}
	_ = tx.Rollback(ctx)
	t.Log("restricted platform-like identity role denies account row lock; no grants widened")
	dsn := os.Getenv("PHARA_TEST_QUIET_DISPATCH_URL")
	cfg, e := pgxpool.ParseConfig(dsn)
	if dsn == "" || e != nil || cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.Database != "phara_quiet_dispatch_fixture" || len(cfg.ConnConfig.Fallbacks) != 0 {
		t.Fatal("requires exact disposable quiet dispatch DB")
	}
	mdb, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer mdb.Close()
	var scope string
	if e = db.QueryRow(ctx, `SELECT server_scope::text FROM phara_platform_config WHERE singleton`).Scan(&scope); e != nil {
		t.Fatal(e)
	}
	store := messenger.Store{DB: mdb, Scope: scope}
	if e = store.Migrate(ctx); e != nil {
		t.Fatal(e)
	}
	reader, e := NewPlatformReader(db, "http://127.0.0.1:18080")
	if e != nil {
		t.Fatal(e)
	}
	pub, priv, e := ed25519.GenerateKey(nil)
	if e != nil {
		t.Fatal(e)
	}
	key := bytes.Repeat([]byte{22}, 32)
	f, e := NewPlatformFacade(reader, PlatformConfig{Scope: scope, Signer: platform.Signer{KeyID: "dispatch-fixture", Key: priv}, Keys: map[string]ed25519.PublicKey{"dispatch-fixture": pub}, GatewayKey: bytes.Repeat([]byte{23}, 32), ServiceKey: key, WorkspaceOrigin: "http://127.0.0.1:18080", MessengerOrigin: "http://127.0.0.1:18081"})
	if e != nil {
		t.Fatal(e)
	}
	type actor struct {
		cap            platform.Capability
		ticket, client string
		view           messenger.VoiceSessionView
	}
	create := func(name, client string) actor {
		t.Helper()
		var id int64
		now := time.Now()
		if e := db.QueryRow(ctx, `INSERT INTO phara_accounts(email,activated_at,totp_secret) VALUES($1,$2,'') RETURNING id`, name+"@example.test", now).Scan(&id); e != nil {
			t.Fatal(e)
		}
		cookie, digest := newToken()
		if _, e := db.Exec(ctx, `INSERT INTO phara_web_sessions(token_hash,account_id,expires_at) VALUES($1,$2,$3)`, digest, id, now.Add(time.Hour)); e != nil {
			t.Fatal(e)
		}
		session, e := reader.session(ctx, false, hashToken(cookie))
		if e != nil {
			t.Fatal(e)
		}
		ticket, e := f.config.Signer.Issue(session.Capability, now, scope, session.Expires)
		if e != nil {
			t.Fatal(e)
		}
		cap, e := f.verify.Verify(ticket, now)
		if e != nil {
			t.Fatal(e)
		}
		return actor{cap: cap, ticket: ticket, client: client}
	}
	a, b := create("dispatch-a", strings.Repeat("a", 32)), create("dispatch-b", strings.Repeat("b", 32))
	var mode, calls atomic.Int32
	entered := make(chan struct{}, 1)
	release := make(chan struct{}, 1)
	providerMux := http.NewServeMux()
	f.Register(providerMux)
	providerMux.HandleFunc("POST "+draftQuietProjectionRoute, func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		m := mode.Load()
		if m == 3 && n == 2 {
			// Client timeout must win, even if an intentionally stalled server
			// never consumes its request body and cannot observe peer closure.
			select {
			case <-r.Context().Done():
			case <-time.After(750 * time.Millisecond):
			}
			return
		}
		if m == 4 && n == 2 {
			respond(w, 200, map[string]any{"clear": true})
			return
		}
		if m == 2 && n == 2 {
			entered <- struct{}{}
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		}
		if m == 6 && n == 2 {
			rec := httptest.NewRecorder()
			f.draftQuietProjection(rec, r)
			var decision map[string]any
			if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &decision) != nil {
				respond(w, 503, map[string]string{"error": "fixture"})
				return
			}
			decision["scope"] = platform.RandomID()
			respond(w, 200, decision)
			return
		}
		if m == 5 && n == 2 {
			rec := httptest.NewRecorder()
			f.draftQuietProjection(rec, r)
			var projected draftQuietProjection
			if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &projected) != nil || !projected.Clear {
				t.Error("post-projection session race needs a genuinely clear decision")
			}
			entered <- struct{}{}
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
			for k, vs := range rec.Header() {
				for _, v := range vs {
					w.Header().Add(k, v)
				}
			}
			w.WriteHeader(rec.Code)
			_, _ = w.Write(rec.Body.Bytes())
			return
		}
		f.draftQuietProjection(w, r)
	})
	provider := httptest.NewServer(providerMux)
	defer provider.Close()
	identity, e := messenger.NewRemoteIdentity(provider.URL, key)
	if e != nil {
		t.Fatal(e)
	}
	const origin = "http://127.0.0.1:8080"
	fixture, e := messenger.NewDraftQuietVoiceFixture(messenger.Server{Store: store, Identity: identity, Tickets: f.verify, PublicOrigin: origin}, provider.URL+draftQuietProjectionRoute, key)
	if e != nil {
		t.Fatal(e)
	}
	a.view, b.view, e = fixture.JoinPair(ctx, a.cap, b.cap, a.ticket, b.ticket, a.client, b.client)
	if e != nil {
		t.Fatal(e)
	}
	server := httptest.NewServer(fixture.Handler)
	defer server.Close()
	header := func(who actor) http.Header {
		h := make(http.Header)
		h.Set("X-Phara-Capability", who.ticket)
		h.Set("X-Phara-Account", fmt.Sprint(who.cap.Subject))
		h.Set("Origin", origin)
		h.Set("Content-Type", "application/json")
		return h
	}
	conn, _, e := websocket.DefaultDialer.DialContext(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/api/messenger/v1/voice/events", header(b))
	if e != nil {
		t.Fatal(e)
	}
	defer conn.Close()
	if e = conn.WriteJSON(map[string]any{"type": "subscribe", "version": 1, "sessionId": b.view.ID, "clientId": b.client, "accountId": b.cap.Subject}); e != nil {
		t.Fatal(e)
	}
	var hello map[string]any
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if e = conn.ReadJSON(&hello); e != nil || hello["type"] != "ready" {
		t.Fatal("fixture websocket not ready", e)
	}
	_ = conn.SetReadDeadline(time.Time{})
	events := make(chan messenger.VoiceSocialEvent, 8)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			var event messenger.VoiceSocialEvent
			if conn.ReadJSON(&event) != nil {
				return
			}
			events <- event
		}
	}()
	ringURL := fmt.Sprintf("%s/api/messenger/v1/voice/%s/ring/%d", server.URL, a.view.ID, b.cap.Subject)
	ring := func(id string) []byte {
		t.Helper()
		raw, _ := json.Marshal(map[string]string{"clientId": a.client, "requestId": id, "participantId": b.view.ParticipantID})
		req, e := http.NewRequestWithContext(ctx, "POST", ringURL, bytes.NewReader(raw))
		if e != nil {
			t.Fatal(e)
		}
		req.Header = header(a)
		res, e := http.DefaultClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		data, e := io.ReadAll(res.Body)
		if e != nil || res.StatusCode != 202 || res.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("ring response %d %v", res.StatusCode, e)
		}
		return data
	}
	before, e := store.UnreadCounts(ctx, b.cap.Subject)
	if e != nil {
		t.Fatal(e)
	}
	policy := func(quiet bool) {
		t.Helper()
		now := time.Now().UTC()
		minute := now.Hour()*60 + now.Minute()
		if quiet {
			_, e = db.Exec(ctx, `UPDATE phara_draft_notification_quiet_policy SET version=version+1,mandatory=true,enabled=true,zone='UTC',start_minute=$1,end_minute=$2 WHERE singleton`, (minute+1439)%1440, (minute+2)%1440)
		} else {
			_, e = db.Exec(ctx, `UPDATE phara_draft_notification_quiet_policy SET version=version+1,mandatory=true,enabled=false,zone='UTC',start_minute=0,end_minute=0 WHERE singleton`)
		}
		if e != nil {
			t.Fatal(e)
		}
	}
	// Synthetic fixture advances persisted anti-abuse timestamps between cases,
	// keeping every request row/dedupe; no cardinality or unread manipulation.
	advance := func() {
		t.Helper()
		if _, e = mdb.Exec(ctx, `UPDATE messenger_voice_ring_requests SET created_at=created_at-interval '2 minutes',expires_at=expires_at-interval '2 minutes'`); e != nil {
			t.Fatal(e)
		}
		calls.Store(0)
	}
	same := func(got, want []byte) {
		t.Helper()
		if !bytes.Equal(got, want) {
			t.Fatal("sender learned private suppression state")
		}
	}
	none := func(wait time.Duration) {
		t.Helper()
		select {
		case got := <-events:
			t.Fatal("unexpected ring", got.Type)
		case <-time.After(wait):
		}
	}
	policy(false)
	id := platform.RandomID()
	accepted := ring(id)
	select {
	case got := <-events:
		if got.Type != "voice.ring" || got.RingID != id || got.AccountID != a.cap.Subject {
			t.Fatal("wrong active recipient event")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("clear ring absent")
	}
	if calls.Load() != 2 {
		t.Fatal("expected reservation and dispatch projection")
	}
	same(ring(id), accepted)
	none(80 * time.Millisecond)
	advance()
	policy(true)
	same(ring(platform.RandomID()), accepted)
	none(100 * time.Millisecond)
	if calls.Load() != 1 {
		t.Fatal("quiet at reservation must not dispatch")
	}
	advance()
	policy(false)
	mode.Store(2)
	same(ring(platform.RandomID()), accepted)
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("dispatch race not entered")
	}
	policy(true)
	release <- struct{}{}
	none(150 * time.Millisecond)
	advance()
	policy(false)
	mode.Store(3)
	same(ring(platform.RandomID()), accepted)
	none(900 * time.Millisecond)
	advance()
	mode.Store(4)
	same(ring(platform.RandomID()), accepted)
	none(150 * time.Millisecond)
	advance()
	mode.Store(6)
	same(ring(platform.RandomID()), accepted)
	none(150 * time.Millisecond)
	advance()
	mode.Store(5)
	same(ring(platform.RandomID()), accepted)
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("post-projection session race not entered")
	}
	if _, e = db.Exec(ctx, `DELETE FROM phara_web_sessions WHERE platform_session_id=$1::uuid`, b.cap.SessionID); e != nil {
		t.Fatal(e)
	}
	release <- struct{}{}
	none(350 * time.Millisecond)
	after, e := store.UnreadCounts(ctx, b.cap.Subject)
	if e != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("unread changed through quiet gate")
	}
	var requests, messages, receipts int64
	if e = mdb.QueryRow(ctx, `SELECT (SELECT count(*) FROM messenger_voice_ring_requests),(SELECT count(*) FROM messenger_messages),(SELECT count(*) FROM messenger_receipt_checkpoints)`).Scan(&requests, &messages, &receipts); e != nil || requests != 7 || messages != 0 || receipts != 0 {
		t.Fatal("durable ring/request or message/receipt semantics changed", requests, messages, receipts, e)
	}
	t.Log("actual quiet dispatch HTTP/WS: clear + duplicate, reservation denial, dispatch policy race, timeout/malformed/foreign response, post-projection session revoke, identical sender response and unread unchanged")
}
