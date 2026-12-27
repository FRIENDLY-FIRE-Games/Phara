package messenger

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http"
	"net/http/httptest"
	"os"
	"phara/internal/platform"
	"strings"
	"testing"
	"time"
)

func TestM008MessageAttachmentsHTTPAndACL(t *testing.T) {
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
	schema := "m008_" + strings.ReplaceAll(platform.RandomID(), "-", "")
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if _, e := admin.Exec(cleanup, "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE"); e != nil {
			t.Error(e)
		}
	}()
	local := cfg.Copy()
	local.ConnConfig.RuntimeParams["search_path"] = schema
	db, err := pgxpool.NewWithConfig(ctx, local)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := Store{DB: db, Scope: platform.RandomID()}
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	room, err := store.CreateChannel(ctx, 1, channelInput{Kind: "text", Visibility: "private", Name: "Attachment fixture"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := store.CreateChannel(ctx, 1, channelInput{Kind: "text", Visibility: "private", Name: "Other fixture"})
	if err != nil {
		t.Fatal(err)
	}
	for _, account := range []int64{2, 4, 5} {
		if err = store.ChangeMember(ctx, 1, room.ID, account, true); err != nil {
			t.Fatal(err)
		}
	}
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	signer := platform.Signer{KeyID: "attachment-test", Key: priv}
	verifier := platform.Verifier{Scope: store.Scope, Audience: "messenger", Keys: map[string]ed25519.PublicKey{"attachment-test": pub}}
	identity := &socialFixtureIdentity{tickets: map[string]bool{}}
	const origin = "http://127.0.0.1:8080"
	space := true
	server := Server{Store: store, Identity: identity, Tickets: verifier, PublicOrigin: origin, ReceiptKey: ReceiptKey(make([]byte, 32)), Attachments: func() bool { return space }}
	handler := server.Handler()
	type actor struct {
		cap    platform.Capability
		ticket string
	}
	actorFor := func(account int64, adm bool) actor {
		t.Helper()
		p := []string{"messenger:access"}
		if adm {
			p = append(p, "platform:admin")
		}
		cap := platform.Capability{Subject: account, SessionID: platform.RandomID(), SessionEpoch: 1, Permissions: p}
		ticket, e := signer.Issue(cap, time.Now(), store.Scope, time.Now().Add(time.Hour))
		if e != nil {
			t.Fatal(e)
		}
		cap, e = verifier.Verify(ticket, time.Now())
		if e != nil {
			t.Fatal(e)
		}
		identity.add(ticket)
		return actor{cap, ticket}
	}
	owner, member, outsider, hidden, revoked := actorFor(1, true), actorFor(2, false), actorFor(3, true), actorFor(4, false), actorFor(5, false)
	req := func(a actor, method, path, ct string, data []byte) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, bytes.NewReader(data))
		r.Header.Set("X-Phara-Capability", a.ticket)
		r.Header.Set("X-Phara-Account", fmt.Sprint(a.cap.Subject))
		r.Header.Set("Origin", origin)
		if ct != "" {
			r.Header.Set("Content-Type", ct)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	base := "/api/messenger/v1/channels/" + room.ID + "/messages"
	id := platform.RandomID()
	content := []byte("<html><script>synthetic</script></html>")
	raw, ct := attachmentForm(t, attachmentDoc(id), []attachmentUpload{{Filename: "тест.html", Data: content}})
	if w := req(outsider, http.MethodPost, base, ct, raw); w.Code != 404 {
		t.Fatal("outsider upload allowed", w.Code)
	}
	// An authenticated outsider cannot even cause the body to be read.
	deniedReq := httptest.NewRequest(http.MethodPost, base, neverReadBody{t})
	deniedReq.Header.Set("X-Phara-Capability", outsider.ticket)
	deniedReq.Header.Set("X-Phara-Account", fmt.Sprint(outsider.cap.Subject))
	deniedReq.Header.Set("Origin", origin)
	deniedReq.Header.Set("Content-Type", ct)
	deniedW := httptest.NewRecorder()
	handler.ServeHTTP(deniedW, deniedReq)
	if deniedW.Code != 404 {
		t.Fatal("outsider pre-read admission", deniedW.Code)
	}

	w := req(owner, http.MethodPost, base, ct, raw)
	if w.Code != 201 {
		t.Fatal("send attachment-only", w.Code, w.Body.String())
	}
	var result MessageResult
	if json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Message.Attachments) != 1 {
		t.Fatal("attachment metadata missing")
	}
	a := result.Message.Attachments[0]
	if a.ContentType != "application/octet-stream" || a.Size != len(content) {
		t.Fatal("attachment metadata unsafe")
	}
	w = req(owner, http.MethodPost, base, ct, raw)
	var retry MessageResult
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &retry) != nil || !retry.Duplicate || retry.Message.Attachments[0].ID != a.ID || retry.Message.ID != result.Message.ID {
		t.Fatal("retry not idempotent", w.Code)
	}
	changed, ct2 := attachmentForm(t, attachmentDoc(id), []attachmentUpload{{Filename: "тест.html", Data: []byte("changed")}})
	if w = req(owner, http.MethodPost, base, ct2, changed); w.Code != 409 {
		t.Fatal("changed retry accepted", w.Code)
	}
	path := base + "/" + result.Message.ID + "/attachments/" + a.ID
	w = req(member, http.MethodGet, path, "", nil)
	if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), content) || w.Header().Get("Content-Type") != "application/octet-stream" || w.Header().Get("Content-Disposition") != `attachment; filename="attachment"` || w.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
		t.Fatal("unsafe or wrong download", w.Code)
	}
	if w = req(outsider, http.MethodGet, path, "", nil); w.Code != 404 {
		t.Fatal("admin outsider IDOR", w.Code)
	}
	if w = req(owner, http.MethodGet, strings.Replace(path, room.ID, other.ID, 1), "", nil); w.Code != 404 {
		t.Fatal("cross-channel IDOR", w.Code)
	}
	page, e := store.MessageHistory(ctx, member.cap.Subject, room.ID, 0, 50)
	if e != nil || len(page.Messages) != 1 || len(page.Messages[0].Attachments) != 1 || page.Messages[0].Attachments[0].ID != a.ID {
		t.Fatal("history metadata", e)
	}
	events, e := store.MessageReplay(ctx, member.cap.Subject, room.ID, 0, 50, 0)
	if e != nil || len(events.Events) != 1 || events.Events[0].Message == nil || len(events.Events[0].Message.Attachments) != 1 {
		t.Fatal("replay metadata", e)
	}
	if e = store.HideMessage(ctx, hidden.cap, room.ID, result.Message.ID); e != nil {
		t.Fatal(e)
	}
	if w = req(hidden, http.MethodGet, path, "", nil); w.Code != 404 {
		t.Fatal("hidden download", w.Code)
	}
	if e = store.ChangeMember(ctx, 1, room.ID, member.cap.Subject, false); e != nil {
		t.Fatal(e)
	}
	if w = req(member, http.MethodGet, path, "", nil); w.Code != 404 {
		t.Fatal("revoked membership download", w.Code)
	}
	if _, e = db.Exec(ctx, `INSERT INTO messenger_session_revocations(session_id,account_id,session_epoch) VALUES($1::uuid,$2,$3)`, revoked.cap.SessionID, revoked.cap.Subject, revoked.cap.SessionEpoch); e != nil {
		t.Fatal(e)
	}
	if w = req(revoked, http.MethodGet, path, "", nil); w.Code != 401 {
		t.Fatal("revoked session download", w.Code)
	}
	// Disk preflight failure cannot leave a message or attachment row.
	space = false
	fresh, ct3 := attachmentForm(t, attachmentDoc(platform.RandomID()), []attachmentUpload{{Filename: "a.txt", Data: []byte("x")}})
	if w = req(hidden, http.MethodPost, base, ct3, fresh); w.Code != 507 {
		t.Fatal("disk reserve ignored", w.Code)
	}
	space = true
	if e = store.DeleteMessage(ctx, owner.cap, room.ID, result.Message.ID, result.Message.Version); e != nil {
		t.Fatal(e)
	}
	if w = req(owner, http.MethodGet, path, "", nil); w.Code != 404 {
		t.Fatal("deleted download", w.Code)
	}
	var count int
	if e = db.QueryRow(ctx, `SELECT count(*) FROM messenger_message_attachments`).Scan(&count); e != nil || count != 0 {
		t.Fatal("deleted payload leaked", count, e)
	}
	// Failed reserve inside transaction rolls back stream, message and outbox.
	badInput := MessageInput{ClientMessageID: platform.RandomID(), SchemaVersion: 1, Body: json.RawMessage(`{"type":"doc","content":[{"type":"paragraph"}]}`)}
	if _, e = store.sendMessageWithAttachments(ctx, owner.cap, owner.ticket, room.ID, badInput, nil, identity, []attachmentUpload{{Filename: "a.txt", ContentType: "text/plain", Data: []byte("x")}}, func() bool { return false }); !errors.Is(e, ErrAttachmentStorage) {
		t.Fatal("quota/space failure", e)
	}
	if e = db.QueryRow(ctx, `SELECT count(*) FROM messenger_messages WHERE client_message_id=$1::uuid`, badInput.ClientMessageID).Scan(&count); e != nil || count != 0 {
		t.Fatal("failed send was not atomic", count, e)
	}
	// Two independent channel writers race for the final per-account slot. Seed
	// only tiny synthetic rows to exercise the actual serialized SQL quota.
	const quotaAccount int64 = 6
	seed, e := store.CreateChannel(ctx, quotaAccount, channelInput{Kind: "text", Visibility: "private", Name: "Quota seed"})
	if e != nil {
		t.Fatal(e)
	}
	c1, e := store.CreateChannel(ctx, quotaAccount, channelInput{Kind: "text", Visibility: "private", Name: "Quota one"})
	if e != nil {
		t.Fatal(e)
	}
	c2, e := store.CreateChannel(ctx, quotaAccount, channelInput{Kind: "text", Visibility: "private", Name: "Quota two"})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec(ctx, `WITH seed AS (INSERT INTO messenger_messages(channel_id,message_seq,author_id,client_message_id,schema_version,body_json,plain_text,request_hash) SELECT $1::uuid,g,$2,gen_random_uuid(),1,'{"type":"doc","content":[{"type":"paragraph"}]}'::jsonb,'',decode(repeat('00',32),'hex') FROM generate_series(1,127) g RETURNING id) INSERT INTO messenger_message_attachments(id,channel_id,message_id,position,filename,content_type,size,data) SELECT gen_random_uuid(),$1::uuid,id,1,'seed.txt','text/plain',1,decode('78','hex') FROM seed`, seed.ID, quotaAccount); e != nil {
		t.Fatal(e)
	}
	quotaActor := actorFor(quotaAccount, false)
	results := make(chan error, 2)
	start := make(chan struct{})
	for _, c := range []string{c1.ID, c2.ID} {
		go func(channel string) {
			<-start
			input := MessageInput{ClientMessageID: platform.RandomID(), SchemaVersion: 1, Body: json.RawMessage(`{"type":"doc","content":[{"type":"paragraph"}]}`)}
			_, err := store.sendMessageWithAttachments(ctx, quotaActor.cap, quotaActor.ticket, channel, input, nil, identity, []attachmentUpload{{Filename: "quota.txt", ContentType: "text/plain", Data: []byte("x")}}, func() bool { return true })
			results <- err
		}(c)
	}
	close(start)
	successes, denied := 0, 0
	for i := 0; i < 2; i++ {
		err := <-results
		if err == nil {
			successes++
		} else if errors.Is(err, ErrAttachmentStorage) {
			denied++
		} else {
			t.Fatal("concurrent quota", err)
		}
	}
	if successes != 1 || denied != 1 {
		t.Fatal("quota not serialized", successes, denied)
	}
	if e = db.QueryRow(ctx, `SELECT count(*) FROM messenger_message_attachments`).Scan(&count); e != nil || count != 128 {
		t.Fatal("quota row mismatch", count, e)
	}

}
