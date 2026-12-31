package messenger

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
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

func TestChannelFilesVersionAndMetadata(t *testing.T) {
	for _, q := range []string{"", "?version=0", "?version=01", "?version=1&version=2", "?version=1&channel=other", "?version=%zz", "?version=9007199254740992"} {
		if _, ok := channelFilesVersion(httptest.NewRequest(http.MethodGet, "/files"+q, nil)); ok {
			t.Fatalf("accepted malformed version %q", q)
		}
	}
	if n, ok := channelFilesVersion(httptest.NewRequest(http.MethodGet, "/files?version=7", nil)); !ok || n != 7 {
		t.Fatal("valid version")
	}
	valid := ChannelFile{MessageID: platform.RandomID(), MessageSeq: 1, Position: 1, Attachment: MessageAttachment{ID: platform.RandomID(), Filename: "actual.txt", Size: 1, ContentType: "text/plain"}}
	if !validChannelFileMetadata(valid) {
		t.Fatal("valid metadata")
	}
	for _, change := range []func(*ChannelFile){func(f *ChannelFile) { f.MessageID = "bad" }, func(f *ChannelFile) { f.Position = 5 }, func(f *ChannelFile) { f.Attachment.Filename = "../bad" }, func(f *ChannelFile) { f.Attachment.ContentType = "text/html" }, func(f *ChannelFile) { f.Attachment.Presentation = "image" }} {
		bad := valid
		change(&bad)
		if validChannelFileMetadata(bad) {
			t.Fatal("malformed metadata")
		}
	}
}

type channelFilesCheck func(context.Context, string) (bool, error)

func (f channelFilesCheck) Check(ctx context.Context, ticket string) (bool, error) {
	return f(ctx, ticket)
}

