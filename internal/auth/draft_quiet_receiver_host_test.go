//go:build phara_quiet_hours_fixture

package auth

// TEST ONLY. Synthetic receiver protocol over actual browser WebSocket and
// two independently migrated disposable PostgreSQL databases. There is no
// production route, actual ring, audio, configuration or registered migration.
import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/messenger"
	"phara/internal/platform"
)

type receiverFenceFrame struct {
	Type       string `json:"type"`
	Connection string `json:"connection"`
	Epoch      int64  `json:"epoch"`
	ID         string `json:"id,omitempty"`
}
type receiverFencePeer struct {
	socket *websocket.Conn
	id     string
}
type receiverFencePending struct {
	frame receiverFenceFrame
	ack   chan struct{}
}
type receiverFenceState struct {
	mu      sync.Mutex
	peer    *receiverFencePeer
	pending *receiverFencePending
	epoch   int64
	blocked bool
}

func (f *receiverFenceState) writeLocked(p *receiverFencePeer, x receiverFenceFrame) bool {
	if p == nil || f.peer != p {
		return false
	}
	_ = p.socket.SetWriteDeadline(time.Now().Add(150 * time.Millisecond))
	if p.socket.WriteJSON(x) != nil {
		_ = p.socket.Close()
		f.peer = nil
		return false
	}
	return true
}
func (f *receiverFenceState) ack(p *receiverFencePeer, x receiverFenceFrame) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.peer != p || f.pending == nil || x.Type != "ack" || x.Connection != p.id || x.Epoch != f.pending.frame.Epoch || x.ID != f.pending.frame.ID {
		return
	}
	select {
	case <-f.pending.ack:
	default:
		close(f.pending.ack)
	}
}

