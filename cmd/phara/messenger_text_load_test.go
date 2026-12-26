package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/messenger"
	"phara/internal/platform"
)

type textLoadConfig struct {
	Messages, Users, Cycles int
	Pace                    time.Duration
}

func textLoadSettings() (textLoadConfig, error) {
	c := textLoadConfig{Messages: 100000, Users: 50, Cycles: 16, Pace: 250 * time.Millisecond}
	for _, item := range []struct {
		name     string
		value    *int
		min, max int
	}{
		{"PHARA_MESSENGER_LOAD_MESSAGES", &c.Messages, 1000, 100000},
		{"PHARA_MESSENGER_LOAD_USERS", &c.Users, 4, 50},
		{"PHARA_MESSENGER_LOAD_CYCLES", &c.Cycles, 8, 80},
	} {
		if raw := os.Getenv(item.name); raw != "" {
			v, e := strconv.Atoi(raw)
			if e != nil || v < item.min || v > item.max {
				return c, fmt.Errorf("%s must be %d..%d", item.name, item.min, item.max)
			}
			*item.value = v
		}
	}
	if raw := os.Getenv("PHARA_MESSENGER_LOAD_PACE_MS"); raw != "" {
		v, e := strconv.Atoi(raw)
		if e != nil || v < 100 || v > 2000 {
			return c, fmt.Errorf("pace must be 100..2000ms")
		}
		c.Pace = time.Duration(v) * time.Millisecond
	}
	return c, nil
}

type textLoadSample struct {
	Duration time.Duration
	Bytes    int64
	Error    string
}
type textLoadOperation struct {
	Count         int            `json:"count"`
	Errors        int            `json:"errors"`
	OK            int            `json:"ok"`
	P50MS         float64        `json:"p50Ms"`
	P95MS         float64        `json:"p95Ms"`
	P99MS         float64        `json:"p99Ms"`
	MaxMS         float64        `json:"maxMs"`
	ResponseBytes int64          `json:"responseBytes"`
	ErrorKinds    map[string]int `json:"errorKinds,omitempty"`
}

func textLoadSummary(samples []textLoadSample) textLoadOperation {
	out := textLoadOperation{Count: len(samples), ErrorKinds: map[string]int{}}
	durations := make([]time.Duration, 0, len(samples))
	for _, s := range samples {
		out.ResponseBytes += s.Bytes
		if s.Error != "" {
			out.Errors++
			out.ErrorKinds[s.Error]++
		} else {
			out.OK++
			durations = append(durations, s.Duration)
		}
	}
	slices.Sort(durations)
	if len(durations) > 0 {
		percentile := func(n int) float64 {
			idx := (len(durations)*n+99)/100 - 1
			return float64(durations[max(0, idx)]) / float64(time.Millisecond)
		}
		out.P50MS = percentile(50)
		out.P95MS = percentile(95)
		out.P99MS = percentile(99)
		out.MaxMS = percentile(100)
	}
	return out
}

type textLoadMetrics struct {
	mu      sync.Mutex
	Samples map[string][]textLoadSample
}

func (m *textLoadMetrics) add(name string, s textLoadSample) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Samples[name] = append(m.Samples[name], s)
}

type textLoadActor struct {
	id     int64
	cookie string
}
type textLoadClient struct {
	client                             *http.Client
	platformURL, messengerURL, gateway string
}