func TestChannelFilesSnapshotHTTPAndACL(t *testing.T) {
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
	schema := "channel_files_" + strings.ReplaceAll(platform.RandomID(), "-", "")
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
	room, err := store.CreateChannel(ctx, 1, channelInput{Kind: "text", Visibility: "private", Name: "Files fixture"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := store.CreateChannel(ctx, 1, channelInput{Kind: "text", Visibility: "private", Name: "Other fixture"})
	if err != nil {
		t.Fatal(err)
	}
	if err = store.ChangeMember(ctx, 1, room.ID, 2, true); err != nil {
		t.Fatal(err)
	}
	var joined time.Time
	var version int64
	if err = db.QueryRow(ctx, `SELECT m.joined_at,c.version FROM messenger_channel_members m JOIN messenger_channels c ON c.id=m.channel_id WHERE m.channel_id=$1::uuid AND m.account_id=2 AND m.left_at IS NULL`, room.ID).Scan(&joined, &version); err != nil {
		t.Fatal(err)
	}
	seed := func(channel string, seq int, created time.Time, root, name string) string {
		t.Helper()
		mid := platform.RandomID()
		if _, e := db.Exec(ctx, `INSERT INTO messenger_messages(id,channel_id,message_seq,author_id,client_message_id,created_at,schema_version,body_json,plain_text,request_hash,thread_root_id) VALUES($1::uuid,$2::uuid,$3,1,gen_random_uuid(),$4,1,'{"type":"doc","content":[{"type":"paragraph"}]}'::jsonb,'',decode(repeat('00',32),'hex'),NULLIF($5,'')::uuid)`, mid, channel, seq, created, root); e != nil {
			t.Fatal(e)
		}
		if _, e := db.Exec(ctx, `INSERT INTO messenger_message_attachments(id,channel_id,message_id,position,filename,content_type,size,data) VALUES(gen_random_uuid(),$1::uuid,$2::uuid,1,$3,'text/plain',1,decode('78','hex'))`, channel, mid, name); e != nil {
			t.Fatal(e)
		}
		return mid
	}
	old := seed(room.ID, 1, joined.Add(-time.Hour), "", "prejoin.txt")
	seed(room.ID, 2, joined, old, "prejoin-reply.txt")
	hiddenRoot := seed(room.ID, 3, joined, "", "hidden-root.txt")
	seed(room.ID, 4, joined, hiddenRoot, "hidden-reply.txt")
	deletedRoot := seed(room.ID, 5, joined, "", "deleted-root.txt")
	reply := seed(room.ID, 6, joined, deletedRoot, "visible-reply.txt")
	plain := seed(room.ID, 7, joined, "", "visible.txt")
	hidden := seed(room.ID, 8, joined, "", "hidden.txt")
	deleted := seed(room.ID, 9, joined, "", "deleted.txt")
	seed(other.ID, 1, joined, "", "other-channel.txt")
	if _, err = db.Exec(ctx, `INSERT INTO messenger_message_hides(message_id,account_id) VALUES($1::uuid,2),($2::uuid,2)`, hiddenRoot, hidden); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `UPDATE messenger_messages SET deleted_at=clock_timestamp(),deleted_by=1 WHERE id IN ($1::uuid,$2::uuid)`, deletedRoot, deleted); err != nil {
		t.Fatal(err)
	}
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	signer := platform.Signer{KeyID: "files-test", Key: priv}
	verifier := platform.Verifier{Scope: store.Scope, Audience: "messenger", Keys: map[string]ed25519.PublicKey{"files-test": pub}}
	identity := &socialFixtureIdentity{tickets: map[string]bool{}}
	actor := func(account int64) (platform.Capability, string) {
		t.Helper()
		cap := platform.Capability{Subject: account, SessionID: platform.RandomID(), SessionEpoch: 1, Permissions: []string{"messenger:access", "platform:admin"}}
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
	member, memberTicket := actor(2)
	_, outsiderTicket := actor(3)
	owner, ownerTicket := actor(1)
	server := Server{Store: store, Identity: identity, Tickets: verifier, PublicOrigin: "http://127.0.0.1:8080"}
	handler := server.Handler()
	req := func(h http.Handler, ticket string, account int64, channel, query string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/api/messenger/v1/channels/"+channel+"/files"+query, nil)
		r.Header.Set("X-Phara-Capability", ticket)
		r.Header.Set("X-Phara-Account", fmt.Sprint(account))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	query := fmt.Sprintf("?version=%d", version)
	w := req(handler, memberTicket, 2, room.ID, query)
	var list ChannelFilesSnapshot
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &list) != nil || list.ChannelID != room.ID || list.ChannelVersion != version || len(list.Files) != 2 || list.Files[0].MessageID != plain || list.Files[1].MessageID != reply || list.Files[1].ThreadRootID != deletedRoot {
		t.Fatal("exact visible list", w.Code, list)
	}
	for _, name := range []string{"prejoin.txt", "prejoin-reply.txt", "hidden-root.txt", "hidden-reply.txt", "deleted-root.txt", "deleted.txt", "other-channel.txt", "hidden.txt", "\"data\"", "membershipId"} {
		if strings.Contains(w.Body.String(), name) {
			t.Fatal("hidden metadata leaked", name)
		}
	}
	for _, bad := range []struct {
		ticket         string
		account        int64
		channel, query string
		status         int
	}{{outsiderTicket, 3, room.ID, query, 404}, {memberTicket, 2, other.ID, "?version=1", 404}, {memberTicket, 3, room.ID, query, 401}, {memberTicket, 2, room.ID, fmt.Sprintf("?version=%d", version+1), 409}, {memberTicket, 2, room.ID, query + "&limit=1", 400}} {
		if w = req(handler, bad.ticket, bad.account, bad.channel, bad.query); w.Code != bad.status || strings.Contains(w.Body.String(), "files") {
			t.Fatal("unauthorized/malformed list", bad.status, w.Code)
		}
	}
	admitted, err := store.attachmentAdmission(ctx, member, room.ID, version)
	if err != nil {
		t.Fatal(err)
	}
	checks := 0
	raceServer := server
	raceServer.Identity = channelFilesCheck(func(_ context.Context, ticket string) (bool, error) {
		if ticket != memberTicket {
			return false, nil
		}
		checks++
		if checks == 2 {
			if e := store.ChangeMember(ctx, 1, room.ID, 2, false); e != nil {
				return false, e
			}
			if e := store.ChangeMember(ctx, 1, room.ID, 2, true); e != nil {
				return false, e
			}
		}
		return true, nil
	})
	w = req(raceServer.Handler(), memberTicket, 2, room.ID, query)
	if checks != 2 || w.Code != 409 || strings.Contains(w.Body.String(), "files") {
		t.Fatal("membership changed at final identity check", checks, w.Code)
	}
	if stale, e := store.channelFiles(ctx, member, room.ID, admitted); !errors.Is(e, ErrAttachmentAudienceChanged) || stale.Files != nil {
		t.Fatal("stale membership snapshot returned", e)
	}
	if err = db.QueryRow(ctx, `SELECT version FROM messenger_channels WHERE id=$1::uuid`, room.ID).Scan(&version); err != nil {
		t.Fatal(err)
	}
	w = req(handler, memberTicket, 2, room.ID, fmt.Sprintf("?version=%d", version))
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &list) != nil || len(list.Files) != 0 {
		t.Fatal("private rejoin exposed old metadata", w.Code, list)
	}
	// Deliberately exceed the hard quota via direct synthetic SQL; never send a partial count.
	if _, err = db.Exec(ctx, `WITH seed AS (INSERT INTO messenger_messages(channel_id,message_seq,author_id,client_message_id,schema_version,body_json,plain_text,request_hash) SELECT $1::uuid,g,1,gen_random_uuid(),1,'{"type":"doc","content":[{"type":"paragraph"}]}'::jsonb,'',decode(repeat('00',32),'hex') FROM generate_series(2,257) g RETURNING id) INSERT INTO messenger_message_attachments(id,channel_id,message_id,position,filename,content_type,size,data) SELECT gen_random_uuid(),$1::uuid,id,1,'overflow.txt','text/plain',1,decode('78','hex') FROM seed`, other.ID); err != nil {
		t.Fatal(err)
	}
	admitted, err = store.attachmentAdmission(ctx, owner, other.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if overflow, e := store.channelFiles(ctx, owner, other.ID, admitted); !errors.Is(e, ErrAttachmentStorage) || overflow.Files != nil {
		t.Fatal("overflow partial result", e)
	}
	w = req(handler, ownerTicket, 1, other.ID, "?version=1")
	if w.Code != 507 || strings.Contains(w.Body.String(), "overflow.txt") {
		t.Fatal("overflow metadata leaked", w.Code)
	}
}
