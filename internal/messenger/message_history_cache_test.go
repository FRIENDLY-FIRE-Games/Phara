package messenger

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/platform"
	"phara/internal/testfixture"
)

func TestHistoryConditionalExactRepresentation(t *testing.T) {
	s := Server{ReceiptKey: bytes.Repeat([]byte{9}, 32)}
	cap := platform.Capability{ServerScope: platform.RandomID(), Subject: 1, SessionID: platform.RandomID(), SessionEpoch: 1, Permissions: []string{"messenger:access"}}
	ch := platform.RandomID()
	page := MessagePage{Messages: []Message{}, MembershipID: 2, ServerCursor: 3}
	call := func(s Server, c platform.Capability, ch string, before int64, limit int, p MessagePage, tags ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/", nil)
		for _, tag := range tags {
			r.Header.Add("If-None-Match", tag)
		}
		w := httptest.NewRecorder()
		s.writeHistoryPage(w, r, c, ch, before, limit, p)
		return w
	}
	first := call(s, cap, ch, 0, 50, page)
	tag := first.Header().Get("ETag")
	if first.Code != 200 || !strings.HasPrefix(tag, `"phara-history-v1-`) || first.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("first representation", first.Code)
	}
	if w := call(s, cap, ch, 0, 50, page, tag); w.Code != 304 || w.Body.Len() != 0 || w.Header().Get("ETag") != tag || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("exact match", w.Code)
	}
	for _, bad := range [][]string{{"*"}, {"W/" + tag}, {tag + ", " + tag}, {tag, tag}} {
		if w := call(s, cap, ch, 0, 50, page, bad...); w.Code != 200 {
			t.Fatal("nonexact conditional", bad, w.Code)
		}
	}
	check := func(w *httptest.ResponseRecorder) {
		t.Helper()
		if w.Code != 200 || w.Header().Get("ETag") == tag {
			t.Fatal("representation authority reused", w.Code)
		}
	}
	for _, change := range []func(*platform.Capability){func(c *platform.Capability) { c.Subject++ }, func(c *platform.Capability) { c.SessionEpoch++ }, func(c *platform.Capability) { c.SessionID = platform.RandomID() }, func(c *platform.Capability) { c.ServerScope = platform.RandomID() }} {
		c := cap
		change(&c)
		check(call(s, c, ch, 0, 50, page, tag))
	}
	for _, change := range []func(*MessagePage){func(p *MessagePage) { p.MembershipID++ }, func(p *MessagePage) { p.ServerCursor++ }, func(p *MessagePage) { p.More = true }} {
		p := page
		change(&p)
		check(call(s, cap, ch, 0, 50, p, tag))
	}
	check(call(s, cap, platform.RandomID(), 0, 50, page, tag))
	check(call(s, cap, ch, 10, 50, page, tag))
	check(call(s, cap, ch, 0, 49, page, tag))
	if w := call(Server{}, cap, ch, 0, 50, page, tag); w.Code != 200 || w.Header().Get("ETag") != "" {
		t.Fatal("missing key should serve ordinary response")
	}
}