func (c textLoadClient) request(ctx context.Context, method, path string, header http.Header, body any) (int, http.Header, []byte, error) {
	var payload []byte
	if body != nil {
		payload, _ = json.Marshal(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, path, bytes.NewReader(payload))
	if err != nil {
		return 0, nil, nil, err
	}
	req.Header = header.Clone()
	reply, err := c.client.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer reply.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(reply.Body, 8<<20))
	return reply.StatusCode, reply.Header, raw, err
}
func (c textLoadClient) ticket(ctx context.Context, a textLoadActor) (http.Header, error) {
	h := http.Header{}
	h.Set("Cookie", "phara_session="+a.cookie)
	h.Set("X-Phara-Gateway-Key", c.gateway)
	status, resp, _, err := c.request(ctx, "GET", c.platformURL+"/internal/platform/ticket", h, nil)
	if err != nil {
		return nil, err
	}
	if status != 204 {
		return nil, fmt.Errorf("ticket-http-%d", status)
	}
	h = http.Header{}
	h.Set("X-Phara-Account", fmt.Sprint(a.id))
	h.Set("X-Phara-Capability", resp.Get("X-Phara-Capability"))
	h.Set("Origin", "http://127.0.0.1:8080")
	h.Set("Content-Type", "application/json")
	return h, nil
}
func (c textLoadClient) api(ctx context.Context, method, path string, h http.Header, body any, expected int, out any) (int64, error) {
	status, _, raw, err := c.request(ctx, method, c.messengerURL+"/api/messenger/v1"+path, h, body)
	if err != nil {
		return int64(len(raw)), fmt.Errorf("transport")
	}
	if status != expected {
		return int64(len(raw)), fmt.Errorf("http-%d-wanted-%d", status, expected)
	}
	if out != nil && json.Unmarshal(raw, out) != nil {
		return int64(len(raw)), fmt.Errorf("invalid-json")
	}
	return int64(len(raw)), nil
}
func textDraft(text string) messenger.MessageInput {
	body, _ := json.Marshal(map[string]any{"type": "doc", "content": []any{map[string]any{"type": "paragraph", "content": []any{map[string]string{"type": "text", "text": text}}}}})
	return messenger.MessageInput{ClientMessageID: platform.RandomID(), SchemaVersion: 1, Body: body}
}

type textLoadChannel struct {
	id      string
	seed    int
	members []int64
	kind    string
}