func TestDraftQuietReceiverFenceBrowser(t *testing.T) {
	if os.Getenv("PHARA_TEST_QUIET_RECEIVER_HOST") != "1" {
		t.Skip("requires explicit hosted receiver fixture")
	}
	if os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || os.Getenv("PHARA_LOCAL_SYNTHETIC") != "1" || os.Getenv("PHARA_TEST_QUIET_RECEIVER_ARTIFACTS") != "/fixture" {
		t.Fatal("not exact disposable hosted fixture")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	pool := func(name, env string) *pgxpool.Pool {
		raw := os.Getenv(env)
		cfg, e := pgxpool.ParseConfig(raw)
		if raw == "" || e != nil || cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.Database != name || len(cfg.ConnConfig.Fallbacks) != 0 {
			t.Fatal("not disposable receiver database")
		}
		db, e := pgxpool.NewWithConfig(ctx, cfg)
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(db.Close)
		return db
	}
	db := pool("phara_quiet_receiver_owner_fixture", "PHARA_TEST_QUIET_RECEIVER_OWNER_URL")
	mdb := pool("phara_quiet_receiver_messenger_fixture", "PHARA_TEST_QUIET_RECEIVER_MESSENGER_URL")
	var empty bool
	var schema int
	var scope string
	if e := db.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM phara_accounts),(SELECT max(version) FROM phara_schema_migrations),server_scope::text FROM phara_platform_config WHERE singleton`).Scan(&empty, &schema, &scope); e != nil || !empty || schema != 67 {
		t.Fatal("unexpected disposable owner base", e)
	}
	for _, name := range []string{"drafts-notification-quiet-hours.sql", "drafts-notification-quiet-hours-reservation.sql"} {
		raw, e := os.ReadFile("../../docs/" + name)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = db.Exec(ctx, string(raw)); e != nil {
			t.Fatal(e)
		}
	}
	store := messenger.Store{DB: mdb, Scope: scope}
	if e := store.Migrate(ctx); e != nil {
		t.Fatal(e)
	}
	// Only synthetic envelope state, no schedule, credentials or sender-visible
	// reason. Independent Messenger DB does not hold owner identity tables.
	if _, e := mdb.Exec(ctx, `CREATE TABLE fixture_receiver_envelopes(id uuid PRIMARY KEY,connection uuid NOT NULL,epoch bigint NOT NULL,state text NOT NULL CHECK(state IN ('queued','sent','invalidated')))`); e != nil {
		t.Fatal(e)
	}
	listener, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer listener.Close()
	origin := "http://" + listener.Addr().String()
	svc, e := New(db, origin, base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if e != nil {
		t.Fatal(e)
	}
	reader, e := NewPlatformReader(db, origin)
	if e != nil {
		t.Fatal(e)
	}
	pub, priv, e := ed25519.GenerateKey(nil)
	if e != nil {
		t.Fatal(e)
	}
	key := bytes.Repeat([]byte{49}, 32)
	facade, e := NewPlatformFacade(reader, PlatformConfig{Scope: scope, Signer: platform.Signer{KeyID: "receiver-fixture", Key: priv}, Keys: map[string]ed25519.PublicKey{"receiver-fixture": pub}, GatewayKey: bytes.Repeat([]byte{50}, 32), ServiceKey: key, WorkspaceOrigin: origin, MessengerOrigin: origin})
	if e != nil {
		t.Fatal(e)
	}
	now := time.Now().UTC()
	var account int64
	if e = db.QueryRow(ctx, `INSERT INTO phara_accounts(email,activated_at,totp_secret) VALUES('receiver@example.test',$1,'') RETURNING id`, now).Scan(&account); e != nil {
		t.Fatal(e)
	}
	cookie, digest := newToken()
	if _, e = db.Exec(ctx, `INSERT INTO phara_web_sessions(token_hash,account_id,expires_at) VALUES($1,$2,$3)`, digest, account, now.Add(time.Hour)); e != nil {
		t.Fatal(e)
	}
	session, e := reader.session(ctx, false, digest)
	if e != nil {
		t.Fatal(e)
	}
	ticket, e := facade.config.Signer.Issue(session.Capability, now, scope, session.Expires)
	if e != nil {
		t.Fatal(e)
	}
	owner := draftQuietOwner{service: svc, config: facade}
	ownerMux := http.NewServeMux()
	ownerMux.HandleFunc("POST "+draftQuietPermitRoute, owner.permit)
	ownerHTTP := httptest.NewServer(ownerMux)
	defer ownerHTTP.Close()
	ownerClient := platform.InternalClient(800 * time.Millisecond)
	permit := func(c context.Context, id, op string) bool {
		raw, _ := json.Marshal(map[string]any{"recipientTicket": ticket, "recipient": account, "dispatchId": id, "operation": op})
		req, e := http.NewRequestWithContext(c, "POST", ownerHTTP.URL+draftQuietPermitRoute, bytes.NewReader(raw))
		if e != nil {
			return false
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+base64.StdEncoding.EncodeToString(key))
		res, e := ownerClient.Do(req)
		if e != nil {
			return false
		}
		defer res.Body.Close()
		body, e := io.ReadAll(io.LimitReader(res.Body, 1025))
		if e != nil || len(body) != 0 || res.Header.Get("Cache-Control") != "no-store" {
			return false
		}
		return op == "reserve" && res.StatusCode == 202 || op == "consume" && res.StatusCode == 204
	}
	state := &receiverFenceState{epoch: 1}
	controlKey, _ := newToken()
	finished := make(chan struct{})
	var once sync.Once
	var held atomic.Bool
	releaseHold := make(chan struct{}, 1)
	// The only browser identity is the synthetic HttpOnly current session. A
	// replacement WS cannot inherit old connection ids or queued envelopes.
	mux := http.NewServeMux()
	html := []byte(`<!doctype html><meta charset="utf-8"><title>Synthetic receiver</title><p id="status">fixture</p><script type="module" src="/receiver.js"></script>`)
	script, e := os.ReadFile("/fixture/receiver.js")
	if e != nil || len(script) == 0 || len(script) > 1<<20 {
		t.Fatal("invalid fixture asset", e)
	}
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" || r.URL.RawQuery != "" {
			http.NotFound(w, r)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "phara_session", Value: cookie, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; connect-src 'self' ws://"+listener.Addr().String()+"; script-src 'self'; frame-ancestors 'none'")
		_, _ = w.Write(html)
	})
	mux.HandleFunc("GET /receiver.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "text/javascript")
		_, _ = w.Write(script)
	})
	ws := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool {
		return len(r.Header.Values("Origin")) == 1 && r.Header.Get("Origin") == origin
	}}
	mux.HandleFunc("GET /receiver", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" || r.URL.ForceQuery {
			http.NotFound(w, r)
			return
		}
		token := svc.cookieToken(r, "phara_session")
		c, cancel := context.WithTimeout(r.Context(), 500*time.Millisecond)
		defer cancel()
		current, e := reader.session(c, false, hashToken(token))
		if e != nil || current.Capability.Subject != account || current.Capability.SessionID != session.Capability.SessionID || current.Capability.SessionEpoch != session.Capability.SessionEpoch {
			invalidCredentials(w)
			return
		}
		state.mu.Lock()
		if state.peer != nil || state.blocked {
			state.mu.Unlock()
			respond(w, 409, map[string]string{"error": "unavailable"})
			return
		}
		sock, e := ws.Upgrade(w, r, nil)
		if e != nil {
			state.mu.Unlock()
			return
		}
		p := &receiverFencePeer{socket: sock, id: platform.RandomID()}
		state.peer = p
		ready := state.writeLocked(p, receiverFenceFrame{Type: "sync", Connection: p.id, Epoch: state.epoch})
		state.mu.Unlock()
		defer func() {
			state.mu.Lock()
			if state.peer == p {
				state.peer = nil
			}
			state.mu.Unlock()
			_ = sock.Close()
		}()
		if !ready {
			return
		}
		sock.SetReadLimit(512)
		for {
			kind, raw, e := sock.ReadMessage()
			if e != nil {
				return
			}
			var x receiverFenceFrame
			if kind != websocket.TextMessage || !platform.DecodeStrictJSON(raw, &x) {
				continue
			}
			state.ack(p, x)
		}
	})
	// Runner-only control API; browser never receives the key. It is an
	// orchestrator for deliberate synthetic races, not a released owner writer.
	mux.HandleFunc("POST /fixture-control", func(w http.ResponseWriter, r *http.Request) {
		if len(r.Header.Values("Origin")) != 0 || r.URL.RawQuery != "" || len(r.Header.Values("X-Phara-Fixture-Control")) != 1 || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Phara-Fixture-Control")), []byte(controlKey)) != 1 {
			respond(w, 403, map[string]string{"error": "fixture"})
			return
		}
		var in struct {
			Operation  string `json:"operation"`
			ID         string `json:"id"`
			Connection string `json:"connection"`
			Epoch      int64  `json:"epoch"`
		}
		if !readJSON(w, r, &in, 512) {
			return
		}
		type result struct {
			Status     string `json:"status"`
			ID         string `json:"id,omitempty"`
			Connection string `json:"connection,omitempty"`
			Epoch      int64  `json:"epoch,omitempty"`
		}
		out := result{Status: "denied"}
		switch in.Operation {
		case "state":
			state.mu.Lock()
			out.Epoch = state.epoch
			if state.peer != nil {
				out.Connection = state.peer.id
				out.Status = "connected"
			} else {
				out.Status = "disconnected"
			}
			state.mu.Unlock()
		case "hold-state":
			if held.Load() {
				out.Status = "held"
			}
		case "release-hold":
			if held.Load() {
				select {
				case releaseHold <- struct{}{}:
					out.Status = "released"
				default:
				}
			}
		case "admit", "admit-hold":
			state.mu.Lock()
			p, epoch, blocked := state.peer, state.epoch, state.blocked
			state.mu.Unlock()
			if p == nil || blocked {
				break
			}
			id := platform.RandomID()
			if !permit(r.Context(), id, "reserve") || !permit(r.Context(), id, "consume") {
				break
			}
			// Deliberately pause after actual owner consume committed and
			// before independent queue admission. This is the post-commit gap.
			if in.Operation == "admit-hold" {
				if !held.CompareAndSwap(false, true) {
					break
				}
				released := false
				select {
				case <-releaseHold:
					released = true
				case <-r.Context().Done():
				case <-time.After(3 * time.Second):
				}
				held.Store(false)
				if !released {
					break
				}
			}
			state.mu.Lock()
			if state.peer == p && state.epoch == epoch && !state.blocked {
				if _, e := mdb.Exec(r.Context(), `INSERT INTO fixture_receiver_envelopes(id,connection,epoch,state) VALUES($1::uuid,$2::uuid,$3,'queued')`, id, p.id, epoch); e == nil {
					out = result{Status: "admitted", ID: id, Connection: p.id, Epoch: epoch}
				}
			}
			state.mu.Unlock()
		case "emit":
			if !platform.ValidID(in.ID) {
				break
			}
			state.mu.Lock()
			p := state.peer
			if p != nil && !state.blocked {
				row, e := mdb.Exec(r.Context(), `UPDATE fixture_receiver_envelopes SET state='sent' WHERE id=$1::uuid AND connection=$2::uuid AND epoch=$3 AND state='queued'`, in.ID, p.id, state.epoch)
				if e == nil && row.RowsAffected() == 1 && state.writeLocked(p, receiverFenceFrame{Type: "candidate", Connection: p.id, Epoch: state.epoch, ID: in.ID}) {
					out.Status = "sent"
				}
			}
			state.mu.Unlock()
		case "inject-stale": // deliberate fault injection, inaccessible to browser
			if !platform.ValidID(in.ID) || !platform.ValidID(in.Connection) || in.Epoch <= 0 {
				break
			}
			state.mu.Lock()
			if p := state.peer; p != nil && state.writeLocked(p, receiverFenceFrame{Type: "candidate", Connection: in.Connection, Epoch: in.Epoch, ID: in.ID}) {
				out.Status = "injected"
			}
			state.mu.Unlock()
		case "quiet", "clear", "revoke":
			// Freeze new dispatch first. No owner DB lock is held during WS wait.
			state.mu.Lock()
			if state.blocked {
				state.mu.Unlock()
				break
			}
			state.blocked = true
			state.mu.Unlock()
			var e error
			if in.Operation == "revoke" {
				_, e = db.Exec(r.Context(), `DELETE FROM phara_web_sessions WHERE token_hash=$1`, digest)
			} else if in.Operation == "quiet" {
				now := time.Now().UTC()
				minute := now.Hour()*60 + now.Minute()
				_, e = db.Exec(r.Context(), `UPDATE phara_draft_notification_quiet_policy SET version=version+1,mandatory=true,enabled=true,zone='UTC',start_minute=$1,end_minute=$2 WHERE singleton`, (minute+1439)%1440, (minute+2)%1440)
			} else {
				_, e = db.Exec(r.Context(), `UPDATE phara_draft_notification_quiet_policy SET version=version+1,mandatory=true,enabled=false,zone='UTC',start_minute=0,end_minute=0 WHERE singleton`)
			}
			if e != nil {
				state.mu.Lock()
				state.blocked = false
				state.mu.Unlock()
				respond(w, 500, map[string]string{"error": "fixture"})
				return
			}
			// Owner commit already happened. Drain receipt is a separate outcome, not
			// rollback or atomic network visibility. Retire queued generation first.
			state.mu.Lock()
			state.epoch++
			_, e = mdb.Exec(r.Context(), `UPDATE fixture_receiver_envelopes SET state='invalidated' WHERE state='queued'`)
			p := state.peer
			pending := &receiverFencePending{frame: receiverFenceFrame{Type: "fence", Epoch: state.epoch, ID: platform.RandomID()}, ack: make(chan struct{})}
			sent := false
			if e == nil && p != nil {
				pending.frame.Connection = p.id
				state.pending = pending
				sent = state.writeLocked(p, pending.frame)
			}
			state.mu.Unlock()
			out.Status = "committed-unconfirmed"
			if sent {
				timer := time.NewTimer(450 * time.Millisecond)
				select {
				case <-pending.ack:
					out.Status = "committed-acked"
				case <-timer.C:
				case <-r.Context().Done():
				}
				timer.Stop()
			}
			state.mu.Lock()
			state.pending = nil
			if out.Status != "committed-acked" || in.Operation == "revoke" {
				if state.peer != nil {
					_ = state.peer.socket.Close()
					state.peer = nil
				}
			}
			// A storage failure leaves dispatch permanently blocked in this fixture
			// rather than treating an unverified queue as safe.
			if e == nil {
				state.blocked = false
			}
			out.Epoch = state.epoch
			state.mu.Unlock()
		case "finish":
			var version, queued, invalidated, consumed int
			if e := db.QueryRow(r.Context(), `SELECT max(version) FROM phara_schema_migrations`).Scan(&version); e != nil || version != 67 {
				respond(w, 500, map[string]string{"error": "ledger"})
				return
			}
			if e := mdb.QueryRow(r.Context(), `SELECT count(*) FILTER(WHERE state='queued'),count(*) FILTER(WHERE state='invalidated') FROM fixture_receiver_envelopes`).Scan(&queued, &invalidated); e != nil || queued != 0 || invalidated < 1 {
				respond(w, 409, map[string]string{"error": "queue"})
				return
			}
			if e := db.QueryRow(r.Context(), `SELECT count(*) FROM phara_draft_quiet_dispatch_reservations WHERE state='consumed'`).Scan(&consumed); e != nil || consumed < 3 {
				respond(w, 409, map[string]string{"error": "permits"})
				return
			}
			out.Status = "finished"
			once.Do(func() { close(finished) })
		default:
			respond(w, 400, map[string]string{"error": "fixture"})
			return
		}
		respond(w, 200, out)
	})
	restricted := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, e := net.SplitHostPort(r.RemoteAddr)
		if e != nil || host != "127.0.0.1" || r.Host != listener.Addr().String() {
			respond(w, 403, map[string]string{"error": "fixture"})
			return
		}
		mux.ServeHTTP(w, r)
	})
	server := &http.Server{Handler: restricted, ReadHeaderTimeout: 2 * time.Second, ReadTimeout: 4 * time.Second, WriteTimeout: 4 * time.Second, MaxHeaderBytes: 8192}
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()
	defer server.Close()
	ready, _ := json.Marshal(map[string]string{"origin": origin, "controlKey": controlKey, "kind": "synthetic-receiver-fence"})
	if e = os.WriteFile("/fixture/ready.tmp", ready, 0644); e != nil {
		t.Fatal(e)
	}
	if e = os.Rename("/fixture/ready.tmp", "/fixture/ready.json"); e != nil {
		t.Fatal(e)
	}
	select {
	case <-finished:
	case e := <-serveErr:
		t.Fatal("fixture server failed", e)
	case <-ctx.Done():
		t.Fatal("receiver fixture did not finish")
	}
	// Ensure no credentials, schedule, sender-visible policy or production WS
	// API changes. This fixture has a single cooperative browser receiver.
	state.mu.Lock()
	if state.peer != nil {
		_ = state.peer.socket.Close()
	}
	state.mu.Unlock()
	shutdown, stop := context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()
	if e = server.Shutdown(shutdown); e != nil {
		t.Fatal(e)
	}
	t.Log("actual owner permits and independent Messenger PG queue + browser WS receiver: fence ACK distinguishes committed-acked/unconfirmed, stale/duplicate and reconnect rejected, bounded timeout, session revoke, no schema activation")
}

// Verify exact connection/fence identity; wrong ACK cannot release a drain.
func TestDraftQuietReceiverFenceAckBinding(t *testing.T) {
	p := &receiverFencePeer{id: platform.RandomID()}
	other := &receiverFencePeer{id: platform.RandomID()}
	frame := receiverFenceFrame{Type: "fence", Connection: p.id, Epoch: 8, ID: platform.RandomID()}
	f := receiverFenceState{peer: p, pending: &receiverFencePending{frame: frame, ack: make(chan struct{})}}
	x := frame
	x.Type = "ack"
	wrong := x
	wrong.ID = platform.RandomID()
	f.ack(p, wrong)
	wrong = x
	wrong.Epoch--
	f.ack(p, wrong)
	f.ack(other, x)
	select {
	case <-f.pending.ack:
		t.Fatal("wrong ack accepted")
	default:
	}
	f.ack(p, x)
	f.ack(p, x)
	select {
	case <-f.pending.ack:
	default:
		t.Fatal("exact ack missing")
	}
}
