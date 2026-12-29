package messenger

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/platform"
)

const fixturePlain = "<Plain fixture 🔒>"
const fixtureBody = `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"<Plain fixture 🔒>"}]}]}`

func TestPrivateMessageCanonicalFixture(t *testing.T) {
	m := Message{ID: "aaaaaaaa-1111-2222-3333-bbbbbbbbbbbb", ChannelID: "cccccccc-1111-2222-3333-dddddddddddd", Seq: 2, Version: 1, SchemaVersion: 1, Body: json.RawMessage(fixtureBody), PlainText: fixturePlain}
	b, e := canonicalMessageFixture(m)
	expected := `{"schema":1,"target":{"kind":"message","channelId":"cccccccc-1111-2222-3333-dddddddddddd","messageId":"aaaaaaaa-1111-2222-3333-bbbbbbbbbbbb","version":1},"messageSeq":2,"text":"<Plain fixture 🔒>"}`
	if e != nil || string(b) != expected {
		t.Fatal("canonical vector mismatch")
	}
	for _, bad := range []string{
		`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"<Plain fixture 🔒>","marks":[{"type":"bold"}]}]}]}`,
		`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"<Plain fixture 🔒>","marks":[]}]}]}`,
		`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"<Plain fixture 🔒>"},{"type":"hardBreak"}]}]}`,
		`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"<Plain fixture 🔒>"}]},{"type":"paragraph"}]}`,
	} {
		copy := m
		copy.Body = json.RawMessage(bad)
		if _, e = canonicalMessageFixture(copy); e == nil {
			t.Fatal("nonplain body accepted")
		}
	}
	withAttachment := m
	withAttachment.Attachments = []MessageAttachment{{ID: "eeeeeeee-1111-2222-3333-ffffffffffff", Filename: "fixture.txt", Size: 1, ContentType: "text/plain"}}
	if _, e = canonicalMessageFixture(withAttachment); e == nil {
		t.Fatal("partial plaintext projection of attachment message accepted")
	}
	for _, bad := range []string{"different", "<Plain fixture 🔒> ", "\uFFFD", ":emoji:abcdefghijklmnopqrstuv:"} {
		copy := m
		copy.PlainText = bad
		if _, e = canonicalMessageFixture(copy); e == nil {
			t.Fatal("projection mismatch accepted")
		}
	}
}

type receiptFixtureIdentity struct {
	live bool
	hook func()
}

func (i *receiptFixtureIdentity) Check(context.Context, string) (bool, error) {
	if i.hook != nil {
		i.hook()
	}
	return i.live, nil
}

