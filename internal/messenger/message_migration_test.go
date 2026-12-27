package messenger

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/platform"
)

func TestM003UpgradeWithExistingChannel(t *testing.T) {
	dsn := os.Getenv("PHARA_TEST_MESSENGER_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires disposable local messenger fixture")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil || cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.Database != "phara_messenger_fixture" {
		t.Fatal("expected disposable local messenger fixture")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	admin, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := "m003_" + strings.ReplaceAll(platform.RandomID(), "-", "")
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if _, err := admin.Exec(cleanup, "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE"); err != nil {
			t.Error(err)
		}
	}()
	config := cfg.Copy()
	config.ConnConfig.RuntimeParams["search_path"] = schema
	db, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	scope, channel := platform.RandomID(), platform.RandomID()
	if _, err = db.Exec(ctx, migration001); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `INSERT INTO messenger_platform_config(server_scope) VALUES($1::uuid)`, scope); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, migration002); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `INSERT INTO messenger_channels(id,kind,visibility,name,creator_id) VALUES($1::uuid,'text','private','Seeded M002',42)`, channel); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `INSERT INTO messenger_channel_members(channel_id,account_id,role) VALUES($1::uuid,42,'creator')`, channel); err != nil {
		t.Fatal(err)
	}
	store := Store{DB: db, Scope: scope}
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err = store.Migrate(ctx); err != nil {
		t.Fatal("no-op rerun", err)
	}
	var versions string
	var rows int
	if err = db.QueryRow(ctx, `SELECT string_agg(version::text,',' ORDER BY version) FROM messenger_schema_migrations`).Scan(&versions); err != nil || versions != "1,2,3,4,5,6,7,8,9" {
		t.Fatal("migration order", versions, err)
	}
	if err = db.QueryRow(ctx, `SELECT count(*) FROM messenger_channels c JOIN messenger_channel_members m ON c.id=m.channel_id WHERE c.id=$1::uuid AND c.name='Seeded M002' AND m.account_id=42`, channel).Scan(&rows); err != nil || rows != 1 {
		t.Fatal("M002 state lost", rows, err)
	}
	page, err := store.MessageHistory(ctx, 42, channel, 0, 50)
	if err != nil || page.ServerCursor != 0 || len(page.Messages) != 0 {
		t.Fatal("empty M003 history on retained channel", page, err)
	}
	// M006 uses the same restricted, disposable database and current channel membership.
	voice := platform.RandomID()
	if _, err = db.Exec(ctx, `INSERT INTO messenger_channels(id,kind,visibility,name,creator_id) VALUES($1::uuid,'voice','private','Seeded H moderation',42)`, voice); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `INSERT INTO messenger_channel_members(channel_id,account_id,role) VALUES($1::uuid,42,'creator'),($1::uuid,43,'member'),($1::uuid,44,'member')`, voice); err != nil {
		t.Fatal(err)
	}
	if err = store.SetVoiceMuted(ctx, 45, voice, 43, true, true); !errors.Is(err, errVoiceDenied) {
		t.Fatal("outsider platform admin bypass", err)
	}
	if err = store.SetVoiceMuted(ctx, 44, voice, 43, true, false); !errors.Is(err, errVoiceDenied) {
		t.Fatal("ordinary member moderation", err)
	}
	if err = store.SetVoiceMuted(ctx, 42, voice, 43, true, false); err != nil {
		t.Fatal("creator moderation", err)
	}
	if err = store.SetVoiceMuted(ctx, 42, voice, 43, true, false); err != nil {
		t.Fatal("idempotent moderation", err)
	}
	if muted, e := store.VoiceMuted(ctx, voice, 43); e != nil || !muted {
		t.Fatal("durable muted state", muted, e)
	}
	if err = store.SetVoiceMuted(ctx, 44, voice, 43, false, true); err != nil {
		t.Fatal("member platform admin release", err)
	}
	if muted, e := store.VoiceMuted(ctx, voice, 43); e != nil || muted {
		t.Fatal("durable unmute state", muted, e)
	}
	if err = db.QueryRow(ctx, `SELECT count(*) FROM messenger_voice_moderation_audit WHERE channel_id=$1::uuid AND account_id=43`, voice).Scan(&rows); err != nil || rows != 2 {
		t.Fatal("append-only exactly two changes", rows, err)
	}
}
func TestM007AttachmentUpgradePreservesText(t *testing.T) {
	dsn := os.Getenv("PHARA_TEST_MESSENGER_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires disposable local messenger fixture")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil || cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.Database != "phara_messenger_fixture" {
		t.Fatal("expected disposable local messenger fixture")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	admin, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := "m007_" + strings.ReplaceAll(platform.RandomID(), "-", "")
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if _, err := admin.Exec(cleanup, "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE"); err != nil {
			t.Error(err)
		}
	}()
	config := cfg.Copy()
	config.ConnConfig.RuntimeParams["search_path"] = schema
	db, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	scope := platform.RandomID()
	if _, err = db.Exec(ctx, migration001); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `INSERT INTO messenger_platform_config(server_scope) VALUES($1::uuid)`, scope); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, migration002); err != nil {
		t.Fatal(err)
	}
	// A real populated M007 deployed schema, before either attachment DDL.
	// Retain original text history, stream sequence and exact text hash.
	for _, migration := range []string{migration003, migration004, migration005, migration006, migration007} {
		if _, err = db.Exec(ctx, migration); err != nil {
			t.Fatal(err)
		}
	}
	oldChannel, oldMessage, oldClient := platform.RandomID(), platform.RandomID(), platform.RandomID()
	if _, err = db.Exec(ctx, `INSERT INTO messenger_channels(id,kind,visibility,name,creator_id) VALUES($1::uuid,'text','private','Seeded M007 text',42)`, oldChannel); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `INSERT INTO messenger_channel_members(channel_id,account_id,role) VALUES($1::uuid,42,'creator')`, oldChannel); err != nil {
		t.Fatal(err)
	}
	input := MessageInput{ClientMessageID: oldClient, SchemaVersion: 1, Body: json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"M007 text before upgrade"}]}]}`)}
	body, err := NormalizeMessageBody(input.Body, scope)
	if err != nil {
		t.Fatal(err)
	}
	oldHash := messageRequestHash(body, input)
	if _, err = db.Exec(ctx, `INSERT INTO messenger_messages(id,channel_id,message_seq,author_id,client_message_id,schema_version,body_json,plain_text,request_hash) VALUES($1::uuid,$2::uuid,1,42,$3::uuid,1,$4,$5,$6)`, oldMessage, oldChannel, oldClient, body.JSON, body.PlainText, oldHash[:]); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `INSERT INTO messenger_channel_streams(channel_id,message_seq,event_seq) VALUES($1::uuid,1,1)`, oldChannel); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `INSERT INTO messenger_channel_event_log(channel_id,event_seq,event_type,message_id) VALUES($1::uuid,1,'message.created',$2::uuid)`, oldChannel, oldMessage); err != nil {
		t.Fatal(err)
	}
	store := Store{DB: db, Scope: scope}
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err = store.Migrate(ctx); err != nil {
		t.Fatal("no-op rerun", err)
	}
	oldPage, err := store.MessageHistory(ctx, 42, oldChannel, 0, 50)
	if err != nil || len(oldPage.Messages) != 1 || oldPage.Messages[0].ID != oldMessage || oldPage.Messages[0].ClientMessageID != oldClient || oldPage.Messages[0].PlainText != "M007 text before upgrade" || len(oldPage.Messages[0].Attachments) != 0 || oldPage.ServerCursor != 1 {
		t.Fatal("M007 text history changed", err)
	}
	// Existing legacy exact retry hash is unchanged.
	var keptHash []byte
	if err = db.QueryRow(ctx, `SELECT request_hash FROM messenger_messages WHERE id=$1::uuid`, oldMessage).Scan(&keptHash); err != nil || !bytes.Equal(keptHash, oldHash[:]) {
		t.Fatal("M007 hash changed", err)
	}
	if err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		a, e := messageChannelAccess(ctx, tx, 42, oldChannel, false)
		if e != nil {
			return e
		}
		r, found, e := existingMessage(ctx, tx, 42, oldChannel, oldClient, a, oldHash)
		if e != nil {
			return e
		}
		if !found || !r.Duplicate || r.Message.ID != oldMessage || r.EventSeq != 1 {
			return errors.New("M007 exact retry identity changed")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
func TestMessageHubCoalescesAndBounds(t *testing.T) {
	hub := NewMessageHub()
	channel := platform.RandomID()
	first, ok := hub.Subscribe(channel, 1)
	if !ok {
		t.Fatal("first subscription")
	}
	second, ok := hub.Subscribe(channel, 1)
	if !ok {
		t.Fatal("second device")
	}
	if hub.Presence(channel) != 1 {
		t.Fatal("devices double counted presence")
	}
	other, ok := hub.Subscribe(channel, 2)
	if !ok || hub.Presence(channel) != 2 {
		t.Fatal("missing participant")
	}
	for i := 0; i < 1000; i++ {
		hub.Wake(channel)
	}
	if len(first.wake) != 1 || len(second.wake) != 1 || len(other.wake) != 1 {
		t.Fatal("unbounded/non-coalesced wake backlog")
	}
	hub.Unsubscribe(first)
	if hub.Presence(channel) != 2 {
		t.Fatal("one device disconnect hid user")
	}
	hub.Unsubscribe(second)
	if hub.Presence(channel) != 1 {
		t.Fatal("last device not cleared")
	}
	for i := 0; i < 7; i++ {
		if _, ok = hub.Subscribe(channel, 2); !ok {
			t.Fatal("unexpected session limit")
		}
	}
	if _, ok = hub.Subscribe(channel, 2); ok {
		t.Fatal("per-account limit not enforced")
	}
	now := time.Now()
	for i := 0; i < 12; i++ {
		if !hub.AllowSend(1, now) {
			t.Fatal("burst rejected")
		}
	}
	if hub.AllowSend(1, now) {
		t.Fatal("rate limit missing")
	}
	if !hub.AllowSend(1, now.Add(time.Second)) {
		t.Fatal("rate limiter did not refill")
	}
}
