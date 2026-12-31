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
	call := func(ticket string, account int64, query, tag string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/api/messenger/v1/channels/"+room.ID+"/messages"+query, nil)
		r.Header.Set("X-Phara-Capability", ticket)
		r.Header.Set("X-Phara-Account", fmt.Sprint(account))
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
	if err = store.HideMessage(ctx, member, room.ID, a.ID); err != nil {
		t.Fatal(err)
	}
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