func TestOlderHistoryBodyConditionalExactRepresentation(t *testing.T) {
	s := Server{ReceiptKey: bytes.Repeat([]byte{9}, 32)}
	cap := platform.Capability{ServerScope: platform.RandomID(), Subject: 1, SessionID: platform.RandomID(), SessionEpoch: 1, Permissions: []string{"messenger:access"}}
	ch := platform.RandomID()
	page := MessagePage{Messages: []Message{{ID: platform.RandomID(), ChannelID: ch, Seq: 2, AuthorID: 1, Version: 1, SchemaVersion: 1, Body: json.RawMessage(`{"type":"doc","content":[{"type":"paragraph"}]}`), ReceiptToken: "first", ReceiptSummary: &ReceiptSummary{}}}, MembershipID: 2, ServerCursor: 3}
	path := "/api/messenger/v1/channels/"+ch+"/messages?before=10&limit=50"
	call := func(c platform.Capability, p MessagePage, route, tag string, opt bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, route, nil)
		if opt { r.Header.Set("X-Phara-History-Body-Cache", "1") }
		if tag != "" { r.Header.Set("If-None-Match", tag) }
		w := httptest.NewRecorder()
		s.writeHistoryPage(w, r, c, ch, 10, 50, p)
		return w
	}
	first := call(cap, page, path, "", true)
	tag := first.Header().Get("ETag")
	if first.Code != 200 || !strings.HasPrefix(tag, `"phara-history-body-v1-`) || first.Header().Get("X-Phara-History-Cursor") != "3" {t.Fatal("missing older body validator")}
	changed := page
	changed.Messages = append([]Message(nil), page.Messages...)
	changed.ServerCursor = 8
	changed.Messages[0].ReceiptToken = "second"
	changed.Messages[0].ReceiptSummary = &ReceiptSummary{ExpectedRecipientCount: 1}
	if w := call(cap, changed, path, tag, true); w.Code != 304 || w.Body.Len() != 0 || w.Header().Get("ETag") != tag || w.Header().Get("X-Phara-History-Cursor") != "8" {t.Fatal("cursor/receipt-only update resent old body")}
	if w := call(cap, changed, path, tag, false); w.Code != 200 || !strings.HasPrefix(w.Header().Get("ETag"), `"phara-history-v1-`) || w.Header().Get("X-Phara-History-Cursor") != "" {t.Fatal("ordinary history protocol changed")}
	for _, route := range []string{"/", path+"&other=1", path+"&limit=50", strings.Replace(path,"before=10&limit=50","limit=50&before=10",1)} {
		if w := call(cap, changed, route, tag, true); w.Code != 200 || w.Header().Get("X-Phara-History-Cursor") != "" {t.Fatal("unsupported selector got older validator")}
	}
	for _, mutate := range []func(*MessagePage){func(p *MessagePage){p.MembershipID++},func(p *MessagePage){p.More=true},func(p *MessagePage){p.Before=2},func(p *MessagePage){p.Messages[0].Version++},func(p *MessagePage){p.Messages[0].PlainText="different"}} {
		p := changed;p.Messages = append([]Message(nil), changed.Messages...);mutate(&p)
		if w := call(cap, p, path, tag, true); w.Code!=200||w.Header().Get("ETag")==tag {t.Fatal("changed bodies or membership reused stale validator")}
	}
	for _, mutate := range []func(*platform.Capability){func(c *platform.Capability){c.Subject++},func(c *platform.Capability){c.SessionEpoch++},func(c *platform.Capability){c.SessionID=platform.RandomID()}} {
		c:=cap;mutate(&c);if w:=call(c,changed,path,tag,true);w.Code!=200||w.Header().Get("ETag")==tag {t.Fatal("older validator crossed account/session")}
	}
}

