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
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"phara/internal/platform"
	"strings"
	"sync"
	"testing"
	"time"
)

type attachmentReadHook struct {
	io.Reader
	before func()
	once   sync.Once
}

func (r *attachmentReadHook) Read(p []byte) (int, error) {
	r.once.Do(r.before)
	return r.Reader.Read(p)
}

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
	// Exercise the real transition from a populated M008 DB, not only
	// CREATE on a fresh M009 schema. Historical raw PNG remains raw.
	for _, migration := range []string{migration001, migration002, migration003, migration004, migration005, migration006, migration007, migration008} {
		if _, err = db.Exec(ctx, migration); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = db.Exec(ctx, `INSERT INTO messenger_platform_config(server_scope) VALUES($1::uuid)`, store.Scope); err != nil {
		t.Fatal(err)
	}
	oldChannel, oldMessage, oldFile := platform.RandomID(), platform.RandomID(), platform.RandomID()
	oldBytes := metadataPNG(t)
	if _, err = db.Exec(ctx, `INSERT INTO messenger_channels(id,kind,visibility,name,creator_id) VALUES($1::uuid,'text','private','Old M008 fixture',99)`, oldChannel); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `INSERT INTO messenger_messages(id,channel_id,message_seq,author_id,client_message_id,schema_version,body_json,plain_text,request_hash) VALUES($1::uuid,$2::uuid,1,99,gen_random_uuid(),1,'{"type":"doc","content":[{"type":"paragraph"}]}','',decode(repeat('00',32),'hex'))`, oldMessage, oldChannel); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `INSERT INTO messenger_message_attachments(id,channel_id,message_id,position,filename,content_type,size,data) VALUES($1::uuid,$2::uuid,$3::uuid,1,'legacy.png','image/png',$4,$5)`, oldFile, oldChannel, oldMessage, len(oldBytes), oldBytes); err != nil {
		t.Fatal(err)
	}
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	var oldMode string
	var restoredBytes []byte
	if err = db.QueryRow(ctx, `SELECT presentation,data FROM messenger_message_attachments WHERE id=$1::uuid`, oldFile).Scan(&oldMode, &restoredBytes); err != nil || oldMode != "" || !bytes.Equal(restoredBytes, oldBytes) {
		t.Fatal("old raw attachment changed", err)
	}
	if _, err = db.Exec(ctx, `DELETE FROM messenger_messages WHERE id=$1::uuid`, oldMessage); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `DELETE FROM messenger_channels WHERE id=$1::uuid`, oldChannel); err != nil {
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
	currentVersion := func(channel string) int64 {
		t.Helper()
		var v int64
		if err := db.QueryRow(ctx, `SELECT version FROM messenger_channels WHERE id=$1::uuid`, channel).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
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
			if strings.HasPrefix(ct, "multipart/form-data;") {
				parts := strings.Split(path, "/")
				r.Header.Set(attachmentVersionHeader, fmt.Sprint(currentVersion(parts[5])))
			}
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
	deniedReq.Header.Set(attachmentVersionHeader, fmt.Sprint(currentVersion(room.ID)))
	deniedW := httptest.NewRecorder()
	handler.ServeHTTP(deniedW, deniedReq)
	if deniedW.Code != 404 {
		t.Fatal("outsider pre-read admission", deniedW.Code)
	}
	// Verify latest advertised channel revision before any attachment read.
	staleReq := httptest.NewRequest(http.MethodPost, base, neverReadBody{t})
	staleReq.Header.Set("X-Phara-Capability", member.ticket)
	staleReq.Header.Set("X-Phara-Account", fmt.Sprint(member.cap.Subject))
	staleReq.Header.Set("Origin", origin)
	staleReq.Header.Set("Content-Type", ct)
	staleReq.Header.Set(attachmentVersionHeader, fmt.Sprint(currentVersion(room.ID)+1))
	staleW := httptest.NewRecorder()
	handler.ServeHTTP(staleW, staleReq)
	if staleW.Code != 409 || !strings.Contains(staleW.Body.String(), ErrAttachmentAudienceChanged.Error()) {
		t.Fatal("stale attachment read", staleW.Code)
	}
	// Actual slow body callback revokes then recreates membership after pre-read
	// admission. Current same account/member still cannot commit old file bytes.
	fenceCreator, fenceMember := actorFor(9, true), actorFor(10, false)
	fenceRoom, e := store.CreateChannel(ctx, fenceCreator.cap.Subject, channelInput{Kind: "text", Visibility: "private", Name: "Attachment admission fence"})
	if e != nil {
		t.Fatal(e)
	}
	if e = store.ChangeMember(ctx, 9, fenceRoom.ID, 10, true); e != nil {
		t.Fatal(e)
	}
	fenceID := platform.RandomID()
	fenceRaw, fenceCT := attachmentForm(t, attachmentDoc(fenceID), []attachmentUpload{{Filename: "fence.txt", Data: []byte("old audience")}})
	fenceReq := httptest.NewRequest(http.MethodPost, "/api/messenger/v1/channels/"+fenceRoom.ID+"/messages", &attachmentReadHook{Reader: bytes.NewReader(fenceRaw), before: func() {
		if e := store.ChangeMember(ctx, 9, fenceRoom.ID, 10, false); e != nil {
			t.Fatal(e)
		}
		if e := store.ChangeMember(ctx, 9, fenceRoom.ID, 10, true); e != nil {
			t.Fatal(e)
		}
	}})
	fenceReq.Header.Set("X-Phara-Capability", fenceMember.ticket)
	fenceReq.Header.Set("X-Phara-Account", "10")
	fenceReq.Header.Set("Origin", origin)
	fenceReq.Header.Set("Content-Type", fenceCT)
	fenceReq.Header.Set(attachmentVersionHeader, fmt.Sprint(currentVersion(fenceRoom.ID)))
	fenceW := httptest.NewRecorder()
	handler.ServeHTTP(fenceW, fenceReq)
	if fenceW.Code != 409 || !strings.Contains(fenceW.Body.String(), ErrAttachmentAudienceChanged.Error()) {
		t.Fatal("changed admission accepted", fenceW.Code, fenceW.Body.String())
	}
	var fenceRows int
	if e = db.QueryRow(ctx, `SELECT count(*) FROM messenger_messages WHERE client_message_id=$1::uuid`, fenceID).Scan(&fenceRows); e != nil || fenceRows != 0 {
		t.Fatal("stale uploaded bytes committed", fenceRows, e)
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
	// Migration-only M009 must remain capable of ordinary reads, not uploads.
	enabledHandler := handler
	disabledServer := server
	disabledServer.Attachments = nil
	handler = disabledServer.Handler()
	sessionW := req(owner, http.MethodGet, "/api/messenger/v1/session", "", nil)
	if sessionW.Code != 200 || strings.Contains(sessionW.Body.String(), "message-attachments-v1") || strings.Contains(sessionW.Body.String(), "message-images-v1") {
		t.Fatal("disabled capability advertised", sessionW.Code)
	}
	disabledReq := httptest.NewRequest(http.MethodPost, base, neverReadBody{t})
	disabledReq.Header.Set("X-Phara-Capability", owner.ticket)
	disabledReq.Header.Set("X-Phara-Account", "1")
	disabledReq.Header.Set("Origin", origin)
	disabledReq.Header.Set("Content-Type", ct)
	disabledReq.Header.Set(attachmentVersionHeader, fmt.Sprint(currentVersion(room.ID)))
	disabledW := httptest.NewRecorder()
	handler.ServeHTTP(disabledW, disabledReq)
	if disabledW.Code != 503 {
		t.Fatal("disabled upload read", disabledW.Code)
	}
	if w = req(member, http.MethodGet, path, "", nil); w.Code != 200 || !bytes.Equal(w.Body.Bytes(), content) {
		t.Fatal("disabled flag blocked lawful old download", w.Code)
	}
	handler = enabledHandler

	page, e := store.MessageHistory(ctx, member.cap.Subject, room.ID, 0, 50)
	if e != nil || len(page.Messages) != 1 || len(page.Messages[0].Attachments) != 1 || page.Messages[0].Attachments[0].ID != a.ID {
		t.Fatal("history metadata", e)
	}
	events, e := store.MessageReplay(ctx, member.cap.Subject, room.ID, 0, 50, 0)
	if e != nil || len(events.Events) != 1 || events.Events[0].Message == nil || len(events.Events[0].Message.Attachments) != 1 {
		t.Fatal("replay metadata", e)
	}
	_, _, hiddenAdmission, e := store.loadAttachment(ctx, hidden.cap, room.ID, result.Message.ID, a.ID)
	if e != nil {
		t.Fatal(e)
	}
	_, _, memberAdmission, e := store.loadAttachment(ctx, member.cap, room.ID, result.Message.ID, a.ID)
	if e != nil {
		t.Fatal(e)
	}
	if e = store.confirmAttachmentDelivery(ctx, member.cap, room.ID, result.Message.ID, a.ID, memberAdmission); e != nil {
		t.Fatal("current delivery denied", e)
	}
	if e = store.HideMessage(ctx, hidden.cap, room.ID, result.Message.ID); e != nil {
		t.Fatal(e)
	}
	if w = req(hidden, http.MethodGet, path, "", nil); w.Code != 404 {
		t.Fatal("hidden download", w.Code)
	}
	if e = store.confirmAttachmentDelivery(ctx, hidden.cap, room.ID, result.Message.ID, a.ID, hiddenAdmission); !errors.Is(e, errChannelNotFound) {
		t.Fatal("hidden late binary delivery allowed", e)
	}
	if e = store.ChangeMember(ctx, 1, room.ID, member.cap.Subject, false); e != nil {
		t.Fatal(e)
	}
	if w = req(member, http.MethodGet, path, "", nil); w.Code != 404 {
		t.Fatal("revoked membership download", w.Code)
	}
	if e = store.ChangeMember(ctx, 1, room.ID, member.cap.Subject, true); e != nil {
		t.Fatal(e)
	}
	if e = store.confirmAttachmentDelivery(ctx, member.cap, room.ID, result.Message.ID, a.ID, memberAdmission); !errors.Is(e, errChannelNotFound) {
		t.Fatal("rejoined stale binary delivery allowed", e)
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
	// Real M009 message and download: raw is byte exact, canonical only gets
	// image presentation. Retry binds original bytes, order and mode.
	imageOwner, imageMember := actorFor(7, true), actorFor(8, false)
	imageRoom, e := store.CreateChannel(ctx, 7, channelInput{Kind: "text", Visibility: "private", Name: "Canonical image fixture"})
	if e != nil {
		t.Fatal(e)
	}
	if e = store.ChangeMember(ctx, 7, imageRoom.ID, 8, true); e != nil {
		t.Fatal(e)
	}
	imageBase := "/api/messenger/v1/channels/" + imageRoom.ID + "/messages"
	imageID := platform.RandomID()
	imageRaw := metadataPNG(t)
	mixed := []attachmentUpload{{Filename: "original.png", Data: imageRaw}, {Filename: "display.png", Data: imageRaw, Presentation: imagePresentation}}
	imageWire, imageCT := attachmentForm(t, attachmentDoc(imageID), mixed)
	w = req(imageOwner, http.MethodPost, imageBase, imageCT, imageWire)
	var imageResult MessageResult
	if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &imageResult) != nil || len(imageResult.Message.Attachments) != 2 {
		t.Fatal("image send", w.Code, w.Body.String())
	}
	original, canonical := imageResult.Message.Attachments[0], imageResult.Message.Attachments[1]
	if original.Presentation != "" || canonical.Presentation != imagePresentation || canonical.ContentType != "image/png" {
		t.Fatal("presentation metadata")
	}
	imagePath := imageBase + "/" + imageResult.Message.ID + "/attachments/"
	w = req(imageMember, http.MethodGet, imagePath+original.ID, "", nil)
	if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), imageRaw) {
		t.Fatal("original changed", w.Code)
	}
	w = req(imageMember, http.MethodGet, imagePath+canonical.ID, "", nil)
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/octet-stream" || bytes.Equal(w.Body.Bytes(), imageRaw) || bytes.Contains(w.Body.Bytes(), []byte("secret-synthetic-metadata")) {
		t.Fatal("canonical binary unsafe", w.Code)
	}
	if w = req(outsider, http.MethodGet, imagePath+canonical.ID, "", nil); w.Code != 404 {
		t.Fatal("image outsider", w.Code)
	}
	w = req(imageOwner, http.MethodPost, imageBase, imageCT, imageWire)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &retry) != nil || retry.Message.Attachments[1].ID != canonical.ID {
		t.Fatal("image exact retry", w.Code)
	}
	mixed[1].Presentation = ""
	imageWire, imageCT = attachmentForm(t, attachmentDoc(imageID), mixed)
	if w = req(imageOwner, http.MethodPost, imageBase, imageCT, imageWire); w.Code != 409 {
		t.Fatal("mode changing retry", w.Code)
	}
	imagePage, e := store.MessageHistory(ctx, 8, imageRoom.ID, 0, 50)
	if e != nil || len(imagePage.Messages) != 1 || imagePage.Messages[0].Attachments[1].Presentation != imagePresentation {
		t.Fatal("history presentation", e)
	}
	if e = store.ChangeMember(ctx, 7, imageRoom.ID, 8, false); e != nil {
		t.Fatal(e)
	}
	if w = req(imageMember, http.MethodGet, imagePath+canonical.ID, "", nil); w.Code != 404 {
		t.Fatal("image membership revoke", w.Code)
	}
	if e = store.DeleteMessage(ctx, imageOwner.cap, imageRoom.ID, imageResult.Message.ID, imageResult.Message.Version); e != nil {
		t.Fatal(e)
	}
	if w = req(imageOwner, http.MethodGet, imagePath+canonical.ID, "", nil); w.Code != 404 {
		t.Fatal("deleted image", w.Code)
	}
	// Failed reserve inside transaction rolls back stream, message and outbox.
	badInput := MessageInput{ClientMessageID: platform.RandomID(), SchemaVersion: 1, Body: json.RawMessage(`{"type":"doc","content":[{"type":"paragraph"}]}`)}
	badAdmission, e := store.attachmentAdmission(ctx, owner.cap, room.ID, currentVersion(room.ID))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = store.sendMessageWithAttachments(ctx, owner.cap, owner.ticket, room.ID, badInput, nil, identity, []attachmentUpload{{Filename: "a.txt", ContentType: "text/plain", Data: []byte("x")}}, func() bool { return false }, &badAdmission); !errors.Is(e, ErrAttachmentStorage) {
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
			admitted, err := store.attachmentAdmission(ctx, quotaActor.cap, channel, 1)
			if err != nil {
				results <- err
				return
			}
			_, err = store.sendMessageWithAttachments(ctx, quotaActor.cap, quotaActor.ticket, channel, input, nil, identity, []attachmentUpload{{Filename: "quota.txt", ContentType: "text/plain", Data: []byte("x")}}, func() bool { return true }, &admitted)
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
