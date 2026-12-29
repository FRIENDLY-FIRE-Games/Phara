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
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/messenger"
	"phara/internal/platform"
)

type multiReceiverPeer struct {
	socket     *websocket.Conn
	id, ticket string
}
type multiReceiverBarrier struct {
	expected map[string]receiverFenceFrame
	acked    map[string]bool
	done     chan struct{}
}
type multiReceiverGroup struct {
	account, epoch int64
	phase          string
	peers          map[string]*multiReceiverPeer
	barrier        *multiReceiverBarrier
}

func (g *multiReceiverGroup) send(p *multiReceiverPeer, x receiverFenceFrame) bool {
	if p == nil || g.peers[p.id] != p {
		return false
	}
	_ = p.socket.SetWriteDeadline(time.Now().Add(100 * time.Millisecond))
	if p.socket.WriteJSON(x) != nil {
		_ = p.socket.Close()
		delete(g.peers, p.id)
		return false
	}
	return true
}
func (g *multiReceiverGroup) closePeers() {
	for id, p := range g.peers {
		_ = p.socket.Close()
		delete(g.peers, id)
	}
}
func (g *multiReceiverGroup) ack(p *multiReceiverPeer, x receiverFenceFrame) {
	b := g.barrier
	if b == nil || g.peers[p.id] != p {
		return
	}
	want, ok := b.expected[p.id]
	if !ok || x.Type != "ack" || x.Connection != p.id || x.Epoch != want.Epoch || x.ID != want.ID || b.acked[p.id] {
		return
	}
	b.acked[p.id] = true
	if len(b.acked) == len(b.expected) {
		close(b.done)
	}
}
func TestDraftQuietMultiReceiverBrowser(t *testing.T) {
	if os.Getenv("PHARA_TEST_QUIET_MULTI_HOST") != "1" {
		t.Skip("requires explicit hosted receiver fixture")
	}
	if os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || os.Getenv("PHARA_LOCAL_SYNTHETIC") != "1" || os.Getenv("PHARA_TEST_QUIET_MULTI_ARTIFACTS") != "/fixture" {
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
	db := pool("phara_quiet_multi_owner_fixture", "PHARA_TEST_QUIET_MULTI_OWNER_URL")
	mdb := pool("phara_quiet_multi_messenger_fixture", "PHARA_TEST_QUIET_MULTI_MESSENGER_URL")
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
	if _, e := mdb.Exec(ctx, `CREATE TABLE fixture_multi_generations(recipient bigint PRIMARY KEY,epoch bigint NOT NULL CHECK(epoch>0),phase text NOT NULL CHECK(phase IN ('open','pending','unknown'))); CREATE TABLE fixture_multi_envelopes(id uuid PRIMARY KEY,recipient bigint NOT NULL,connection uuid NOT NULL,epoch bigint NOT NULL,state text NOT NULL CHECK(state IN ('queued','sent','invalidated')))`); e != nil {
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
	facade, e := NewPlatformFacade(reader, PlatformConfig{Scope: scope, Signer: platform.Signer{KeyID: "multi-receiver-fixture", Key: priv}, Keys: map[string]ed25519.PublicKey{"multi-receiver-fixture": pub}, GatewayKey: bytes.Repeat([]byte{50}, 32), ServiceKey: key, WorkspaceOrigin: origin, MessengerOrigin: origin})
	if e != nil {
		t.Fatal(e)
	}
	now := time.Now().UTC()
	type actor struct {
		account         int64
		cookie, session string
		epoch           int64
	}
	actors := map[string]actor{}
	groups := map[int64]*multiReceiverGroup{}
	labels := map[string]int64{}
	for _, label := range []string{"a", "c"} {
		var a int64
		if e = db.QueryRow(ctx, `INSERT INTO phara_accounts(email,activated_at,totp_secret) VALUES($1,$2,'') RETURNING id`, label+"@receiver.test", now).Scan(&a); e != nil {
			t.Fatal(e)
		}
		labels[label] = a
		if _, e = mdb.Exec(ctx, `INSERT INTO fixture_multi_generations(recipient,epoch,phase) VALUES($1,1,'open')`, a); e != nil {
			t.Fatal(e)
		}
		groups[a] = &multiReceiverGroup{account: a, epoch: 1, phase: "open", peers: map[string]*multiReceiverPeer{}}
	}
	for route, label := range map[string]string{"a1": "a", "a2": "a", "c1": "c"} {
		account := labels[label]
		cookie, digest := newToken()
		if _, e = db.Exec(ctx, `INSERT INTO phara_web_sessions(token_hash,account_id,expires_at) VALUES($1,$2,$3)`, digest, account, now.Add(time.Hour)); e != nil {
			t.Fatal(e)
		}
		current, e := reader.session(ctx, false, digest)
		if e != nil {
			t.Fatal(e)
		}
		actors[route] = actor{account: account, cookie: cookie, session: current.Capability.SessionID, epoch: current.Capability.SessionEpoch}
	}
	if actors["a1"].session == actors["a2"].session {
		t.Fatal("not distinct actual sessions")
	}
	owner := draftQuietOwner{service: svc, config: facade}
	ownerMux := http.NewServeMux()
	ownerMux.HandleFunc("POST "+draftQuietPermitRoute, owner.permit)
	ownerHTTP := httptest.NewServer(ownerMux)
	defer ownerHTTP.Close()
	ownerClient := platform.InternalClient(800 * time.Millisecond)
	permit := func(c context.Context, account int64, p *multiReceiverPeer, id, op string) bool {
		raw, _ := json.Marshal(map[string]any{"recipientTicket": p.ticket, "recipient": account, "dispatchId": id, "operation": op})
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
	// The coordinator mutex protects only synthetic in-memory membership and
	// phase; the independent durable DB performs CAS; owner locks never span WS.
	var mu sync.Mutex
	controlKey, _ := newToken()
	finished := make(chan struct{})
	var once sync.Once
	mux := http.NewServeMux()
	html := []byte(`<!doctype html><meta charset="utf-8"><title>Synthetic multi receiver</title><p id="status">fixture</p><script type="module" src="/receiver.js"></script>`)
	script, e := os.ReadFile("/fixture/receiver.js")
	if e != nil || len(script) == 0 || len(script) > 1<<20 {
		t.Fatal("invalid fixture asset", e)
	}
	mux.HandleFunc("GET /fixture-page/{session}", func(w http.ResponseWriter, r *http.Request) {
		a, ok := actors[r.PathValue("session")]
		if !ok || r.URL.RawQuery != "" {
			http.NotFound(w, r)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "phara_session", Value: a.cookie, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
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
		c, stop := context.WithTimeout(r.Context(), 500*time.Millisecond)
		defer stop()
		current, e := reader.session(c, false, hashToken(token))
		if e != nil {
			invalidCredentials(w)
			return
		}
		var known bool
		for _, a := range actors {
			if a.account == current.Capability.Subject && a.session == current.Capability.SessionID && a.epoch == current.Capability.SessionEpoch {
				known = true
			}
		}
		if !known {
			invalidCredentials(w)
			return
		}
		ticket, e := facade.config.Signer.Issue(current.Capability, time.Now(), scope, current.Expires)
		if e != nil {
			invalidCredentials(w)
			return
		}
		mu.Lock()
		g := groups[current.Capability.Subject]
		if g == nil || g.phase != "open" || len(g.peers) >= 4 {
			mu.Unlock()
			respond(w, 409, map[string]string{"error": "unavailable"})
			return
		}
		sock, e := ws.Upgrade(w, r, nil)
		if e != nil {
			mu.Unlock()
			return
		}
		p := &multiReceiverPeer{socket: sock, id: platform.RandomID(), ticket: ticket}
		g.peers[p.id] = p
		ready := g.send(p, receiverFenceFrame{Type: "sync", Connection: p.id, Epoch: g.epoch})
		mu.Unlock()
		defer func() {
			mu.Lock()
			if g.peers[p.id] == p {
				delete(g.peers, p.id)
			}
			mu.Unlock()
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
			if kind == websocket.TextMessage && platform.DecodeStrictJSON(raw, &x) {
				mu.Lock()
				if groups[g.account] == g {
					g.ack(p, x)
				}
				mu.Unlock()
			}
		}
	})
	// Synthetic owner preference write follows the actual owner account lock
	// and CAS boundary, not the global shared policy; unrelated recipient
	// stays clear. It is runner-only, not a released settings writer.
	setQuiet := func(c context.Context, account int64, quiet bool) error {
		return pgx.BeginFunc(c, db, func(tx pgx.Tx) error {
			var id int64
			if e := tx.QueryRow(c, `SELECT id FROM phara_accounts WHERE id=$1 AND activated_at IS NOT NULL FOR UPDATE`, account).Scan(&id); e != nil {
				return e
			}
			p, e := draftQuietRead(c, tx, id)
			if e != nil {
				return e
			}
			if p.Policy.Mandatory {
				return draftQuietConflict
			}
			q := draftQuietDisabled()
			if quiet {
				now := time.Now().UTC()
				minute := now.Hour()*60 + now.Minute()
				q = draftQuietSchedule{Enabled: true, Zone: "UTC", Start: (minute + 1439) % 1440, End: (minute + 2) % 1440}
			}
			result, e := tx.Exec(c, `INSERT INTO phara_draft_notification_quiet_preferences(account_id,version,overridden,enabled,zone,start_minute,end_minute) VALUES($1,1,true,$2,$3,$4,$5) ON CONFLICT(account_id) DO UPDATE SET version=phara_draft_notification_quiet_preferences.version+1,overridden=true,enabled=EXCLUDED.enabled,zone=EXCLUDED.zone,start_minute=EXCLUDED.start_minute,end_minute=EXCLUDED.end_minute WHERE phara_draft_notification_quiet_preferences.version=$6`, id, q.Enabled, q.Zone, q.Start, q.End, p.Own.Version)
			if e != nil {
				return e
			}
			if result.RowsAffected() != 1 {
				return draftQuietConflict
			}
			return nil
		})
	}
	// Commit phase transition and queued generation retirement in the
	// independent Messenger DB. An error is never a successful drain.
	advance := func(c context.Context, g *multiReceiverGroup, phase string) error {
		return pgx.BeginFunc(c, mdb, func(tx pgx.Tx) error {
			row, e := tx.Exec(c, `UPDATE fixture_multi_generations SET epoch=epoch+1,phase=$3 WHERE recipient=$1 AND epoch=$2 AND phase='pending'`, g.account, g.epoch, phase)
			if e != nil {
				return e
			}
			if row.RowsAffected() != 1 {
				return draftQuietConflict
			}
			_, e = tx.Exec(c, `UPDATE fixture_multi_envelopes SET state='invalidated' WHERE recipient=$1 AND state='queued'`, g.account)
			return e
		})
	}
	finishPhase := func(c context.Context, g *multiReceiverGroup, from, to string) bool {
		row, e := mdb.Exec(c, `UPDATE fixture_multi_generations SET phase=$4 WHERE recipient=$1 AND epoch=$2 AND phase=$3`, g.account, g.epoch, from, to)
		if e != nil || row.RowsAffected() != 1 {
			return false
		}
		g.phase = to
		return true
	}
	mux.HandleFunc("POST /fixture-control", func(w http.ResponseWriter, r *http.Request) {
		if len(r.Header.Values("Origin")) != 0 || r.URL.RawQuery != "" || len(r.Header.Values("X-Phara-Fixture-Control")) != 1 || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Phara-Fixture-Control")), []byte(controlKey)) != 1 {
			respond(w, 403, map[string]string{"error": "fixture"})
			return
		}
		var in struct {
			Operation      string `json:"operation"`
			Target         string `json:"target"`
			Connection     string `json:"connection"`
			WireConnection string `json:"wireConnection"`
			ID             string `json:"id"`
			Epoch          int64  `json:"epoch"`
		}
		if !readJSON(w, r, &in, 512) {
			return
		}
		type result struct {
			Status       string `json:"status"`
			ID           string `json:"id,omitempty"`
			Connection   string `json:"connection,omitempty"`
			Epoch        int64  `json:"epoch,omitempty"`
			Peers        int    `json:"peers,omitempty"`
			Required     int    `json:"required,omitempty"`
			Acknowledged int    `json:"acknowledged,omitempty"`
			Phase        string `json:"phase,omitempty"`
		}
		out := result{Status: "denied"}
		account := labels[in.Target]
		if account == 0 && in.Operation != "finish" {
			respond(w, 400, map[string]string{"error": "fixture"})
			return
		}
		switch in.Operation {
		case "state":
			mu.Lock()
			g := groups[account]
			out = result{Status: "state", Epoch: g.epoch, Peers: len(g.peers), Phase: g.phase}
			if g.barrier != nil {
				out.Required = len(g.barrier.expected)
				out.Acknowledged = len(g.barrier.acked)
			}
			mu.Unlock()
		case "admit":
			mu.Lock()
			g := groups[account]
			p, epoch, phase := g.peers[in.Connection], g.epoch, g.phase
			mu.Unlock()
			if p == nil || phase != "open" {
				break
			}
			id := platform.RandomID()
			if !permit(r.Context(), account, p, id, "reserve") || !permit(r.Context(), account, p, id, "consume") {
				break
			}
			mu.Lock()
			if groups[account] == g && g.peers[p.id] == p && g.epoch == epoch && g.phase == "open" {
				if _, e := mdb.Exec(r.Context(), `INSERT INTO fixture_multi_envelopes(id,recipient,connection,epoch,state) VALUES($1::uuid,$2,$3::uuid,$4,'queued')`, id, account, p.id, epoch); e == nil {
					out = result{Status: "admitted", ID: id, Connection: p.id, Epoch: epoch}
				}
			}
			mu.Unlock()
		case "emit":
			if !platform.ValidID(in.ID) || !platform.ValidID(in.Connection) {
				break
			}
			mu.Lock()
			g := groups[account]
			p := g.peers[in.Connection]
			if p != nil && g.phase == "open" {
				row, e := mdb.Exec(r.Context(), `UPDATE fixture_multi_envelopes SET state='sent' WHERE id=$1::uuid AND recipient=$2 AND connection=$3::uuid AND epoch=$4 AND state='queued'`, in.ID, account, p.id, g.epoch)
				if e == nil && row.RowsAffected() == 1 && g.send(p, receiverFenceFrame{Type: "candidate", Connection: p.id, Epoch: g.epoch, ID: in.ID}) {
					out.Status = "sent"
				}
			}
			mu.Unlock()
		case "inject-stale": // test-only fault injection, not a normal send
			if !platform.ValidID(in.ID) || !platform.ValidID(in.WireConnection) || in.Epoch <= 0 {
				break
			}
			mu.Lock()
			g := groups[account]
			if p := g.peers[in.Connection]; p != nil && g.send(p, receiverFenceFrame{Type: "candidate", Connection: in.WireConnection, Epoch: in.Epoch, ID: in.ID}) {
				out.Status = "injected"
			}
			mu.Unlock()
		case "quiet", "clear", "crash-quiet":
			mu.Lock()
			g := groups[account]
			if g.phase != "open" || !finishPhase(r.Context(), g, "open", "pending") {
				mu.Unlock()
				break
			}
			// Snapshot all currently registered peers before owner commit. Missing
			// ACKs stay required even if those peers disconnect during the drain.
			snapshot := map[string]*multiReceiverPeer{}
			for id, p := range g.peers {
				snapshot[id] = p
			}
			mu.Unlock()
			if e := setQuiet(r.Context(), account, in.Operation != "clear"); e != nil {
				mu.Lock()
				_ = finishPhase(r.Context(), g, "pending", "unknown")
				g.closePeers()
				mu.Unlock()
				respond(w, 500, map[string]string{"error": "fixture"})
				return
			}
			// Owner is committed. A deliberately interrupted coordinator leaves the
			// durable phase pending before advancing/issuing cancellation frames.
			if in.Operation == "crash-quiet" {
				out.Status = "committed-pending"
				out.Required = len(snapshot)
				break
			}
			mu.Lock()
			if e := advance(r.Context(), g, "pending"); e != nil {
				_ = finishPhase(r.Context(), g, "pending", "unknown")
				g.closePeers()
				mu.Unlock()
				out.Status = "committed-unconfirmed"
				break
			}
			g.epoch++
			b := &multiReceiverBarrier{expected: map[string]receiverFenceFrame{}, acked: map[string]bool{}, done: make(chan struct{})}
			g.barrier = b
			for id := range snapshot {
				b.expected[id] = receiverFenceFrame{Type: "fence", Connection: id, Epoch: g.epoch, ID: platform.RandomID()}
			}
			deadline := time.Now().Add(900 * time.Millisecond)
			for id, p := range snapshot {
				if time.Now().Before(deadline) {
					_ = g.send(p, b.expected[id])
				}
			}
			mu.Unlock()
			confirmed := false
			if len(snapshot) > 0 {
				timer := time.NewTimer(max(time.Until(deadline), 0))
				select {
				case <-b.done:
					confirmed = true
				case <-timer.C:
				case <-r.Context().Done():
				}
				timer.Stop()
			}
			mu.Lock()
			out = result{Status: "committed-unconfirmed", Epoch: g.epoch, Required: len(b.expected), Acknowledged: len(b.acked)}
			// Even if all ACKs arrived, a failed durable completion is unconfirmed.
			if confirmed && len(b.acked) == len(b.expected) && finishPhase(r.Context(), g, "pending", "open") {
				out.Status = "committed-acked"
			} else {
				_ = finishPhase(r.Context(), g, "pending", "unknown")
				g.closePeers()
			}
			g.barrier = nil
			out.Phase = g.phase
			mu.Unlock()
		case "restart":
			// Test-only controlled coordinator replacement, from persisted phase not
			// in-memory counters. It cannot infer whether owner commit happened.
			mu.Lock()
			g := groups[account]
			var epoch int64
			var phase string
			if e := mdb.QueryRow(r.Context(), `SELECT epoch,phase FROM fixture_multi_generations WHERE recipient=$1`, account).Scan(&epoch, &phase); e != nil || phase != "pending" || g.barrier != nil {
				mu.Unlock()
				break
			}
			g.closePeers()
			replacement := &multiReceiverGroup{account: account, epoch: epoch, phase: phase, peers: map[string]*multiReceiverPeer{}}
			if e := advance(r.Context(), replacement, "unknown"); e != nil {
				mu.Unlock()
				respond(w, 500, map[string]string{"error": "fixture"})
				return
			}
			replacement.epoch++
			replacement.phase = "unknown"
			groups[account] = replacement
			out = result{Status: "restarted-unknown", Epoch: replacement.epoch, Phase: replacement.phase}
			mu.Unlock()
		case "reconcile":
			// Explicit synthetic recovery review: read authoritative owner current
			// state under its real locks, no schedule returned. Only then allow
			// new connections; every admission still uses fresh real owner permit.
			e := pgx.BeginFunc(r.Context(), db, func(tx pgx.Tx) error {
				var id int64
				if e := tx.QueryRow(r.Context(), `SELECT id FROM phara_accounts WHERE id=$1 AND activated_at IS NOT NULL FOR UPDATE`, account).Scan(&id); e != nil {
					return e
				}
				_, e := draftQuietRead(r.Context(), tx, id)
				return e
			})
			if e != nil {
				break
			}
			mu.Lock()
			g := groups[account]
			if g.phase == "unknown" && len(g.peers) == 0 && finishPhase(r.Context(), g, "unknown", "open") {
				out.Status = "reconciled"
			}
			mu.Unlock()
		case "finish":
			var version, queued, invalidated, consumed int
			if e := db.QueryRow(r.Context(), `SELECT max(version) FROM phara_schema_migrations`).Scan(&version); e != nil || version != 67 {
				respond(w, 500, map[string]string{"error": "ledger"})
				return
			}
			if e := mdb.QueryRow(r.Context(), `SELECT count(*) FILTER(WHERE state='queued'),count(*) FILTER(WHERE state='invalidated') FROM fixture_multi_envelopes`).Scan(&queued, &invalidated); e != nil || queued != 0 || invalidated < 2 {
				respond(w, 409, map[string]string{"error": "queue"})
				return
			}
			if e := db.QueryRow(r.Context(), `SELECT count(*) FROM phara_draft_quiet_dispatch_reservations WHERE state='consumed'`).Scan(&consumed); e != nil || consumed < 5 {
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
	ready, _ := json.Marshal(map[string]string{"origin": origin, "controlKey": controlKey, "kind": "synthetic-multi-receiver"})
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
		t.Fatal("multi receiver fixture did not finish")
	}
	mu.Lock()
	for _, g := range groups {
		g.closePeers()
	}
	mu.Unlock()
	shutdown, stop := context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()
	if e = server.Shutdown(shutdown); e != nil {
		t.Fatal(e)
	}
	t.Log("actual owner permits and multi-browser WS: all snapshotted receiver ACKs required, unrelated recipient unaffected, committed-unconfirmed timeout, durable pending restart unknown and explicit reconciliation, no schema activation")
}

func TestDraftQuietMultiReceiverAckBinding(t *testing.T) {
	a, b := &multiReceiverPeer{id: platform.RandomID()}, &multiReceiverPeer{id: platform.RandomID()}
	af, bf := receiverFenceFrame{Type: "ack", Connection: a.id, Epoch: 2, ID: platform.RandomID()}, receiverFenceFrame{Type: "ack", Connection: b.id, Epoch: 2, ID: platform.RandomID()}
	bar := &multiReceiverBarrier{expected: map[string]receiverFenceFrame{a.id: af, b.id: bf}, acked: map[string]bool{}, done: make(chan struct{})}
	g := &multiReceiverGroup{peers: map[string]*multiReceiverPeer{a.id: a, b.id: b}, barrier: bar}
	g.ack(a, bf)
	g.ack(b, af)
	g.ack(a, af)
	g.ack(a, af)
	select {
	case <-bar.done:
		t.Fatal("one peer satisfied another")
	default:
	}
	delete(g.peers, b.id)
	g.ack(b, bf)
	if len(bar.acked) != 1 {
		t.Fatal("disconnected peer acknowledged")
	}
	g.peers[b.id] = b
	g.ack(b, bf)
	select {
	case <-bar.done:
	default:
		t.Fatal("all exact ACKs missing")
	}
}
