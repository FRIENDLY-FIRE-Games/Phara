package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/messenger"
	"phara/internal/platform"
)

func testMessengerMessages(t *testing.T, ctx context.Context, identityDB, messengerDB *pgxpool.Pool, scope, platformURL, messengerURL, restartURL string, gateway []byte, request func(string, string, http.Header, []byte) (int, http.Header, []byte)) {
	t.Helper()
	const prefix = "/api/messenger/v1"
	const origin = "http://127.0.0.1:8080"
	var versions string
	if err := messengerDB.QueryRow(ctx, `SELECT string_agg(version::text,',' ORDER BY version) FROM messenger_schema_migrations`).Scan(&versions); err != nil || versions != "1,2,3,4,5,6,7,8,9,10,11,12,13" {
		t.Fatal("M003 migration", versions, err)
	}
	type actor struct {
		id     int64
		header http.Header
		hash   [32]byte
	}
	makeActor := func(name string, seed byte) actor {
		t.Helper()
		var result actor
		if err := identityDB.QueryRow(ctx, `INSERT INTO phara_accounts(email,totp_secret,activated_at) VALUES($1,$2,clock_timestamp()) RETURNING id`, name+"@messages-fixture.invalid", []byte{1}).Scan(&result.id); err != nil {
			t.Fatal(err)
		}
		token := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{seed}, 32))
		result.hash = sha256.Sum256([]byte(token))
		if _, err := identityDB.Exec(ctx, `INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES($1,$2,clock_timestamp()+interval '1 hour',true)`, result.hash[:], result.id); err != nil {
			t.Fatal(err)
		}
		cookie := make(http.Header)
		cookie.Set("Cookie", "phara_session="+token)
		cookie.Set("X-Phara-Gateway-Key", base64.StdEncoding.EncodeToString(gateway))
		cookie.Set("X-Phara-Account", fmt.Sprint(result.id))
		code, h, _ := request("GET", platformURL+"/internal/platform/ticket", cookie, nil)
		if code != 204 {
			t.Fatal("fixture ticket", code)
		}
		result.header = make(http.Header)
		result.header.Set("X-Phara-Capability", h.Get("X-Phara-Capability"))
		result.header.Set("X-Phara-Account", fmt.Sprint(result.id))
		result.header.Set("Origin", origin)
		result.header.Set("Content-Type", "application/json")
		return result
	}
	owner, member, outsider := makeActor("message.owner", 61), makeActor("message.member", 62), makeActor("message.outsider", 63)
	// An authenticated account cannot reserve unlimited upgraded sockets before
	// subscribe; closing pending sockets must release the same shared budget.
	pendingHeaders := make(http.Header)
	pendingHeaders.Set("Origin", origin)
	pendingHeaders.Set("X-Phara-Capability", outsider.header.Get("X-Phara-Capability"))
	socketURL := strings.Replace(messengerURL, "http://", "ws://", 1) + prefix + "/ws"
	pendingSockets := make([]*websocket.Conn, 0, 8)
	for i := 0; i < 8; i++ {
		c, resp, err := websocket.DefaultDialer.DialContext(ctx, socketURL, pendingHeaders)
		if err != nil {
			if resp != nil {
				resp.Body.Close()
			}
			t.Fatal("pending socket", i, err)
		}
		pendingSockets = append(pendingSockets, c)
		defer c.Close()
	}
	if c, resp, err := websocket.DefaultDialer.DialContext(ctx, socketURL, pendingHeaders); err == nil {
		c.Close()
		t.Fatal("ninth pending socket accepted")
	} else if resp == nil || resp.StatusCode != 429 {
		t.Fatal("unexpected pending admission denial", err)
	} else {
		resp.Body.Close()
	}
	for _, c := range pendingSockets {
		c.Close()
	}

	call := func(method, path string, a actor, body any, expected int) []byte {
		t.Helper()
		var data []byte
		if body != nil {
			data, _ = json.Marshal(body)
		}
		code, h, raw := request(method, messengerURL+prefix+path, a.header, data)
		// The real server limits spam across devices. Preserve the same
		// clientMessageId while waiting for the normal Retry-After window.
		for retry := 0; code == 429 && expected != 429 && retry < 4; retry++ {
			time.Sleep(time.Second)
			code, h, raw = request(method, messengerURL+prefix+path, a.header, data)
		}
		if code != expected {
			t.Fatalf("%s %s: got %d expected %d: %s", method, path, code, expected, raw)
		}
		if h.Get("Cache-Control") != "no-store" {
			t.Fatal("private message result cacheable")
		}
		return raw
	}
	parse := func(raw []byte, target any) {
		t.Helper()
		if err := json.Unmarshal(raw, target); err != nil {
			t.Fatal(err)
		}
	}
	create := func(vis, name string) messenger.Channel {
		var c messenger.Channel
		parse(call("POST", "/channels", owner, map[string]string{"kind": "text", "visibility": vis, "name": name}, 201), &c)
		return c
	}
	channel, publicChannel := create("private", "Message private test"), create("public", "Message public test")
	path := "/channels/" + channel.ID
	plain := func(value string) json.RawMessage {
		body, _ := json.Marshal(map[string]any{"type": "doc", "content": []any{map[string]any{"type": "paragraph", "content": []any{map[string]string{"type": "text", "text": value}}}}})
		return body
	}
	input := func(value string) messenger.MessageInput {
		return messenger.MessageInput{ClientMessageID: platform.RandomID(), SchemaVersion: 1, Body: plain(value)}
	}
	send := func(a actor, channelID string, in messenger.MessageInput, status int) messenger.MessageResult {
		var result messenger.MessageResult
		parse(call("POST", "/channels/"+channelID+"/messages", a, in, status), &result)
		return result
	}
	history := func(a actor, id, query string) messenger.MessagePage {
		var page messenger.MessagePage
		parse(call("GET", "/channels/"+id+"/messages"+query, a, nil, 200), &page)
		return page
	}
	prior := send(owner, channel.ID, input("Private before membership"), 201)
	if prior.Message.Seq != 1 || prior.EventSeq != 1 {
		t.Fatal("initial durable sequences", prior)
	}
	call("GET", path+"/messages", outsider, nil, 404)
	call("GET", path+"/events?after=0", outsider, nil, 404)
	call("POST", path+"/messages", outsider, input("forbidden"), 404)
	call("GET", "/channels/"+publicChannel.ID+"/messages", outsider, nil, 404)
	call("PUT", path+fmt.Sprintf("/members/%d", member.id), owner, map[string]any{}, 204)
	initial := history(member, channel.ID, "")
	if len(initial.Messages) != 0 || initial.ServerCursor != 1 {
		t.Fatal("new private member saw historical content", initial)
	}
	// HTTP commit is the only sender-sent state, concurrent UUID retries
	// cannot allocate duplicate rows or skip sequence on conflict.
	same := input("same-client-uuid")
	var wg sync.WaitGroup
	results := make(chan messenger.MessageResult, 8)
	codes := make(chan int, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			body, _ := json.Marshal(same)
			code, _, raw := request("POST", messengerURL+prefix+path+"/messages", owner.header, body)
			var result messenger.MessageResult
			_ = json.Unmarshal(raw, &result)
			codes <- code
			results <- result
		}()
	}
	wg.Wait()
	close(results)
	close(codes)
	created := 0
	for code := range codes {
		if code == 201 {
			created++
		} else if code != 200 {
			t.Fatal("idempotent send", code)
		}
	}
	if created != 1 {
		t.Fatal("expected exactly one committed send", created)
	}
	var stableID string
	for result := range results {
		if stableID == "" {
			stableID = result.Message.ID
		}
		if result.Message.ID != stableID || result.Message.Seq != 2 || result.EventSeq != 2 {
			t.Fatal("duplicate id/seq mismatch", result)
		}
	}
	changed := same
	changed.Body = plain("tampered")
	call("POST", path+"/messages", owner, changed, 409)
	call("POST", "/channels/"+publicChannel.ID+"/messages", owner, same, 409)
	// Mentions are current channel members only, with a server-confirmed
	// handle snapshot and the same stable identity scope.
	mentionBody := func(account int64, mentionScope string) json.RawMessage {
		value, _ := json.Marshal(map[string]any{"type": "doc", "content": []any{map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "userMention", "attrs": map[string]any{"accountId": account, "serverScope": mentionScope, "handleSnapshot": "forged"}}}}}})
		return value
	}
	mention := input("")
	mention.Body = mentionBody(outsider.id, scope)
	call("POST", path+"/messages", owner, mention, 400)
	mention.ClientMessageID = platform.RandomID()
	mention.Body = mentionBody(member.id, platform.RandomID())
	call("POST", path+"/messages", owner, mention, 400)
	mention.ClientMessageID = platform.RandomID()
	mention.Body = mentionBody(member.id, scope)
	bound := send(owner, channel.ID, mention, 201)
	if bound.Message.Seq != 3 || strings.Contains(bound.Message.PlainText, "forged") || !bytes.Contains(bound.Message.Body, []byte(fmt.Sprintf(`"accountId":%d`, member.id))) {
		t.Fatal("mention binding incorrect", bound)
	}
	call("POST", path+"/messages", owner, input(":emoji:ABCDEFGHIJKLMNOPQRSTUV:"), 400)
	if _, err := identityDB.Exec(ctx, `INSERT INTO phara_custom_emojis(public_id,owner_id,name,image_bytes) VALUES('ABCDEFGHIJKLMNOPQRSTUV',$1,'message-emoji',$2)`, owner.id, []byte{1}); err != nil {
		t.Fatal(err)
	}
	emoji := send(owner, channel.ID, input(":emoji:ABCDEFGHIJKLMNOPQRSTUV:"), 201)
	if emoji.Message.Seq != 4 {
		t.Fatal("emoji/sequence", emoji)
	}
	latest := history(member, channel.ID, "?limit=2")
	if len(latest.Messages) != 2 || latest.Messages[0].Seq != 3 || latest.Messages[1].Seq != 4 || !latest.More || latest.Before != 3 {
		t.Fatal("history last page", latest)
	}
	older := history(member, channel.ID, fmt.Sprintf("?before=%d&limit=2", latest.Before))
	if len(older.Messages) != 1 || older.Messages[0].Seq != 2 || older.More || older.Messages[0].ClientMessageID != "" {
		t.Fatal("history older page/visibility", older)
	}
	// Same-origin WebSocket with simulated trusted gateway-injected ticket;
	// account binding is also in the first frame, as real browser WS cannot
	// attach arbitrary authenticated headers.
	type frame struct {
		Type   string                   `json:"type"`
		Cursor int64                    `json:"cursor"`
		Count  int                      `json:"count"`
		Events []messenger.MessageEvent `json:"events"`
	}
	sockets := []*websocket.Conn{}
	defer func() {
		for _, socket := range sockets {
			socket.Close()
		}
	}()
	connectSocket := func(base string, a actor, channelID string, after int64, boundAccount int64) *websocket.Conn {
		t.Helper()
		headers := make(http.Header)
		headers.Set("Origin", origin)
		headers.Set("X-Phara-Capability", a.header.Get("X-Phara-Capability"))
		socket, reply, err := websocket.DefaultDialer.DialContext(ctx, strings.Replace(base, "http://", "ws://", 1)+prefix+"/ws", headers)
		if err != nil {
			if reply != nil {
				reply.Body.Close()
				t.Fatalf("socket dial status %d: %v", reply.StatusCode, err)
			}
			t.Fatal(err)
		}
		sockets = append(sockets, socket)
		if err = socket.WriteJSON(map[string]any{"type": "subscribe", "version": 1, "channelId": channelID, "accountId": boundAccount, "after": after}); err != nil {
			t.Fatal(err)
		}
		return socket
	}
	readFrame := func(socket *websocket.Conn) frame {
		t.Helper()
		_ = socket.SetReadDeadline(time.Now().Add(6 * time.Second))
		var f frame
		if err := socket.ReadJSON(&f); err != nil {
			t.Fatal(err)
		}
		return f
	}
	eventFrame := func(socket *websocket.Conn, id string) frame {
		t.Helper()
		deadline := time.Now().Add(6 * time.Second)
		for time.Now().Before(deadline) {
			f := readFrame(socket)
			if f.Type != "events" {
				continue
			}
			for _, event := range f.Events {
				if event.Message.ID == id {
					return f
				}
			}
		}
		t.Fatal("live message not delivered")
		return frame{}
	}
	closeCode := func(socket *websocket.Conn, expected int, forbidden ...string) {
		t.Helper()
		_ = socket.SetReadDeadline(time.Now().Add(6 * time.Second))
		for {
			_, data, err := socket.ReadMessage()
			for _, id := range forbidden {
				if bytes.Contains(data, []byte(id)) {
					t.Fatalf("unauthorized live message leaked: %s", id)
				}
			}
			if err != nil {
				if !websocket.IsCloseError(err, expected) {
					t.Fatalf("expected close %d, got %v", expected, err)
				}
				return
			}
		}
	}
	bad := connectSocket(messengerURL, member, channel.ID, latest.ServerCursor, outsider.id)
	closeCode(bad, websocket.ClosePolicyViolation)
	unauth := connectSocket(messengerURL, outsider, channel.ID, 0, outsider.id)
	closeCode(unauth, 4004)
	one := connectSocket(messengerURL, member, channel.ID, latest.ServerCursor, member.id)
	two := connectSocket(messengerURL, member, channel.ID, latest.ServerCursor, member.id)
	for _, socket := range []*websocket.Conn{one, two} {
		if f := readFrame(socket); f.Type != "events" || len(f.Events) != 0 || f.Cursor != 4 {
			t.Fatal("initial snapshot/cursor", f)
		}
	}
	live := send(owner, channel.ID, input("Realtime message for both devices"), 201)
	f1, f2 := eventFrame(one, live.Message.ID), eventFrame(two, live.Message.ID)
	if f1.Cursor != 5 || f2.Cursor != 5 || f1.Events[0].Message.ClientMessageID != "" || live.Message.Seq != 5 {
		t.Fatal("live socket or recipient privacy", f1, f2)
	}
	var count int
	if err := messengerDB.QueryRow(ctx, `SELECT count(*) FROM messenger_stream_acknowledgements WHERE account_id=$1 AND channel_id=$2::uuid`, member.id, channel.ID).Scan(&count); err != nil || count != 0 {
		t.Fatal("delivery inferred without ACK", count, err)
	}
	for _, socket := range []*websocket.Conn{one, two} {
		if err := socket.WriteJSON(map[string]any{"type": "ack", "version": 1, "channelId": channel.ID, "accountId": member.id, "cursor": 5}); err != nil {
			t.Fatal(err)
		}
	}
	until := time.Now().Add(5 * time.Second)
	for time.Now().Before(until) {
		if err := messengerDB.QueryRow(ctx, `SELECT count(*) FROM messenger_stream_acknowledgements WHERE account_id=$1 AND channel_id=$2::uuid AND event_seq=5`, member.id, channel.ID).Scan(&count); err == nil && count == 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if count != 1 {
		t.Fatal("actual multi-device ACK not durable/deduped", count)
	}
	malicious := connectSocket(messengerURL, member, channel.ID, 5, member.id)
	_ = readFrame(malicious)
	_ = malicious.WriteJSON(map[string]any{"type": "ack", "version": 1, "channelId": channel.ID, "accountId": member.id, "cursor": 999})
	closeCode(malicious, websocket.ClosePolicyViolation)
	// Remove a private member while subscribed; no new content after revoke,
	// and a later rejoin starts a new visibility epoch.
	call("DELETE", path+fmt.Sprintf("/members/%d", member.id), owner, map[string]any{}, 204)
	hidden := send(owner, channel.ID, input("Must not leak to removed member"), 201)
	closeCode(one, 4004, hidden.Message.ID)
	closeCode(two, 4004, hidden.Message.ID)
	call("GET", path+"/messages", member, nil, 404)
	call("PUT", path+fmt.Sprintf("/members/%d", member.id), owner, map[string]any{}, 204)
	joined := history(member, channel.ID, "")
	if len(joined.Messages) != 0 || joined.ServerCursor != hidden.EventSeq {
		t.Fatal("rejoined member retained old interval", joined)
	}
	afterJoin := send(owner, channel.ID, input("After rejoin, before new server"), 201)
	// Brand new server/Hub, same durable DB. Replay after the old snapshot
	// includes the missed message exactly once, no dependency on in-memory fanout.
	resumed := connectSocket(restartURL, member, channel.ID, joined.ServerCursor, member.id)
	recovered := eventFrame(resumed, afterJoin.Message.ID)
	if len(recovered.Events) != 1 || recovered.Cursor != afterJoin.EventSeq {
		t.Fatal("restart replay did not recover exact event", recovered)
	}
	_ = resumed.WriteJSON(map[string]any{"type": "ack", "version": 1, "channelId": channel.ID, "accountId": member.id, "cursor": recovered.Cursor})
	// Direct pairs use the same ACL and durable sequence model.
	var direct messenger.Channel
	raw := call("POST", fmt.Sprintf("/direct/%d", outsider.id), owner, map[string]any{}, 200)
	parse(raw, &direct)
	dm := send(owner, direct.ID, input("DM only"), 201)
	if dm.Message.Seq != 1 || len(history(outsider, direct.ID, "").Messages) != 1 {
		t.Fatal("direct message history")
	}
	call("GET", "/channels/"+direct.ID+"/messages", member, nil, 404)
	// Revoked web session is checked while websocket is still open, even
	// when the identity-to-messenger webhook has not yet been delivered.
	if _, err := identityDB.Exec(ctx, `DELETE FROM phara_web_sessions WHERE token_hash=$1`, member.hash[:]); err != nil {
		t.Fatal(err)
	}
	closeCode(resumed, 4003)
	call("GET", path+"/messages", member, nil, 401)
	t.Log("PASS durable message idempotency, private join intervals, actual multi-device WS and ACK, reconnect with fresh server, revoke and DM ACL")
}