func TestHistoryConditionalCurrentMembershipHTTP(t *testing.T) {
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
	db, cleanup := testfixture.FixedMessenger(t, ctx, admin, cfg, "history")
	defer cleanup()
	store := Store{DB: db, Scope: platform.RandomID()}
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	room, err := store.CreateChannel(ctx, 1, channelInput{Kind: "text", Visibility: "private", Name: "History fixture"})
	if err != nil {
		t.Fatal(err)
	}
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	signer := platform.Signer{KeyID: "history-test", Key: priv}
	verifier := platform.Verifier{Scope: store.Scope, Audience: "messenger", Keys: map[string]ed25519.PublicKey{"history-test": pub}}
	identity := &socialFixtureIdentity{tickets: map[string]bool{}}
	actor := func(account int64, epoch int64) (platform.Capability, string) {
		t.Helper()
		cap := platform.Capability{Subject: account, SessionID: platform.RandomID(), SessionEpoch: epoch, Permissions: []string{"messenger:access", "platform:admin"}}
		ticket, e := signer.Issue(cap, time.Now(), store.Scope, time.Now().Add(time.Hour))
		if e != nil {
			t.Fatal(e)
		}
		cap, e = verifier.Verify(ticket, time.Now())
		if e != nil {
			t.Fatal(e)
		}
		identity.add(ticket)
		return cap, ticket
	}
	owner, ownerTicket := actor(1, 1)
	member, memberTicket := actor(2, 1)
	_, outsiderTicket := actor(3, 1)
	server := Server{Store: store, Identity: identity, Tickets: verifier, ReceiptKey: bytes.Repeat([]byte{5}, 32), PublicOrigin: "http://127.0.0.1:8080"}
	handler := server.Handler()
	send := func(text string) Message {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{"type": "doc", "content": []any{map[string]any{"type": "paragraph", "content": []any{map[string]string{"type": "text", "text": text}}}}})
		result, e := store.SendMessage(ctx, owner, ownerTicket, room.ID, MessageInput{ClientMessageID: platform.RandomID(), SchemaVersion: 1, Body: raw}, nil, identity)
		if e != nil {
			t.Fatal("seed actual message", e)
		}
		return result.Message
	}
	send("before join")
	if err = store.ChangeMember(ctx, 1, room.ID, 2, true); err != nil {
		t.Fatal(err)
	}
	call := func(ticket string, account int64, query, tag string, opt ...bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/api/messenger/v1/channels/"+room.ID+"/messages"+query, nil)
		r.Header.Set("X-Phara-Capability", ticket)
		r.Header.Set("X-Phara-Account", fmt.Sprint(account))
		if len(opt) == 1 && opt[0] { r.Header.Set("X-Phara-History-Body-Cache", "1") }
		if tag != "" {
			r.Header.Set("If-None-Match", tag)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	read := func(w *httptest.ResponseRecorder, count int) string {
		t.Helper()
		var p MessagePage
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("ETag") == "" || json.Unmarshal(w.Body.Bytes(), &p) != nil || len(p.Messages) != count {
			t.Fatal("current history", w.Code, w.Body.String())
		}
		if strings.Contains(w.Body.String(), "before join") {
			t.Fatal("pre-join history leaked")
		}
		return w.Header().Get("ETag")
	}
	empty := read(call(memberTicket, 2, "?limit=50", ""), 0)
	if w := call(memberTicket, 2, "?limit=50", empty); w.Code != 304 || w.Body.Len() != 0 {
		t.Fatal("authorized empty reuse", w.Code)
	}
	a := send("hide this")
	b := send("delete this")
	current := read(call(memberTicket, 2, "?limit=50", empty), 2)
	if current == empty {
		t.Fatal("new messages did not change validator")
	}
	if w := call(memberTicket, 2, "?limit=50", current); w.Code != 304 || w.Body.Len() != 0 {
		t.Fatal("same live history", w.Code)
	}
	if w := call(outsiderTicket, 3, "?limit=50", current); w.Code != 404 || w.Header().Get("ETag") != "" {
		t.Fatal("outsider conditional bypass", w.Code)
	}
	if w := call(memberTicket, 3, "?limit=50", current); w.Code != 401 || w.Header().Get("ETag") != "" {
		t.Fatal("wrong account conditional bypass", w.Code)
	}
	_, secondTicket := actor(2, 2)
	if next := read(call(secondTicket, 2, "?limit=50", current), 2); next == current {
		t.Fatal("new session/epoch reused validator")
	}
	olderQuery := fmt.Sprintf("?before=%d&limit=50", b.Seq+1)
	olderFirst := call(memberTicket, 2, olderQuery, "", true)
	olderTag := read(olderFirst, 2)
	olderCursor := olderFirst.Header().Get("X-Phara-History-Cursor")
	if !strings.HasPrefix(olderTag, `"phara-history-body-v1-`) || olderCursor == "" {t.Fatal("older opt-in not active")}
	newer := send("newer than older page")
	if w := call(memberTicket, 2, olderQuery, olderTag, true); w.Code!=304||w.Body.Len()!=0||w.Header().Get("X-Phara-History-Cursor")==olderCursor {t.Fatal("new unrelated traffic resent older body")}
	if w := call(outsiderTicket, 3, olderQuery, olderTag, true);w.Code!=404||w.Header().Get("ETag")!="" {t.Fatal("older conditional bypass")}
	if err=store.DeleteMessage(ctx,owner,room.ID,newer.ID,newer.Version);err!=nil {t.Fatal(err)}
	if err = store.HideMessage(ctx, member, room.ID, a.ID); err != nil {
		t.Fatal(err)
	}
	if w:=call(memberTicket,2,olderQuery,olderTag,true);w.Code!=200||w.Header().Get("ETag")==olderTag {t.Fatal("hidden older body reused old validator")}
	hidden := read(call(memberTicket, 2, "?limit=50", current), 1)
	if hidden == current {
		t.Fatal("hidden unchanged")
	}
	if err = store.DeleteMessage(ctx, owner, room.ID, b.ID, b.Version); err != nil {
		t.Fatal(err)
	}
	deleted := read(call(memberTicket, 2, "?limit=50", hidden), 0)
	if deleted == hidden {
		t.Fatal("delete unchanged")
	}
	if err = store.ChangeMember(ctx, 1, room.ID, 2, false); err != nil {
		t.Fatal(err)
	}
	if w := call(memberTicket, 2, "?limit=50", deleted); w.Code != 404 || w.Header().Get("ETag") != "" {
		t.Fatal("revoked membership conditional bypass", w.Code)
	}
	if err = store.ChangeMember(ctx, 1, room.ID, 2, true); err != nil {
		t.Fatal(err)
	}
	rejoined := read(call(memberTicket, 2, "?limit=50", deleted), 0)
	if rejoined == deleted {
		t.Fatal("new membership interval reused empty history")
	}
	identity.mu.Lock()
	identity.tickets[memberTicket] = false
	identity.mu.Unlock()
	if w := call(memberTicket, 2, "?limit=50", rejoined); w.Code != 401 || w.Header().Get("ETag") != "" {
		t.Fatal("revoked session conditional bypass", w.Code)
	}
}
