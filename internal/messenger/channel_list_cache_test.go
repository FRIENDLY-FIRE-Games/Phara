package messenger

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"net/http/httptest"
	"os"
	"phara/internal/platform"
	"phara/internal/testfixture"
	"strings"
	"testing"
	"time"
)

func TestCurrentChannelListConditionalRepresentation(t *testing.T) {
	s := Server{ReceiptKey: bytes.Repeat([]byte{7}, 32)}
	cap := platform.Capability{ServerScope: platform.RandomID(), Subject: 1, SessionID: platform.RandomID(), SessionEpoch: 1, Permissions: []string{"messenger:access"}}
	n := int64(2)
	p := Person{AccountID: 2, DisplayName: "Peer", Handle: "peer"}
	ch := Channel{ID: platform.RandomID(), Kind: "direct", Visibility: "direct", Member: true, Version: 1, CreatorID: 1, Name: "Peer", Peer: &p, Unread: &n}
	call := func(s Server, c platform.Capability, list []Channel, tags ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/api/messenger/v1/channels", nil)
		for _, tag := range tags {
			r.Header.Add("If-None-Match", tag)
		}
		w := httptest.NewRecorder()
		s.writeCurrentChannelList(w, r, c, list)
		return w
	}
	first := call(s, cap, []Channel{ch})
	tag := first.Header().Get("ETag")
	if first.Code != 200 || !strings.HasPrefix(tag, `"phara-member-list-v1-`) || first.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("first representation", first.Code)
	}
	if w := call(s, cap, []Channel{ch}, tag); w.Code != 304 || w.Body.Len() != 0 || w.Header().Get("ETag") != tag {
		t.Fatal("exact match", w.Code)
	}
	for _, bad := range [][]string{{"*"}, {"W/" + tag}, {tag, tag}} {
		if w := call(s, cap, []Channel{ch}, bad...); w.Code != 200 {
			t.Fatal("nonexact conditional", w.Code)
		}
	}
	check := func(w *httptest.ResponseRecorder) {
		t.Helper()
		if w.Code != 200 || w.Header().Get("ETag") == tag {
			t.Fatal("representation reused", w.Code)
		}
	}
	for _, change := range []func(*platform.Capability){func(c *platform.Capability) { c.Subject++ }, func(c *platform.Capability) { c.SessionEpoch++ }, func(c *platform.Capability) { c.SessionID = platform.RandomID() }, func(c *platform.Capability) { c.ServerScope = platform.RandomID() }} {
		c := cap
		change(&c)
		check(call(s, c, []Channel{ch}, tag))
	}
	for _, change := range []func(*Channel){func(c *Channel) { c.Version++ }, func(c *Channel) { v := int64(3); c.Unread = &v }, func(c *Channel) { peer := *c.Peer; peer.DisplayName = "Renamed"; c.Name = "Renamed"; c.Peer = &peer }} {
		c := ch
		change(&c)
		check(call(s, cap, []Channel{c}, tag))
	}
	check(call(s, cap, []Channel{}, tag))
	if w := call(Server{}, cap, []Channel{ch}, tag); w.Code != 200 || w.Header().Get("ETag") != "" {
		t.Fatal("missing key")
	}
}
func TestCurrentChannelListConditionalHTTP(t *testing.T) {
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
	db, cleanup := testfixture.FixedMessenger(t, ctx, admin, cfg, "memberlist")
	defer cleanup()
	store := Store{DB: db, Scope: platform.RandomID()}
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	room, err := store.CreateChannel(ctx, 1, channelInput{Kind: "text", Visibility: "private", Name: "List fixture"})
	if err != nil {
		t.Fatal(err)
	}
	if err = store.ChangeMember(ctx, 1, room.ID, 2, true); err != nil {
		t.Fatal(err)
	}
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	signer := platform.Signer{KeyID: "list-test", Key: priv}
	verifier := platform.Verifier{Scope: store.Scope, Audience: "messenger", Keys: map[string]ed25519.PublicKey{"list-test": pub}}
	identity := &socialFixtureIdentity{tickets: map[string]bool{}}
	actor := func(account int64, epoch int64) (platform.Capability, string) {
		t.Helper()
		cap := platform.Capability{Subject: account, SessionID: platform.RandomID(), SessionEpoch: epoch, Permissions: []string{"messenger:access"}}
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
	_, memberTicket := actor(2, 1)
	_, outsiderTicket := actor(3, 1)
	handler := (Server{Store: store, Identity: identity, Tickets: verifier, ReceiptKey: bytes.Repeat([]byte{5}, 32), PublicOrigin: "http://127.0.0.1:8080"}).Handler()
	call := func(ticket string, account int64, query, tag string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/api/messenger/v1/channels"+query, nil)
		r.Header.Set("X-Phara-Capability", ticket)
		r.Header.Set("X-Phara-Account", fmt.Sprint(account))
		if tag != "" {
			r.Header.Set("If-None-Match", tag)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	read := func(w *httptest.ResponseRecorder, count int) (string, []Channel) {
		t.Helper()
		var p struct {
			Channels []Channel `json:"channels"`
		}
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("ETag") == "" || json.Unmarshal(w.Body.Bytes(), &p) != nil || len(p.Channels) != count {
			t.Fatal("current list", w.Code, w.Body.String())
		}
		return w.Header().Get("ETag"), p.Channels
	}
	initial, rows := read(call(memberTicket, 2, "", ""), 1)
	if rows[0].ID != room.ID || rows[0].Unread == nil || *rows[0].Unread != 0 {
		t.Fatal("wrong initial")
	}
	if w := call(memberTicket, 2, "", initial); w.Code != 304 || w.Body.Len() != 0 {
		t.Fatal("exact list", w.Code)
	}
	if w := call(memberTicket, 2, "?directory=public", initial); w.Code != 200 || w.Header().Get("ETag") != "" {
		t.Fatal("directory conditional", w.Code)
	}
	outsider, _ := read(call(outsiderTicket, 3, "", initial), 0)
	if outsider == initial {
		t.Fatal("outsider tag reused")
	}
	if w := call(memberTicket, 3, "", initial); w.Code != 401 || w.Header().Get("ETag") != "" {
		t.Fatal("wrong account", w.Code)
	}
	raw := json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"unread fixture"}]}]}`)
	if _, err = store.SendMessage(ctx, owner, ownerTicket, room.ID, MessageInput{ClientMessageID: platform.RandomID(), SchemaVersion: 1, Body: raw}, nil, identity); err != nil {
		t.Fatal(err)
	}
	updated, rows := read(call(memberTicket, 2, "", initial), 1)
	if initial == updated || rows[0].Unread == nil || *rows[0].Unread != 1 {
		t.Fatal("unread changed")
	}
	if err = store.ChangeMember(ctx, 1, room.ID, 2, false); err != nil {
		t.Fatal(err)
	}
	removed, _ := read(call(memberTicket, 2, "", updated), 0)
	if removed == updated {
		t.Fatal("revoked membership reused")
	}
	if err = store.ChangeMember(ctx, 1, room.ID, 2, true); err != nil {
		t.Fatal(err)
	}
	rejoined, _ := read(call(memberTicket, 2, "", updated), 1)
	if rejoined == updated {
		t.Fatal("rejoin reused")
	}
	identity.mu.Lock()
	identity.tickets[memberTicket] = false
	identity.mu.Unlock()
	if w := call(memberTicket, 2, "", rejoined); w.Code != 401 || w.Header().Get("ETag") != "" {
		t.Fatal("revoked session", w.Code)
	}
}