func seedTextLoad(ctx context.Context, db *pgxpool.Pool, ch textLoadChannel) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		// Authorized fixture channel exists and is empty. Bulk seed bypasses send
		// intentionally; all measured writes use real HTTP and event transactions.
		var count int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM messenger_messages WHERE channel_id=$1::uuid`, ch.id).Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			return fmt.Errorf("seed channel not empty")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO messenger_channel_streams(channel_id,message_seq,event_seq) VALUES($1::uuid,$2,$2)`, ch.id, ch.seed); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO messenger_messages(channel_id,message_seq,author_id,client_message_id,created_at,schema_version,body_json,plain_text,request_hash)
    SELECT $1::uuid,n,($2::bigint[])[1+((n-1)%cardinality($2::bigint[]))],gen_random_uuid(),clock_timestamp(),1,
    jsonb_build_object('type','doc','content',jsonb_build_array(jsonb_build_object('type','paragraph','content',jsonb_build_array(jsonb_build_object('type','text','text','fixtureneedle item '||n))))),
    'fixtureneedle item '||n,decode(md5(n::text)||md5(n::text||'test'),'hex') FROM generate_series(1,$3::bigint) n`, ch.id, ch.members, ch.seed); err != nil {
			return err
		}
		if ch.kind != "direct" {
			if _, err := tx.Exec(ctx, `UPDATE messenger_messages m SET thread_root_id=r.id FROM messenger_messages r WHERE m.channel_id=$1::uuid AND r.channel_id=m.channel_id AND r.message_seq=1 AND m.message_seq>1 AND m.message_seq%7=0`, ch.id); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `INSERT INTO messenger_channel_event_log(channel_id,event_seq,event_type,message_id) SELECT channel_id,message_seq,'message.created',id FROM messenger_messages WHERE channel_id=$1::uuid`, ch.id)
		return err
	})
}
func testMessengerTextLoad(t *testing.T, ctx context.Context, identityDB, messengerDB *pgxpool.Pool, platformURL, messengerURL, restartURL string, gateway []byte) {
	t.Helper()
	cfg, err := textLoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	tc := textLoadClient{client: &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{MaxIdleConns: 100, MaxIdleConnsPerHost: 64, MaxConnsPerHost: 64, IdleConnTimeout: 30 * time.Second}}, platformURL: platformURL, messengerURL: messengerURL, gateway: base64.StdEncoding.EncodeToString(gateway)}
	defer tc.client.CloseIdleConnections()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	actors := make([]textLoadActor, cfg.Users)
	for i := range actors {
		var token [32]byte
		_, err = rand.Read(token[:])
		must(err)
		actors[i].cookie = base64.RawURLEncoding.EncodeToString(token[:])
		digest := sha256.Sum256([]byte(actors[i].cookie))
		must(identityDB.QueryRow(ctx, `INSERT INTO phara_accounts(email,totp_secret,activated_at) VALUES($1,$2,clock_timestamp()) RETURNING id`, fmt.Sprintf("text-load-%d@fixture.invalid", i), []byte{1}).Scan(&actors[i].id))
		_, err = identityDB.Exec(ctx, `INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES($1,$2,clock_timestamp()+interval '1 hour',true)`, digest[:], actors[i].id)
		must(err)
	}
	owner, err := tc.ticket(ctx, actors[0])
	must(err)
	setup := func(method, path string, h http.Header, body any, status int, out any) {
		t.Helper()
		_, err := tc.api(ctx, method, path, h, body, status, out)
		must(err)
	}
	makeChannel := func(vis string) string {
		var c messenger.Channel
		setup("POST", "/channels", owner, map[string]string{"kind": "text", "visibility": vis, "name": "Synthetic " + vis}, 201, &c)
		return c.ID
	}
	public, private := makeChannel("public"), makeChannel("private")
	var dm messenger.Channel
	setup("POST", fmt.Sprintf("/direct/%d", actors[1].id), owner, map[string]any{}, 200, &dm)
	members := make([]int64, 0, cfg.Users)
	for i, a := range actors {
		members = append(members, a.id)
		if i > 0 {
			h, e := tc.ticket(ctx, a)
			must(e)
			setup("POST", "/channels/"+public+"/join", h, map[string]any{}, 200, nil)
			if i < cfg.Users/2 {
				setup("PUT", fmt.Sprintf("/channels/%s/members/%d", private, a.id), owner, map[string]any{}, 204, nil)
			}
		}
	}
	channels := []textLoadChannel{{public, cfg.Messages * 60 / 100, members, "public"}, {private, cfg.Messages * 25 / 100, members[:cfg.Users/2], "private"}, {dm.ID, cfg.Messages - cfg.Messages*60/100 - cfg.Messages*25/100, members[:2], "direct"}}
	seedStart := time.Now()
	for _, ch := range channels {
		must(seedTextLoad(ctx, messengerDB, ch))
	}
	seedMS := float64(time.Since(seedStart)) / float64(time.Millisecond)
	_, err = messengerDB.Exec(ctx, `ANALYZE messenger_messages; ANALYZE messenger_channel_event_log; ANALYZE messenger_channel_members`)
	must(err)
	var seeded int
	must(messengerDB.QueryRow(ctx, `SELECT count(*) FROM messenger_messages WHERE channel_id=ANY($1::uuid[])`, []string{public, private, dm.ID}).Scan(&seeded))
	if seeded != cfg.Messages {
		t.Fatal("seed count", seeded)
	}
	owner, err = tc.ticket(ctx, actors[0])
	must(err)
	// Real bounded pagination over an old large stream, not loading every row.
	seen := map[string]bool{}
	before := int64(0)
	historyCount := 0
	for i := 0; i < 10; i++ {
		var page messenger.MessagePage
		setup("GET", fmt.Sprintf("/channels/%s/messages?before=%d&limit=50", public, before), owner, nil, 200, &page)
		if len(page.Messages) == 0 {
			t.Fatal("empty history page", i)
		}
		for n, m := range page.Messages {
			if seen[m.ID] || m.ThreadRootID != "" || n > 0 && m.Seq <= page.Messages[n-1].Seq || before > 0 && m.Seq >= before {
				t.Fatal("history cursor duplicate/order/thread leak")
			}
			seen[m.ID] = true
			historyCount++
		}
		if !page.More {
			break
		}
		if page.Before <= 0 || before > 0 && page.Before >= before {
			t.Fatal("history cursor did not move")
		}
		before = page.Before
	}
	// The private/DM outsider cannot infer data via any read surface.
	outsider, err := tc.ticket(ctx, actors[len(actors)-1])
	must(err)
	var privateID string
	must(messengerDB.QueryRow(ctx, `SELECT id::text FROM messenger_messages WHERE channel_id=$1::uuid AND message_seq=1`, private).Scan(&privateID))
	for _, p := range []string{"/channels/" + private + "/messages", "/channels/" + private + "/search?q=fixtureneedle", "/channels/" + private + "/message-contexts?ids=" + privateID, "/channels/" + private + "/message-status?ids=" + privateID, "/channels/" + private + "/events?after=0", "/channels/" + dm.ID + "/messages", "/messages/" + privateID + "/details"} {
		setup("GET", p, outsider, nil, 404, nil)
	}
	// Cross-channel reference in a public feed has no private source data for outsiders.
	source := messenger.Message{}
	var src struct {
		Message messenger.Message `json:"message"`
	}
	setup("GET", "/channels/"+private+"/messages/"+privateID, owner, nil, 200, &src)
	source = src.Message
	ref := textDraft("public fixture reference")
	ref.Reference = &messenger.MessageReferenceInput{Kind: "quote", ChannelID: private, MessageID: source.ID, Version: source.Version, Quote: &messenger.QuoteRange{Start: 0, End: 7}}
	var created messenger.MessageResult
	setup("POST", "/channels/"+public+"/messages", owner, ref, 201, &created)
	var hidden struct {
		Contexts []messenger.MessageContext `json:"contexts"`
	}
	setup("GET", "/channels/"+public+"/message-contexts?ids="+created.Message.ID, outsider, nil, 200, &hidden)
	if len(hidden.Contexts) != 1 || hidden.Contexts[0].Reference == nil || !hidden.Contexts[0].Reference.Unavailable || hidden.Contexts[0].Reference.MessageID != "" || hidden.Contexts[0].Reference.Text != "" {
		t.Fatal("private context leak")
	}
	metrics := &textLoadMetrics{Samples: map[string][]textLoadSample{}}
	// Measure actual HTTP operations. Ticket refresh is measured separately;
	// one worker per account, fixed think time, bounded cycles, no hidden retries.
	var peakHeap, peakSys atomic.Uint64
	monitorStop := make(chan struct{})
	monitorDone := make(chan struct{})
	go func() {
		defer close(monitorDone)
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		for {
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			for _, v := range []struct {
				p *atomic.Uint64
				n uint64
			}{{&peakHeap, m.HeapAlloc}, {&peakSys, m.Sys}} {
				for old := v.p.Load(); v.n > old && !v.p.CompareAndSwap(old, v.n); old = v.p.Load() {
				}
			}
			select {
			case <-monitorStop:
				return
			case <-tick.C:
			}
		}
	}()
	started := time.Now()
	var wg sync.WaitGroup
	var sentMu sync.Mutex
	sentIDs := map[string]bool{}
	for i, a := range actors {
		wg.Add(1)
		go func(i int, a textLoadActor) {
			defer wg.Done()
			var h http.Header
			var ticketAt time.Time
			var page messenger.MessagePage
			var last messenger.Message
			var lastSent messenger.MessageInput
			record := func(name string, fn func() (int64, error)) {
				at := time.Now()
				n, e := fn()
				sample := textLoadSample{Duration: time.Since(at), Bytes: n}
				if e != nil {
					sample.Error = e.Error()
				}
				metrics.add(name, sample)
			}
			for cycle := 0; cycle < cfg.Cycles; cycle++ {
				if ctx.Err() != nil {
					metrics.add("cancelled", textLoadSample{Error: "context-cancelled"})
					return
				}
				if h == nil || time.Since(ticketAt) > 30*time.Second {
					record("ticket", func() (int64, error) { var e error; h, e = tc.ticket(ctx, a); ticketAt = time.Now(); return 0, e })
					if h == nil {
						return
					}
				}
				// Users rotate through public and permitted private/DM channels. History
				// remains public for the receipt sequence to preserve exact proof scope.
				ch := public
				if cycle%4 == 3 && i < cfg.Users/2 {
					ch = private
					if i < 2 && cycle%8 == 7 {
						ch = dm.ID
					}
				}
				switch cycle % 8 {
				case 0:
					record("history", func() (int64, error) {
						return tc.api(ctx, "GET", fmt.Sprintf("/channels/%s/messages?limit=50", public), h, nil, 200, &page)
					})
				case 1:
					record("send", func() (int64, error) {
						lastSent = textDraft(fmt.Sprintf("load synthetic %d-%d", i, cycle))
						var result messenger.MessageResult
						n, e := tc.api(ctx, "POST", "/channels/"+public+"/messages", h, lastSent, 201, &result)
						if e == nil {
							last = result.Message
							sentMu.Lock()
							if sentIDs[last.ID] {
								e = fmt.Errorf("duplicate-created-id")
							}
							sentIDs[last.ID] = true
							sentMu.Unlock()
						}
						return n, e
					})
				case 2:
					record("send_retry", func() (int64, error) {
						var r messenger.MessageResult
						n, e := tc.api(ctx, "POST", "/channels/"+public+"/messages", h, lastSent, 200, &r)
						if e == nil && (r.Message.ID != last.ID || !r.Duplicate) {
							e = fmt.Errorf("retry-id-changed")
						}
						return n, e
					})
				case 3:
					record("search", func() (int64, error) {
						return tc.api(ctx, "GET", "/channels/"+ch+"/search?q=fixtureneedle&limit=25", h, nil, 200, nil)
					})
				case 4:
					record("read", func() (int64, error) {
						proofs := []messenger.ReceiptProof{}
						for _, m := range page.Messages {
							if m.AuthorID != a.id && m.ReceiptToken != "" {
								proofs = append(proofs, messenger.ReceiptProof{MessageID: m.ID, Token: m.ReceiptToken})
								if len(proofs) == 5 {
									break
								}
							}
						}
						if len(proofs) == 0 {
							return 0, fmt.Errorf("missing-recipient-proof")
						}
						return tc.api(ctx, "POST", "/channels/"+public+"/read", h, map[string]any{"receipts": proofs}, 204, nil)
					})
				case 5:
					record("reaction", func() (int64, error) {
						if len(page.Messages) == 0 {
							return 0, fmt.Errorf("missing-history")
						}
						return tc.api(ctx, "PUT", "/messages/"+page.Messages[0].ID+"/reactions/"+url.PathEscape("😀"), h, map[string]any{}, 204, nil)
					})
				case 6:
					record("unread", func() (int64, error) { return tc.api(ctx, "GET", "/unread", h, nil, 200, nil) })
				case 7:
					record("context", func() (int64, error) {
						return tc.api(ctx, "GET", "/channels/"+public+"/message-contexts?ids="+created.Message.ID, h, nil, 200, nil)
					})
				}
				timer := time.NewTimer(cfg.Pace)
				select {
				case <-ctx.Done():
					timer.Stop()
					return
				case <-timer.C:
				}
			}
		}(i, a)
	}
	wg.Wait()
	elapsed := time.Since(started)
	close(monitorStop)
	<-monitorDone
	var persisted int
	must(messengerDB.QueryRow(ctx, `SELECT count(*) FROM messenger_messages WHERE channel_id=$1::uuid AND message_seq>$2`, public, channels[0].seed).Scan(&persisted))
	if persisted != len(sentIDs)+1 {
		t.Errorf("created rows mismatch: %d != %d+reference", persisted, len(sentIDs))
	}
	// Separate connected two-device/restart burst measures real WS arrival.
	wsStats, wsErrors := textLoadWebsocket(t, ctx, tc, messengerDB, actors, public, restartURL, metrics)
	var dbSize int64
	must(messengerDB.QueryRow(ctx, `SELECT pg_database_size(current_database())`).Scan(&dbSize))
	operations := map[string]textLoadOperation{}
	total, totalErrors := 0, 0
	semantic := 0
	for name, samples := range metrics.Samples {
		s := textLoadSummary(samples)
		operations[name] = s
		if !strings.HasPrefix(name, "ws_") {
			total += s.Count
			totalErrors += s.Errors
			if name != "ticket" && name != "cancelled" {
				semantic += s.Count
			}
		}
	}
	missed := cfg.Users*cfg.Cycles - semantic
	if missed != 0 {
		t.Errorf("missed semantic attempts: %d", missed)
	}
	report := map[string]any{"fixtureMessages": seeded, "fixtureUsers": cfg.Users, "cyclesPerUser": cfg.Cycles, "paceMs": cfg.Pace.Milliseconds(), "seedMs": seedMS, "historyValidatedRows": historyCount, "mixedWallSeconds": elapsed.Seconds(), "operations": operations, "mixedAttempts": total, "plannedSemanticAttempts": cfg.Users * cfg.Cycles, "semanticAttempts": semantic, "missedSemanticAttempts": missed, "mixedErrors": totalErrors, "mixedOpsPerSecond": float64(total) / elapsed.Seconds(), "persistedUniqueSends": len(sentIDs), "dbSizeBytes": dbSize, "peakGoHeapBytes": peakHeap.Load(), "peakGoRuntimeSysBytes": peakSys.Load(), "cpuLogical": runtime.NumCPU(), "goVersion": runtime.Version(), "poolMaxConns": messengerDB.Config().MaxConns, "ws": wsStats, "wsErrors": wsErrors, "scope": "synthetic loopback in-process HTTP/WS + restricted PostgreSQL; Go heap includes server and harness, not PostgreSQL RSS; latency percentiles successful requests only; no production or workspace parallel comparison"}
	raw, _ := json.Marshal(report)
	t.Logf("MESSENGER_TEXT_LOAD_REPORT %s", raw)
	if totalErrors > 0 || wsErrors > 0 {
		t.Errorf("synthetic load errors mixed=%d ws=%d", totalErrors, wsErrors)
	}
}

type textSocketFrame struct {
	Type   string                   `json:"type"`
	Cursor int64                    `json:"cursor"`
	Events []messenger.MessageEvent `json:"events"`
}
type textSocketResult struct {
	IDs    map[string]bool
	Cursor int64
	Err    error
}

func textLoadSocket(ctx context.Context, base string, h http.Header, account int64, channel string, after int64) (*websocket.Conn, error) {
	conn, _, err := websocket.DefaultDialer.DialContext(ctx, "ws"+strings.TrimPrefix(base, "http")+"/api/messenger/v1/ws", h)
	if err != nil {
		return nil, err
	}
	if err = conn.WriteJSON(map[string]any{"type": "subscribe", "version": 1, "accountId": account, "channelId": channel, "after": after}); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}
func collectTextSocket(conn *websocket.Conn, account int64, channel string, after int64, want int, metric string, metrics *textLoadMetrics) textSocketResult {
	out := textSocketResult{IDs: map[string]bool{}, Cursor: after}
	// Fixed deadline bounds even if unrelated control frames keep arriving.
	_ = conn.SetReadDeadline(time.Now().Add(20 * time.Second))
	for len(out.IDs) < want {
		var frame textSocketFrame
		if err := conn.ReadJSON(&frame); err != nil {
			out.Err = err
			return out
		}
		if frame.Type != "events" {
			continue
		}
		if frame.Cursor < out.Cursor {
			out.Err = fmt.Errorf("non-monotonic-cursor")
			return out
		}
		for _, e := range frame.Events {
			if e.Type != "message.created" {
				continue
			}
			if e.Message == nil || e.Seq <= out.Cursor || out.IDs[e.Message.ID] {
				out.Err = fmt.Errorf("duplicate-or-invalid-created")
				return out
			}
			out.IDs[e.Message.ID] = true
			// Server-created timestamp to receive (same host clock); includes
			// transaction/commit time, not an invented exact commit instant.
			latency := time.Since(e.Message.CreatedAt)
			if latency < 0 {
				out.Err = fmt.Errorf("negative-server-clock")
				return out
			}
			metrics.add(metric, textLoadSample{Duration: latency, Bytes: int64(len(e.Message.Body))})
		}
		if frame.Cursor > out.Cursor {
			if err := conn.WriteJSON(map[string]any{"type": "ack", "version": 1, "accountId": account, "channelId": channel, "cursor": frame.Cursor}); err != nil {
				out.Err = err
				return out
			}
			out.Cursor = frame.Cursor
		}
	}
	if len(out.IDs) != want {
		out.Err = fmt.Errorf("unexpected-created-count")
	}
	return out
}
func textLoadWebsocket(t *testing.T, ctx context.Context, tc textLoadClient, db *pgxpool.Pool, actors []textLoadActor, channel, restartURL string, metrics *textLoadMetrics) (map[string]any, int) {
	t.Helper()
	result := map[string]any{"devices": 2, "restart": true}
	errorsCount := 0
	fail := func(err error) { errorsCount++; t.Logf("WS load assertion: %v", err) }
	receiver := actors[0]
	h, err := tc.ticket(ctx, receiver)
	if err != nil {
		fail(err)
		return result, errorsCount
	}
	var page messenger.MessagePage
	_, err = tc.api(ctx, "GET", "/channels/"+channel+"/messages?limit=1", h, nil, 200, &page)
	if err != nil {
		fail(err)
		return result, errorsCount
	}
	const live = 12
	const offline = 3
	start := page.ServerCursor
	a, err := textLoadSocket(ctx, tc.messengerURL, h, receiver.id, channel, start)
	if err != nil {
		fail(err)
		return result, errorsCount
	}
	b, err := textLoadSocket(ctx, tc.messengerURL, h, receiver.id, channel, start)
	if err != nil {
		a.Close()
		fail(err)
		return result, errorsCount
	}
	defer a.Close()
	defer b.Close()
	// Send workers and two independent readers run concurrently. No shared IDs
	// are used to fake delivery: every reader validates actual WS output.
	read := make(chan textSocketResult, 2)
	go func() {
		read <- collectTextSocket(a, receiver.id, channel, start, live, "ws_live_created_to_receive", metrics)
	}()
	go func() {
		read <- collectTextSocket(b, receiver.id, channel, start, live, "ws_live_created_to_receive", metrics)
	}()
	publish := func(n int, offset int) map[string]bool {
		expected := map[string]bool{}
		for i := 0; i < n; i++ {
			sender := actors[1+(i+offset)%(len(actors)-1)]
			header, e := tc.ticket(ctx, sender)
			if e != nil {
				fail(e)
				continue
			}
			var r messenger.MessageResult
			at := time.Now()
			size, e := tc.api(ctx, "POST", "/channels/"+channel+"/messages", header, textDraft(fmt.Sprintf("ws load %d", i+offset)), 201, &r)
			sample := textLoadSample{Duration: time.Since(at), Bytes: size}
			if e != nil {
				sample.Error = e.Error()
				fail(e)
			} else {
				expected[r.Message.ID] = true
			}
			metrics.add("ws_publish_http", sample)
		}
		return expected
	}
	expected := publish(live, 0)
	first, second := <-read, <-read
	validate := func(got textSocketResult, want map[string]bool) {
		if got.Err != nil {
			fail(got.Err)
		}
		if len(got.IDs) != len(want) {
			fail(fmt.Errorf("received %d expected %d", len(got.IDs), len(want)))
		}
		for id := range want {
			if !got.IDs[id] {
				fail(fmt.Errorf("missing committed ID"))
			}
		}
	}
	validate(first, expected)
	validate(second, expected)
	if first.Cursor != second.Cursor {
		fail(fmt.Errorf("device cursor mismatch"))
	}
	result["liveExpectedPerDevice"] = len(expected)
	result["liveReceivedA"] = len(first.IDs)
	result["liveReceivedB"] = len(second.IDs)
	if errorsCount > 0 {
		return result, errorsCount
	}
	waitAck := func(cursor int64) {
		deadline := time.Now().Add(2 * time.Second)
		for {
			var ack int64
			e := db.QueryRow(ctx, `SELECT COALESCE(max(event_seq),0) FROM messenger_stream_acknowledgements WHERE channel_id=$1::uuid AND account_id=$2`, channel, receiver.id).Scan(&ack)
			if e == nil && ack >= cursor {
				return
			}
			if time.Now().After(deadline) {
				fail(fmt.Errorf("persisted ACK missing"))
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	waitAck(second.Cursor)
	a.Close()
	b.Close()
	replayExpected := publish(offline, live)
	h, err = tc.ticket(ctx, receiver)
	if err != nil {
		fail(err)
		return result, errorsCount
	}
	resumed, err := textLoadSocket(ctx, restartURL, h, receiver.id, channel, second.Cursor)
	if err != nil {
		fail(err)
		return result, errorsCount
	}
	defer resumed.Close()
	replay := collectTextSocket(resumed, receiver.id, channel, second.Cursor, len(replayExpected), "ws_replay_created_to_receive", metrics)
	if replay.Err == nil {
		waitAck(replay.Cursor)
	}
	validate(replay, replayExpected)
	for id := range replay.IDs {
		if expected[id] {
			fail(fmt.Errorf("replayed previously acknowledged message"))
		}
	}
	result["offlineExpected"] = len(replayExpected)
	result["offlineReplayed"] = len(replay.IDs)
	result["resumedCursor"] = replay.Cursor
	return result, errorsCount
}

func TestTextLoadPercentile(t *testing.T) {
	samples := []textLoadSample{{Duration: 10 * time.Millisecond, Bytes: 3}, {Duration: 1 * time.Millisecond, Bytes: 2}, {Duration: 20 * time.Millisecond, Error: "bad", Bytes: 1}, {Duration: 5 * time.Millisecond, Bytes: 4}}
	s := textLoadSummary(samples)
	if s.Count != 4 || s.Errors != 1 || s.OK != 3 || s.P50MS != 5 || s.P95MS != 10 || s.MaxMS != 10 || s.ResponseBytes != 10 || s.ErrorKinds["bad"] != 1 {
		t.Fatal(s)
	}
}
