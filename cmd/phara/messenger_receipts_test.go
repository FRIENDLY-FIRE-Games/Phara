package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/messenger"
	"phara/internal/platform"
)

func testMessengerReceipts(t *testing.T, ctx context.Context, identityDB, messengerDB *pgxpool.Pool, platformURL, messengerURL, restartURL string, gateway []byte, adminAccount int64, adminHeader http.Header, request func(string, string, http.Header, []byte) (int, http.Header, []byte)) {
	t.Helper()
	const prefix = "/api/messenger/v1"
	const origin = "http://127.0.0.1:8080"
	type actor struct {
		id     int64
		header http.Header
	}
	empty := map[string]any{}
	issue := func(account int64, seed byte) actor {
		t.Helper()
		token := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{seed}, 32))
		hash := sha256.Sum256([]byte(token))
		if _, err := identityDB.Exec(ctx, `INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES($1,$2,clock_timestamp()+interval '1 hour',true)`, hash[:], account); err != nil {
			t.Fatal(err)
		}
		h := make(http.Header)
		h.Set("Cookie", "phara_session="+token)
		h.Set("X-Phara-Gateway-Key", base64.StdEncoding.EncodeToString(gateway))
		h.Set("X-Phara-Account", fmt.Sprint(account))
		code, result, _ := request("GET", platformURL+"/internal/platform/ticket", h, nil)
		if code != 204 {
			t.Fatal("fixture ticket", code)
		}
		out := make(http.Header)
		out.Set("X-Phara-Capability", result.Get("X-Phara-Capability"))
		out.Set("X-Phara-Account", fmt.Sprint(account))
		out.Set("Origin", origin)
		out.Set("Content-Type", "application/json")
		return actor{account, out}
	}
	makeActor := func(name string, seed byte) actor {
		t.Helper()
		var id int64
		if err := identityDB.QueryRow(ctx, `INSERT INTO phara_accounts(email,totp_secret,activated_at) VALUES($1,$2,clock_timestamp()) RETURNING id`, name+"@messenger-receipts.invalid", []byte{1}).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if _, err := identityDB.Exec(ctx, `UPDATE phara_account_profiles SET display_name=$2 WHERE account_id=$1`, id, name); err != nil {
			t.Fatal(err)
		}
		return issue(id, seed)
	}
	owner := makeActor("ReceiptOwner", 71)
	member := makeActor("ReceiptMember", 72)
	secondDevice := issue(member.id, 73)
	other := makeActor("ReceiptOther", 74)
	late := makeActor("ReceiptLate", 75)
	admin := actor{adminAccount, adminHeader.Clone()}
	admin.header.Set("X-Phara-Account", fmt.Sprint(adminAccount))
	admin.header.Set("Origin", origin)
	admin.header.Set("Content-Type", "application/json")
	callAt := func(base, method, path string, a actor, body any, expected int) []byte {
		t.Helper()
		var raw []byte
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		code, h, result := request(method, base+prefix+path, a.header.Clone(), raw)
		for retry := 0; code == 429 && expected != 429 && retry < 4; retry++ {
			time.Sleep(time.Second)
			code, h, result = request(method, base+prefix+path, a.header.Clone(), raw)
		}
		if code != expected {
			t.Fatalf("%s %s got %d expected %d: %s", method, path, code, expected, result)
		}
		if h.Get("Cache-Control") != "no-store" {
			t.Fatal("cacheable interaction")
		}
		return result
	}
	call := func(method, path string, a actor, body any, expected int) []byte {
		return callAt(messengerURL, method, path, a, body, expected)
	}
	parse := func(data []byte, out any) {
		t.Helper()
		if err := json.Unmarshal(data, out); err != nil {
			t.Fatal(err)
		}
	}
	create := func(vis, name string) messenger.Channel {
		var c messenger.Channel
		parse(call("POST", "/channels", owner, map[string]string{"kind": "text", "visibility": vis, "name": name}, 201), &c)
		return c
	}
	send := func(a actor, c, text string) messenger.Message {
		body, _ := json.Marshal(map[string]any{"type": "doc", "content": []any{map[string]any{"type": "paragraph", "content": []any{map[string]string{"type": "text", "text": text}}}}})
		var result messenger.MessageResult
		parse(call("POST", "/channels/"+c+"/messages", a, messenger.MessageInput{ClientMessageID: platform.RandomID(), SchemaVersion: 1, Body: body}, 201), &result)
		if result.Message.ReceiptToken != "" {
			t.Fatal("author got recipient proof")
		}
		return result.Message
	}
	history := func(a actor, c, query string) messenger.MessagePage {
		var page messenger.MessagePage
		parse(call("GET", "/channels/"+c+"/messages"+query, a, nil, 200), &page)
		return page
	}
	find := func(page messenger.MessagePage, id string) messenger.Message {
		t.Helper()
		for _, m := range page.Messages {
			if m.ID == id {
				if m.ReceiptToken == "" {
					t.Fatal("issued recipient message lacks proof")
				}
				return m
			}
		}
		t.Fatal("message missing in visible history")
		return messenger.Message{}
	}
	proof := func(m messenger.Message) messenger.ReceiptProof {
		return messenger.ReceiptProof{MessageID: m.ID, Token: m.ReceiptToken}
	}
	ack := func(a actor, c, kind string, expected int, items ...messenger.ReceiptProof) {
		call("POST", "/channels/"+c+"/"+kind, a, map[string]any{"receipts": items}, expected)
	}
	status := func(a actor, c, id string) messenger.ReceiptSummary {
		var r struct {
			Statuses []messenger.MessageStatus `json:"statuses"`
		}
		parse(call("GET", "/channels/"+c+"/message-status?ids="+id, a, nil, 200), &r)
		if len(r.Statuses) != 1 || r.Statuses[0].MessageID != id {
			t.Fatal("wrong status", r)
		}
		return r.Statuses[0].ReceiptSummary
	}
	details := func(a actor, id string) messenger.MessageDetails {
		var d messenger.MessageDetails
		parse(call("GET", "/messages/"+id+"/details", a, nil, 200), &d)
		return d
	}
	unread := func(a actor, c string) int64 {
		var u messenger.UnreadCounts
		parse(call("GET", "/unread", a, nil, 200), &u)
		for _, v := range u.Channels {
			if v.ChannelID == c {
				return v.Unread
			}
		}
		return -1
	}
	badge := func(a actor) int64 {
		var out struct {
			AccountID   int64     `json:"accountId"`
			ServerScope string    `json:"serverScope"`
			ServiceID   string    `json:"serviceId"`
			Unread      int64     `json:"unread"`
			AsOf        time.Time `json:"asOf"`
		}
		raw := call("GET", "/unread/summary", a, nil, 200)
		parse(raw, &out)
		if out.AccountID != a.id || out.ServiceID != "messenger" || out.ServerScope == "" || out.AsOf.IsZero() || bytes.Contains(raw, []byte(`"channels"`)) {
			t.Fatal("badge is not numeric scoped summary", string(raw))
		}
		return out.Unread
	}
	public := create("public", "Receipt public")
	old := send(owner, public.ID, "Before anyone joined")
	call("POST", "/channels/"+public.ID+"/join", member, empty, 200)
	call("POST", "/channels/"+public.ID+"/join", other, empty, 200)
	first := send(owner, public.ID, "Alpha receipt phrase first")
	second := send(owner, public.ID, "Alpha receipt phrase second")
	third := send(owner, public.ID, "Alpha receipt phrase third")
	if s := status(owner, public.ID, third.ID); s.ExpectedRecipientCount != 2 || s.DeliveredCount != 0 || s.ReadCount != 0 {
		t.Fatal("invented receipt/incorrect recipient denominator", s)
	}
	if unread(member, public.ID) != 3 {
		t.Fatal("new unread must start at join, not old history")
	}
	if badge(owner) != 0 || badge(member) != 3 || badge(other) != 3 {
		t.Fatal("wrong aggregate unread or own message counted")
	}
	forged := actor{member.id, member.header.Clone()}
	forged.header.Set("X-Phara-Account", fmt.Sprint(other.id))
	call("GET", "/unread/summary", forged, nil, 401)
	ack(member, public.ID, "delivery", 400, messenger.ReceiptProof{MessageID: first.ID, Token: strings.Repeat("a", 43)})
	// Actual WebSocket transport ACK advances D cursor but does not award receipt.
	wsURL := "ws" + strings.TrimPrefix(messengerURL, "http") + prefix + "/ws"
	socket, _, err := websocket.DefaultDialer.DialContext(ctx, wsURL, member.header)
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()
	if err = socket.WriteJSON(map[string]any{"type": "subscribe", "version": 1, "channelId": public.ID, "accountId": member.id, "after": 0}); err != nil {
		t.Fatal(err)
	}
	_ = socket.SetReadDeadline(time.Now().Add(5 * time.Second))
	var batch struct {
		Type   string                   `json:"type"`
		Cursor int64                    `json:"cursor"`
		Events []messenger.MessageEvent `json:"events"`
	}
	if err = socket.ReadJSON(&batch); err != nil || batch.Type != "events" || len(batch.Events) < 4 {
		t.Fatal("expected actual WS events", err, batch.Type, len(batch.Events))
	}
	if err = socket.WriteJSON(map[string]any{"type": "ack", "version": 1, "channelId": public.ID, "accountId": member.id, "cursor": batch.Cursor}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		var cursor int64
		_ = messengerDB.QueryRow(ctx, `SELECT COALESCE(max(event_seq),0) FROM messenger_stream_acknowledgements WHERE channel_id=$1::uuid AND account_id=$2`, public.ID, member.id).Scan(&cursor)
		if cursor >= batch.Cursor {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("transport ACK not durable")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if s := status(owner, public.ID, third.ID); s.DeliveredCount != 0 || s.ReadCount != 0 {
		t.Fatal("transport ACK falsely marked delivery/read", s)
	}
	tail := find(history(member, public.ID, "?limit=1"), third.ID)
	ack(member, public.ID, "delivery", 400, messenger.ReceiptProof{MessageID: first.ID, Token: tail.ReceiptToken})
	ack(member, public.ID, "delivery", 204, proof(tail))
	delivery := details(owner, third.ID)
	if len(delivery.Delivered) != 1 || len(delivery.Read) != 0 || delivery.Delivered[0].AccountID != member.id || delivery.Delivered[0].At.IsZero() {
		t.Fatal("wrong actual delivery", delivery)
	}
	firstDelivery := delivery.Delivered[0].At
	ack(secondDevice, public.ID, "read", 400, proof(tail))
	tailSecond := find(history(secondDevice, public.ID, "?limit=1"), third.ID)
	type cacheView struct {
		AccountID int64 `json:"accountId"`
		ServerScope string `json:"serverScope"`
		ChannelID string `json:"channelId"`
		MembershipProof string `json:"membershipProof"`
		Statuses []messenger.MessageStatus `json:"statuses"`
	}
	cacheAccess := func(a actor, c, query string) cacheView {
		t.Helper()
		var v cacheView
		raw := call("GET", "/channels/"+c+"/cache-access"+query, a, nil, 200)
		parse(raw, &v)
		if v.AccountID != a.id || v.ServerScope == "" || v.ChannelID != c || len(v.MembershipProof) != 43 || v.Statuses == nil || bytes.Contains(raw, []byte(`"plainText"`)) || bytes.Contains(raw, []byte(`"body"`)) {
			t.Fatal("cache refresh did not return minimal scoped metadata", string(raw))
		}
		return v
	}
	currentCache := cacheAccess(member, public.ID, "")
	statusCache := cacheAccess(member, public.ID, "?ids="+third.ID)
	secondCache := cacheAccess(secondDevice, public.ID, "?ids="+third.ID)
	authorCache := cacheAccess(owner, public.ID, "?ids="+third.ID)
	if len(currentCache.Statuses) != 0 || currentCache.MembershipProof != statusCache.MembershipProof || currentCache.MembershipProof == secondCache.MembershipProof ||
		len(statusCache.Statuses) != 1 || statusCache.Statuses[0].ReceiptToken != tail.ReceiptToken || len(secondCache.Statuses) != 1 || secondCache.Statuses[0].ReceiptToken != tailSecond.ReceiptToken ||
		len(authorCache.Statuses) != 1 || authorCache.Statuses[0].ReceiptToken != "" {
		t.Fatal("cache refresh crossed actor/session boundaries or omitted fresh receipt proof")
	}
	call("GET", "/channels/"+public.ID+"/cache-access?ids="+third.ID, forged, nil, 401)
	call("GET", "/channels/"+public.ID+"/cache-access?ids="+third.ID+","+third.ID, member, nil, 400)
	ack(secondDevice, public.ID, "read", 204, proof(tailSecond))
	d := details(owner, third.ID)
	if len(d.Read) != 1 || d.Read[0].At.Before(firstDelivery) || !d.Delivered[0].At.Equal(firstDelivery) {
		t.Fatal("multi-device timestamp changed", d)
	}
	firstRead := d.Read[0].At
	ack(member, public.ID, "read", 204, proof(tail))
	d = details(owner, third.ID)
	if !d.Read[0].At.Equal(firstRead) || unread(member, public.ID) != 2 {
		t.Fatal("read retry changed time or marked unseen messages", d)
	}
	if badge(secondDevice) != 2 || badge(other) != 3 {
		t.Fatal("read from another device did not update only own aggregate")
	}
	if s := status(owner, public.ID, first.ID); s.DeliveredCount != 0 || s.ReadCount != 0 {
		t.Fatal("gap incorrectly acknowledged", s)
	}
	h := history(member, public.ID, "")
	a, b := find(h, first.ID), find(h, second.ID)
	ack(member, public.ID, "delivery", 204, proof(a), proof(b), proof(a))
	ack(member, public.ID, "read", 204, proof(a))
	if unread(member, public.ID) != 1 || status(owner, public.ID, second.ID).ReadCount != 0 {
		t.Fatal("sparse read gap lost")
	}
	otherTail := find(history(other, public.ID, "?limit=1"), third.ID)
	ack(other, public.ID, "read", 204, proof(otherTail))
	if s := status(owner, public.ID, third.ID); s.ExpectedRecipientCount != 2 || s.DeliveredCount != 2 || s.ReadCount != 2 {
		t.Fatal("full group status incorrect", s)
	}
	// Persisted timestamps survive the service restart (same proof key/session).
	var restart messenger.MessageDetails
	parse(callAt(restartURL, "GET", "/messages/"+third.ID+"/details", owner, nil, 200), &restart)
	if len(restart.Read) != 2 || !restart.Read[0].At.Equal(firstRead) {
		t.Fatal("restart receipt loss", restart)
	}
	// Earliest timestamps compact in first-ack ranges, not per recipient send rows.
	var checkpoints, ranges int
	if err = messengerDB.QueryRow(ctx, `SELECT count(*) FROM messenger_receipt_checkpoints WHERE channel_id=$1::uuid`, public.ID).Scan(&checkpoints); err != nil || checkpoints != 2 {
		t.Fatal("receipt checkpoints", checkpoints, err)
	}
	if err = messengerDB.QueryRow(ctx, `SELECT count(*) FROM messenger_receipt_ranges r JOIN messenger_receipt_checkpoints c ON c.membership_id=r.membership_id WHERE c.channel_id=$1::uuid`, public.ID).Scan(&ranges); err != nil || ranges != 6 {
		t.Fatal("duplicate/incorrect range storage", ranges, err)
	}
	emoji := url.PathEscape("🍕")
	reactionPath := "/messages/" + third.ID + "/reactions/" + emoji
	call("PUT", reactionPath, member, empty, 204)
	call("PUT", reactionPath, secondDevice, empty, 204)
	call("PUT", reactionPath, other, empty, 204)
	s := status(member, public.ID, third.ID)
	if len(s.Reactions) != 1 || s.Reactions[0].Count != 2 || !s.Reactions[0].Reacted {
		t.Fatal("reaction count/dedupe", s)
	}
	reactionDetails := details(owner, third.ID)
	if len(reactionDetails.Reactions) != 1 || len(reactionDetails.Reactions[0].People) != 2 {
		t.Fatal("reaction detail list", reactionDetails)
	}
	call("DELETE", reactionPath, other, nil, 204)
	call("DELETE", reactionPath, other, nil, 204)
	// Realtime durable replay includes opaque affected IDs, not sender identity or body.
	var events messenger.EventPage
	parse(call("GET", "/channels/"+public.ID+fmt.Sprintf("/events?after=%d", batch.Cursor), owner, nil, 200), &events)
	var receiptEvents, reactionEvents int
	for _, event := range events.Events {
		if event.Type == "receipt.advanced" || event.Type == "reaction.changed" {
			if event.Message != nil || len(event.MessageIDs) == 0 {
				t.Fatal("interaction replay leaked/omitted payload", event)
			}
			if event.Type == "receipt.advanced" {
				receiptEvents++
			} else {
				reactionEvents++
			}
		}
	}
	if receiptEvents != 5 || reactionEvents != 3 {
		t.Fatal("duplicate event or missing change", receiptEvents, reactionEvents)
	}
	call("POST", "/channels/"+public.ID+"/join", late, empty, 200)
	if unread(late, public.ID) != 0 {
		t.Fatal("late member counted old unread")
	}
	lateThird := find(history(late, public.ID, "?limit=1"), third.ID)
	ack(late, public.ID, "read", 204, proof(lateThird))
	if status(owner, public.ID, third.ID).ExpectedRecipientCount != 2 {
		t.Fatal("late join changed expected recipients")
	}
	d = details(owner, third.ID)
	if len(d.Read) != 3 || d.Read[2].Expected {
		t.Fatal("late history read not distinguished", d)
	}
	if _, err = identityDB.Exec(ctx, `UPDATE phara_account_profiles SET display_name='ReceiptRenamed' WHERE account_id=$1`, member.id); err != nil {
		t.Fatal(err)
	}
	d = details(owner, third.ID)
	if d.Read[0].DisplayName != "ReceiptRenamed" {
		t.Fatal("stable actor ID not resolved")
	}
	call("DELETE", fmt.Sprintf("/channels/%s/members/%d", public.ID, member.id), owner, nil, 204)
	d = details(owner, third.ID)
	for _, p := range d.Read {
		if p.AccountID == member.id {
			t.Fatal("revoked participant leaked")
		}
	}
	if s = status(owner, public.ID, third.ID); s.ExpectedRecipientCount != 1 || s.ReadCount != 1 || len(s.Reactions) != 0 {
		t.Fatal("revoked expected/reaction member leaked", s)
	}
	if badge(member) != 0 {
		t.Fatal("revoked membership retained aggregate unread")
	}
	private := create("private", "Receipt private")
	secret := send(owner, private.ID, "Unique private phrase before invite")
	invite := fmt.Sprintf("/channels/%s/members/%d", private.ID, member.id)
	call("PUT", invite, owner, empty, 204)
	visible := send(owner, private.ID, "Unique private phrase after invite")
	if badge(member) != 1 {
		t.Fatal("private unread leaked or included pre-invite history")
	}
	call("GET", "/channels/"+private.ID+"/search?q=private", admin, nil, 404)
	call("GET", "/messages/"+secret.ID+"/details", member, nil, 404)
	var search messenger.MessagePage
	parse(call("GET", "/channels/"+private.ID+"/search?q=private%20phrase", member, nil, 200), &search)
	if len(search.Messages) != 1 || search.Messages[0].ID != visible.ID || search.Messages[0].ReceiptToken == "" {
		t.Fatal("search leaked private history", search)
	}
	pv := search.Messages[0]
	privateCache := cacheAccess(member, private.ID, "?ids="+visible.ID)
	if len(privateCache.Statuses) != 1 || privateCache.Statuses[0].ReceiptToken != pv.ReceiptToken {
		t.Fatal("private cache proof missing")
	}
	call("GET", "/channels/"+private.ID+"/cache-access?ids="+secret.ID, member, nil, 404)
	call("GET", "/channels/"+private.ID+"/cache-access", admin, nil, 404)
	ack(member, private.ID, "delivery", 204, proof(pv))
	call("PUT", "/messages/"+visible.ID+"/reactions/"+emoji, admin, empty, 404)
	call("DELETE", invite, owner, nil, 204)
	call("GET", "/channels/"+private.ID+"/cache-access", member, nil, 404)
	if badge(member) != 0 {
		t.Fatal("private revoke retained badge")
	}
	call("PUT", invite, owner, empty, 204)
	if badge(member) != 0 {
		t.Fatal("private rejoin revived prior unread")
	}
	ack(member, private.ID, "read", 404, proof(pv))
	if rejoined := cacheAccess(member, private.ID, ""); rejoined.MembershipProof == privateCache.MembershipProof {
		t.Fatal("rejoined membership resurrected old disk namespace")
	}
	call("GET", "/channels/"+private.ID+"/cache-access?ids="+visible.ID, member, nil, 404)
	call("GET", "/messages/"+visible.ID+"/details", member, nil, 404)
	parse(call("GET", "/channels/"+private.ID+"/events?after=0", member, nil, 200), &events)
	if len(events.Events) != 0 {
		t.Fatal("rejoin leaked prior interval events", events)
	}
	// Public search cursor and DMs use the same persistent unread/access model.
	parse(call("GET", "/channels/"+public.ID+"/search?q=receipt%20phrase&limit=2", owner, nil, 200), &search)
	if len(search.Messages) != 2 || !search.More || search.Before == 0 {
		t.Fatal("search cursor missing", search)
	}
	parse(call("GET", fmt.Sprintf("/channels/%s/search?q=receipt%%20phrase&cursor=%d&limit=2", public.ID, search.Before), owner, nil, 200), &search)
	if len(search.Messages) != 1 || search.Messages[0].ID != first.ID {
		t.Fatal("search cursor duplicates/missing", search)
	}
	var dm messenger.Channel
	parse(call("POST", fmt.Sprintf("/direct/%d", other.id), owner, empty, 200), &dm)
	directMessage := send(owner, dm.ID, "Direct receipt test")
	if unread(other, dm.ID) != 1 || unread(owner, dm.ID) != 0 {
		t.Fatal("DM unread state")
	}
	dmProof := find(history(other, dm.ID, ""), directMessage.ID)
	ack(other, dm.ID, "read", 204, proof(dmProof))
	if unread(other, dm.ID) != 0 {
		t.Fatal("DM read not persisted")
	}
	call("GET", "/messages/"+directMessage.ID+"/details", late, nil, 404)
	_ = old
}