func TestPrivateMessageReceiptFixture(t *testing.T) {
	dsn := os.Getenv("PHARA_TEST_MESSENGER_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires disposable loopback messenger fixture")
	}
	cfg, e := pgxpool.ParseConfig(dsn)
	if e != nil || cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.Database != "phara_messenger_fixture" {
		t.Fatal("expected disposable messenger fixture")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	admin, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer admin.Close()
	schema := "private_cache_" + strings.ReplaceAll(platform.RandomID(), "-", "")
	if _, e = admin.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); e != nil {
		t.Fatal(e)
	}
	defer func() {
		c, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if _, e = admin.Exec(c, "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE"); e != nil {
			t.Error(e)
		}
	}()
	local := cfg.Copy()
	local.ConnConfig.RuntimeParams["search_path"] = schema
	db, e := pgxpool.NewWithConfig(ctx, local)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	store := Store{DB: db, Scope: platform.RandomID()}
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	must(store.Migrate(ctx))
	pub, priv, e := ed25519.GenerateKey(rand.Reader)
	must(e)
	issuer := platform.Signer{KeyID: "fixture", Key: priv}
	now := time.Now()
	identity := &receiptFixtureIdentity{live: true}
	f := messageReceiptFixture{server: Server{Store: store, PublicOrigin: "https://fixture.invalid", Tickets: platform.Verifier{Scope: store.Scope, Audience: "messenger", Keys: map[string]ed25519.PublicKey{"fixture": pub}}, Identity: identity, Now: func() time.Time { return now }}, lineage: platform.RandomID()}
	session, adminSession := platform.RandomID(), platform.RandomID()
	ticket := func(actor int64, sid string, epoch int64, perm []string) (string, platform.Capability) {
		t.Helper()
		value, e := issuer.Issue(platform.Capability{Subject: actor, SessionID: sid, SessionEpoch: epoch, Permissions: perm}, now, store.Scope, now.Add(time.Hour))
		must(e)
		cap, e := f.server.Tickets.Verify(value, now)
		must(e)
		return value, cap
	}
	ownerTicket, owner := ticket(1, adminSession, 1, []string{"messenger:access", "platform:admin"})
	readerTicket, reader := ticket(2, session, 1, []string{"messenger:access"})

	req := func(value, account string) *http.Request {
		r := httptest.NewRequest("POST", "https://fixture.invalid/fixture/private-message-receipt", nil).WithContext(ctx)
		r.Header.Set("Origin", f.server.PublicOrigin)
		r.Header.Set("X-Phara-Capability", value)
		r.Header.Set("X-Phara-Account", account)
		return r
	}
	r := req(readerTicket, "2")
	ch, e := store.CreateChannel(ctx, 1, channelInput{Kind: "text", Visibility: "private", Name: "fixture"})
	must(e)
	send := func(body string, reference *MessageReferenceInput) messageFixtureTarget {
		t.Helper()
		m, e := store.SendMessage(ctx, owner, ownerTicket, ch.ID, MessageInput{ClientMessageID: platform.RandomID(), SchemaVersion: 1, Body: json.RawMessage(body), Reference: reference}, nil, identity)
		must(e)
		return messageFixtureTarget{"message", ch.ID, m.Message.ID, m.Message.Version}
	}
	old := send(fixtureBody, nil)
	must(store.ChangeMember(ctx, 1, ch.ID, 2, true))
	target := send(fixtureBody, nil)
	deny := func(err error) {
		t.Helper()
		if err == nil {
			t.Fatal("unauthorized proof accepted")
		}
	}
	_, e = f.enroll(r, old)
	deny(e)
	p, e := f.enroll(r, target)
	must(e)
	vector := messageFixtureSnapshot{1, target, 2, fixturePlain}
	var raw bytes.Buffer
	enc := json.NewEncoder(&raw)
	enc.SetEscapeHTML(false)
	must(enc.Encode(vector))
	digest := sha256.Sum256(bytes.TrimSuffix(raw.Bytes(), []byte("\n")))
	if p.Digest != hex.EncodeToString(digest[:]) || p.Account != 2 || p.Membership < 1 || p.SessionEpoch != 1 {
		t.Fatal("wrong canonical digest or binding")
	}
	same, e := f.inspect(r, target)
	must(e)
	if same != p {
		t.Fatal("receipt changed")
	}
	wrong := req(readerTicket, "1")
	_, e = f.enroll(wrong, target)
	deny(e)
	wrong = req(readerTicket, "2")
	wrong.Header.Set("Origin", "https://other.invalid")
	_, e = f.enroll(wrong, target)
	deny(e)
	outsider, _ := ticket(3, platform.RandomID(), 1, []string{"messenger:access", "platform:admin"})
	_, e = f.enroll(req(outsider, "3"), target)
	deny(e)
	rich := send(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"rich","marks":[{"type":"bold"}]}]}]}`, nil)
	_, e = f.enroll(r, rich)
	deny(e)
	ref := send(fixtureBody, &MessageReferenceInput{Kind: "reply", ChannelID: ch.ID, MessageID: target.MessageID, Version: target.Version})
	_, e = f.enroll(r, ref)
	deny(e)
	thread, e := store.SendMessage(ctx, owner, ownerTicket, ch.ID, MessageInput{ClientMessageID: platform.RandomID(), SchemaVersion: 1, Body: json.RawMessage(fixtureBody), ThreadRootID: target.MessageID}, nil, identity)
	must(e)
	_, e = f.enroll(r, messageFixtureTarget{"message", ch.ID, thread.Message.ID, thread.Message.Version})
	deny(e)
	_, e = f.enroll(r, target)
	must(e)
	identity.live = false
	_, e = f.inspect(r, target)
	deny(e)
	identity.live = true
	_, e = f.enroll(r, target)
	must(e)
	replacement, _ := ticket(2, platform.RandomID(), 1, []string{"messenger:access"})
	_, e = f.inspect(req(replacement, "2"), target)
	deny(e)
	_, e = f.enroll(r, target)
	must(e)
	now = now.Add(11 * time.Second)
	_, e = f.inspect(r, target)
	deny(e)
	now = time.Now()
	_, e = f.enroll(r, target)
	must(e)
	// Actual hide transaction committed between two live authority reads.
	calls := 0
	identity.hook = func() {
		calls++
		if calls == 2 {
			must(store.HideMessage(ctx, reader, ch.ID, target.MessageID))
		}
	}
	_, e = f.inspect(r, target)
	deny(e)
	identity.hook = nil
	_, e = f.enroll(r, target)
	deny(e)
	// Other viewer still has access; hidden rows aren't globally deleted.
	_, e = f.enroll(req(ownerTicket, "1"), target)
	must(e)
	fresh := send(fixtureBody, nil)
	_, e = f.enroll(r, fresh)
	must(e)
	must(store.DeleteMessage(ctx, owner, ch.ID, fresh.MessageID, fresh.Version))
	_, e = f.inspect(r, fresh)
	deny(e)
	_, e = f.enroll(r, fresh)
	deny(e)
	fresh = send(fixtureBody, nil)
	_, e = f.enroll(r, fresh)
	must(e)
	must(store.ChangeMember(ctx, 1, ch.ID, 2, false))
	must(store.ChangeMember(ctx, 1, ch.ID, 2, true))
	_, e = f.inspect(r, fresh)
	deny(e)
	_, e = f.enroll(r, fresh)
	deny(e)
	fresh = send(fixtureBody, nil)
	p, e = f.enroll(r, fresh)
	must(e)
	f.lineage = platform.RandomID()
	_, e = f.inspect(r, fresh)
	deny(e)
	_, e = f.enroll(r, fresh)
	must(e)
	_, e = db.Exec(ctx, `INSERT INTO messenger_session_revocations(session_id,account_id,session_epoch) VALUES($1::uuid,2,1)`, session)
	must(e)
	_, e = f.inspect(r, fresh)
	deny(e)
	t.Log("private-message-receipt: actual PostgreSQL current visibility/digest, membership/rejoin/hide/delete/expiry/session denial; synthetic identity introspector")
}
