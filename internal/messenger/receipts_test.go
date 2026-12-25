package messenger

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/platform"
)

func TestReceiptProofAndSparseRanges(t *testing.T) {
	secret := bytes.Repeat([]byte{7}, 32)
	key := ReceiptKey(secret)
	if len(key) != 32 || bytes.Equal(key, secret) || ReceiptKey(nil) != nil {
		t.Fatal("receipt domain key derivation")
	}
	cap := platform.Capability{Subject: 9, ServerScope: platform.RandomID(), SessionID: platform.RandomID(), SessionEpoch: 2}
	m := Message{ID: platform.RandomID(), ChannelID: platform.RandomID(), Seq: 11}
	token := receiptToken(key, cap, 21, m.ChannelID, m.ID, m.Seq)
	if !validReceiptToken(key, cap, 21, m, token) {
		t.Fatal("valid issued proof")
	}
	for _, mut := range []func(*platform.Capability){func(c *platform.Capability) { c.Subject++ }, func(c *platform.Capability) { c.ServerScope = platform.RandomID() }, func(c *platform.Capability) { c.SessionID = platform.RandomID() }, func(c *platform.Capability) { c.SessionEpoch++ }} {
		c := cap
		mut(&c)
		if validReceiptToken(key, c, 21, m, token) {
			t.Fatal("cross-boundary token")
		}
	}
	if validReceiptToken(key, cap, 22, m, token) {
		t.Fatal("rejoined member reused proof")
	}
	different := m
	different.Seq++
	if validReceiptToken(key, cap, 21, different, token) {
		t.Fatal("wrong sequence accepted")
	}
	if validReceiptToken(ReceiptKey(bytes.Repeat([]byte{8}, 32)), cap, 21, m, token) {
		t.Fatal("wrong key accepted")
	}
	if got := sequenceRanges([]int64{7, 2, 4, 3, 7, 9, 10}); got != "{[2,5),[7,8),[9,11)}" {
		t.Fatal("incorrect gap range", got)
	}
	if got := sequenceRanges(nil); got != "{}" {
		t.Fatal("empty ranges", got)
	}
	in := []ReceiptProof{{m.ID, token}, {m.ID, token}}
	if out, e := canonicalProofs(in); e != nil || len(out) != 1 {
		t.Fatal("exact retry", e)
	}
	in[1].Token = strings.Repeat("x", 43)
	if _, e := canonicalProofs(in); e == nil {
		t.Fatal("conflicting duplicate proof accepted")
	}
}

func TestM004UpgradeRetainsMessagesWithoutInventedReceipts(t *testing.T) {
	dsn := os.Getenv("PHARA_TEST_MESSENGER_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires disposable local messenger fixture")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil || cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.Database != "phara_messenger_fixture" {
		t.Fatal("expected disposable loopback messenger fixture")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	admin, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := "m004_" + strings.ReplaceAll(platform.RandomID(), "-", "")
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
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := db.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	scope, channel, id := platform.RandomID(), platform.RandomID(), platform.RandomID()
	exec(migration001)
	exec(`INSERT INTO messenger_platform_config(server_scope) VALUES($1::uuid)`, scope)
	exec(migration002)
	exec(`INSERT INTO messenger_channels(id,kind,visibility,name,creator_id) VALUES($1::uuid,'text','public','M003 seeded channel',1)`, channel)
	exec(`INSERT INTO messenger_channel_members(channel_id,account_id,role) VALUES($1::uuid,1,'creator'),($1::uuid,2,'member')`, channel)
	exec(migration003)
	exec(`INSERT INTO messenger_channel_streams(channel_id,message_seq,event_seq) VALUES($1::uuid,1,1)`, channel)
	exec(`INSERT INTO messenger_messages(id,channel_id,message_seq,author_id,client_message_id,schema_version,body_json,plain_text,request_hash) VALUES($1::uuid,$2::uuid,1,1,$3::uuid,1,'{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Seeded old message"}]}]}','Seeded old message',$4)`, id, channel, platform.RandomID(), bytes.Repeat([]byte{1}, 32))
	exec(`INSERT INTO messenger_channel_event_log(channel_id,event_seq,event_type,message_id) VALUES($1::uuid,1,'message.created',$2::uuid)`, channel, id)
	exec(`INSERT INTO messenger_stream_acknowledgements(membership_id,channel_id,account_id,event_seq) SELECT id,channel_id,account_id,1 FROM messenger_channel_members WHERE channel_id=$1::uuid AND account_id=2`, channel)
	store := Store{DB: db, Scope: scope}
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err = store.Migrate(ctx); err != nil {
		t.Fatal("idempotent rerun", err)
	}
	page, err := store.MessageHistory(ctx, 2, channel, 0, 50)
	if err != nil || len(page.Messages) != 1 || page.Messages[0].ID != id || page.Messages[0].PlainText != "Seeded old message" {
		t.Fatal("message lost", page, err)
	}
	status, _, err := store.ReceiptStatus(ctx, 1, channel, []string{id}, 0)
	if err != nil || len(status) != 1 || status[0].ReceiptSummary.ExpectedRecipientCount != 1 || status[0].ReceiptSummary.DeliveredCount != 0 || status[0].ReceiptSummary.ReadCount != 0 {
		t.Fatal("legacy ack invented receipt", status, err)
	}
	var ack int64
	if err = db.QueryRow(ctx, `SELECT event_seq FROM messenger_stream_acknowledgements WHERE channel_id=$1::uuid AND account_id=2`, channel).Scan(&ack); err != nil || ack != 1 {
		t.Fatal("transport ACK lost", ack, err)
	}
}
