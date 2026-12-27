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
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/messenger"
	"phara/internal/platform"
)

func testMessengerActions(t *testing.T, ctx context.Context, identityDB, messengerDB *pgxpool.Pool, platformURL, messengerURL string, gateway []byte, adminID int64, admin http.Header, request func(string, string, http.Header, []byte) (int, http.Header, []byte)) {
	t.Helper()
	actor := func(name string, seed byte) (int64, http.Header) {
		var id int64
		if err := identityDB.QueryRow(ctx, `INSERT INTO phara_accounts(email,totp_secret,activated_at) VALUES($1,$2,clock_timestamp()) RETURNING id`, name+"@actions.invalid", []byte{1}).Scan(&id); err != nil {
			t.Fatal(err)
		}
		token := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{seed}, 32))
		hash := sha256.Sum256([]byte(token))
		if _, err := identityDB.Exec(ctx, `INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES($1,$2,clock_timestamp()+interval '1 hour',true)`, hash[:], id); err != nil {
			t.Fatal(err)
		}
		h := http.Header{"Cookie": {"phara_session=" + token}, "X-Phara-Gateway-Key": {base64.StdEncoding.EncodeToString(gateway)}}
		status, header, _ := request("GET", platformURL+"/internal/platform/ticket", h, nil)
		if status != 204 {
			t.Fatal("ticket", status)
		}
		h = http.Header{}
		h.Set("X-Phara-Capability", header.Get("X-Phara-Capability"))
		h.Set("X-Phara-Account", fmt.Sprint(id))
		h.Set("Origin", "http://127.0.0.1:8080")
		h.Set("Content-Type", "application/json")
		return id, h
	}
	memberID, member := actor("member", 91)
	outsiderID, outsider := actor("outsider", 92)
	admin = admin.Clone()
	admin.Set("X-Phara-Account", fmt.Sprint(adminID))
	admin.Set("Origin", "http://127.0.0.1:8080")
	admin.Set("Content-Type", "application/json")
	call := func(method, path string, h http.Header, input any, want int) []byte {
		t.Helper()
		var body []byte
		if input != nil {
			body, _ = json.Marshal(input)
		}
		code, _, raw := request(method, messengerURL+"/api/messenger/v1"+path, h, body)
		for n := 0; code == 429 && want != 429 && n < 6; n++ {
			time.Sleep(time.Second)
			code, _, raw = request(method, messengerURL+"/api/messenger/v1"+path, h, body)
		}
		if code != want {
			t.Fatalf("%s %s: %d != %d %s", method, path, code, want, raw)
		}
		return raw
	}
	decode := func(raw []byte, out any) {
		t.Helper()
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatal(err)
		}
	}
	create := func(name string) string {
		var c messenger.Channel
		decode(call("POST", "/channels", admin, map[string]string{"kind": "text", "visibility": "private", "name": name}, 201), &c)
		return "/channels/" + c.ID
	}
	source, dest := create("Restricted source fixture"), create("Destination fixture")
	sourceID, destID := strings.TrimPrefix(source, "/channels/"), strings.TrimPrefix(dest, "/channels/")
	add := func(path string, id int64) {
		call("PUT", path+fmt.Sprintf("/members/%d", id), admin, map[string]any{}, 204)
	}
	add(source, memberID)
	add(dest, memberID)
	add(dest, outsiderID)
	draft := func(text string) messenger.MessageInput {
		b, _ := json.Marshal(map[string]any{"type": "doc", "content": []any{map[string]any{"type": "paragraph", "content": []any{map[string]string{"type": "text", "text": text}}}}})
		return messenger.MessageInput{ClientMessageID: platform.RandomID(), SchemaVersion: 1, Body: b}
	}
	send := func(path string, h http.Header, in messenger.MessageInput, code int) messenger.MessageResult {
		var result messenger.MessageResult
		raw := call("POST", path+"/messages", h, in, code)
		if code < 300 {
			decode(raw, &result)
		}
		return result
	}
	secret := send(source, admin, draft("secret 🦑 café"), 201)
	ref := &messenger.MessageReferenceInput{Kind: "quote", ChannelID: sourceID, MessageID: secret.Message.ID, Version: secret.Message.Version, Quote: &messenger.QuoteRange{Start: 7, End: 8}}
	quote := draft("new destination text")
	quote.Reference = ref
	result := send(dest, member, quote, 201)
	duplicate := send(dest, member, quote, 200)
	if duplicate.Message.ID != result.Message.ID {
		t.Fatal("reference idempotency")
	}
	forged := draft("forged")
	forged.Reference = ref
	send(dest, outsider, forged, 404)
	invalid := *ref
	invalid.Quote = &messenger.QuoteRange{Start: 7, End: 4000}
	bad := draft("bad")
	bad.Reference = &invalid
	send(dest, member, bad, 400)
	noVersion := *ref
	noVersion.Version++
	bad = draft("bad")
	bad.Reference = &noVersion
	send(dest, member, bad, 409)
	query := dest + "/message-contexts?ids=" + result.Message.ID
	with := call("GET", query, member, nil, 200)
	without := call("GET", query, outsider, nil, 200)
	if !bytes.Contains(with, []byte("🦑")) || !bytes.Contains(with, []byte(secret.Message.ID)) {
		t.Fatal("authorized quote", string(with))
	}
	for _, info := range []string{"secret", "🦑", secret.Message.ID, sourceID, "Restricted source fixture", "authorId"} {
		if bytes.Contains(without, []byte(info)) {
			t.Fatalf("protected source leaked (%s): %s", info, without)
		}
	}
	if !bytes.Contains(without, []byte(`"unavailable":true`)) {
		t.Fatal("no neutral marker", string(without))
	}
	// Forward has its own new empty body: not a public copy of the source.
	f := draft("")
	f.Body = json.RawMessage(`{"type":"doc","content":[{"type":"paragraph"}]}`)
	f.Reference = &messenger.MessageReferenceInput{Kind: "forward", ChannelID: sourceID, MessageID: secret.Message.ID, Version: 1}
	forwarded := send(dest, member, f, 201)
	if forwarded.Message.PlainText != "" || bytes.Contains(forwarded.Message.Body, []byte("secret")) {
		t.Fatal("forward copied protected body")
	}
	history := call("GET", dest+"/messages", outsider, nil, 200)
	if bytes.Contains(history, []byte(secret.Message.ID)) || bytes.Contains(history, []byte("secret")) {
		t.Fatal("history copied source", string(history))
	}
	// Revoke source only; destination remains accessible, its projections must
	// lose source metadata and current account context revision must advance.
	var before struct {
		Revision int64 `json:"revision"`
	}
	decode(with, &before)
	var destPage messenger.MessagePage
	decode(call("GET", dest+"/messages", member, nil, 200), &destPage)
	ws, _, err := websocket.DefaultDialer.DialContext(ctx, "ws"+strings.TrimPrefix(messengerURL, "http")+"/api/messenger/v1/ws", member)
	if err != nil {
		t.Fatal("destination socket", err)
	}
	defer ws.Close()
	if err = ws.WriteJSON(map[string]any{"type": "subscribe", "version": 1, "channelId": destID, "accountId": memberID, "after": destPage.ServerCursor}); err != nil {
		t.Fatal(err)
	}
	awaitRevision := func(min int64) {
		t.Helper()
		_ = ws.SetReadDeadline(time.Now().Add(6 * time.Second))
		for {
			var frame struct {
				Type     string `json:"type"`
				Revision int64  `json:"revision"`
			}
			if err := ws.ReadJSON(&frame); err != nil {
				t.Fatal("destination context invalidation", err)
			}
			if frame.Type == "context.changed" && frame.Revision >= min {
				return
			}
		}
	}
	awaitRevision(before.Revision)
	call("DELETE", source+fmt.Sprintf("/members/%d", memberID), admin, nil, 204)
	revoked := call("GET", query, member, nil, 200)
	var after struct {
		Revision int64 `json:"revision"`
	}
	decode(revoked, &after)
	if bytes.Contains(revoked, []byte(secret.Message.ID)) || after.Revision <= before.Revision {
		t.Fatal("revocation not invalidated", string(revoked))
	}
	awaitRevision(after.Revision)
	ws.Close()
	add(source, memberID)
	if raw := call("GET", query, member, nil, 200); bytes.Contains(raw, []byte(secret.Message.ID)) {
		t.Fatal("new private interval leaked old quote", string(raw))
	}
	// Root + separate thread. A forged nested root is rejected.
	badge := func(h http.Header) int64 {
		var result struct {
			Unread int64 `json:"unread"`
		}
		decode(call("GET", "/unread/summary", h, nil, 200), &result)
		return result.Unread
	}
	outsiderBefore := badge(outsider)
	memberBefore := badge(member)
	root := send(dest, admin, draft("thread root unique"), 201)
	lateID, late := actor("late", 93)
	add(dest, lateID)
	threadDraft := draft("thread reply unique")
	threadDraft.ThreadRootID = root.Message.ID
	reply := send(dest, member, threadDraft, 201)
	if badge(outsider) != outsiderBefore+2 || badge(member) != memberBefore+1 || badge(late) != 0 {
		t.Fatal("thread badge ignored reply, own message or private interval")
	}
	if reply.Message.ReceiptSummary == nil || reply.Message.ReceiptSummary.ExpectedRecipientCount != 2 {
		t.Fatal("thread recipient included late private member", reply.Message.ReceiptSummary)
	}
	call("GET", dest+"/threads/"+root.Message.ID+"/messages", late, nil, 404)
	if raw := call("GET", dest+"/events?after=0", late, nil, 200); bytes.Contains(raw, []byte(reply.Message.ID)) {
		t.Fatal("late private member thread replay", string(raw))
	}
	nested := draft("nested")
	nested.ThreadRootID = reply.Message.ID
	send(dest, member, nested, 400)
	if raw := call("GET", dest+"/messages", outsider, nil, 200); bytes.Contains(raw, []byte(reply.Message.ID)) {
		t.Fatal("thread in main history", string(raw))
	}
	threadPath := dest + "/threads/" + root.Message.ID + "/messages"
	if raw := call("GET", threadPath, outsider, nil, 200); !bytes.Contains(raw, []byte(reply.Message.ID)) {
		t.Fatal("thread missing", string(raw))
	}
	// A pin is channel-manager only. It disappears independently on a personal
	// hide; the other account still sees it and its message.
	pin := dest + "/pins/" + root.Message.ID
	call("PUT", pin, member, nil, 403)
	call("PUT", pin, admin, nil, 204)
	call("PUT", pin, admin, nil, 204)
	if raw := call("GET", dest+"/pins", outsider, nil, 200); !bytes.Contains(raw, []byte(root.Message.ID)) {
		t.Fatal("pin missing", string(raw))
	}
	call("POST", dest+"/messages/"+root.Message.ID+"/hide", outsider, nil, 204)
	call("POST", dest+"/messages/"+root.Message.ID+"/hide", outsider, nil, 204)
	if raw := call("GET", dest+"/pins", outsider, nil, 200); bytes.Contains(raw, []byte(root.Message.ID)) {
		t.Fatal("hidden pin", string(raw))
	}
	call("GET", threadPath, outsider, nil, 404)
	if badge(outsider) != outsiderBefore || badge(member) != memberBefore+1 {
		t.Fatal("personal hide did not remove only own root and thread unread")
	}
	call("GET", threadPath, member, nil, 200)
	call("GET", dest+"/messages/"+root.Message.ID, outsider, nil, 404)
	call("GET", "/messages/"+root.Message.ID+"/details", outsider, nil, 404)
	call("GET", dest+"/message-status?ids="+root.Message.ID, outsider, nil, 404)
	call("PUT", "/messages/"+root.Message.ID+"/reactions/%F0%9F%98%80", outsider, map[string]any{}, 404)
	if raw := call("GET", dest+"/search?q=thread%20root%20unique", outsider, nil, 200); bytes.Contains(raw, []byte(root.Message.ID)) {
		t.Fatal("hidden search", string(raw))
	}
	// Nonadmin even author cannot delete globally. Admin uses exact version.
	call("DELETE", dest+"/messages/"+reply.Message.ID+"?version=1", member, nil, 403)
	call("DELETE", dest+"/messages/"+root.Message.ID+"?version=2", admin, nil, 409)
	call("DELETE", dest+"/messages/"+root.Message.ID+"?version=1", admin, nil, 204)
	call("DELETE", dest+"/messages/"+root.Message.ID+"?version=1", admin, nil, 204)
	if raw := call("GET", threadPath, member, nil, 200); !bytes.Contains(raw, []byte(`"rootDeleted":true`)) || !bytes.Contains(raw, []byte(reply.Message.ID)) || bytes.Contains(raw, []byte("thread root unique")) {
		t.Fatal("deleted root tombstone", string(raw))
	}
	if raw := call("GET", dest+"/pins", member, nil, 200); bytes.Contains(raw, []byte(root.Message.ID)) {
		t.Fatal("deleted pin", string(raw))
	}
	if raw := call("GET", dest+"/events?after=0", member, nil, 200); bytes.Contains(raw, []byte("thread root unique")) || !bytes.Contains(raw, []byte("message.deleted")) || bytes.Contains(raw, []byte("message.hidden")) {
		t.Fatal("replay deleted/personal leakage", string(raw))
	}
	if raw := call("GET", dest+"/events?after=0", outsider, nil, 200); !bytes.Contains(raw, []byte("message.hidden")) || bytes.Contains(raw, []byte(reply.Message.ID)) {
		t.Fatal("replay thread hidden", string(raw))
	}
	// Delete original source and re-resolve through an authorized reader.
	call("DELETE", source+"/messages/"+secret.Message.ID+"?version=1", admin, nil, 204)
	if raw := call("GET", dest+"/message-contexts?ids="+forwarded.Message.ID, admin, nil, 200); bytes.Contains(raw, []byte(secret.Message.ID)) || !bytes.Contains(raw, []byte(`"unavailable":true`)) {
		t.Fatal("deleted source projection", string(raw))
	}
	var count int
	var stored string
	if err := messengerDB.QueryRow(ctx, `SELECT plain_text FROM messenger_messages WHERE id=$1::uuid`, root.Message.ID).Scan(&stored); err != nil || stored != "" {
		t.Fatal("deleted body retained", stored, err)
	}
	if err := messengerDB.QueryRow(ctx, `SELECT count(*) FROM messenger_message_action_audit WHERE message_id=$1::uuid AND action='delete'`, root.Message.ID).Scan(&count); err != nil || count != 1 {
		t.Fatal("audit duplicate", count, err)
	}

}
