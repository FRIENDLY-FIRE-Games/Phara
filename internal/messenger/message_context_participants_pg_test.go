package messenger

import (
	"context"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/platform"
	"phara/internal/testfixture"
)

// The compact thread summary may name only the first three distinct authors
// of replies that the same viewer can actually read, with the same count and
// latest timestamp as the existing context. No new permission or schema.
func TestMessageContextsVisibleThreadAuthors(t *testing.T) {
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
	db, cleanup := testfixture.FixedMessenger(t, ctx, admin, cfg, "threadauthors")
	defer cleanup()
	store := Store{DB: db, Scope: platform.RandomID()}
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	room, err := store.CreateChannel(ctx, 1, channelInput{Kind: "text", Visibility: "private", Name: "Thread authors fixture"})
	if err != nil {
		t.Fatal(err)
	}
	for _, account := range []int64{2, 3, 4, 5} {
		if err = store.ChangeMember(ctx, 1, room.ID, account, true); err != nil {
			t.Fatal(err)
		}
	}
	var joined time.Time
	if err = db.QueryRow(ctx, `SELECT joined_at FROM messenger_channel_members WHERE channel_id=$1::uuid AND account_id=2 AND left_at IS NULL`, room.ID).Scan(&joined); err != nil {
		t.Fatal(err)
	}
	seed := func(seq, author int64, created time.Time, root string) string {
		t.Helper()
		id := platform.RandomID()
		if _, e := db.Exec(ctx, `INSERT INTO messenger_messages(id,channel_id,message_seq,author_id,client_message_id,created_at,schema_version,body_json,plain_text,request_hash,thread_root_id) VALUES($1::uuid,$2::uuid,$3,$4,gen_random_uuid(),$5,1,'{"type":"doc","content":[{"type":"paragraph"}]}'::jsonb,'',decode(repeat('00',32),'hex'),NULLIF($6,'')::uuid)`, id, room.ID, seq, author, created, root); e != nil {
			t.Fatal(e)
		}
		return id
	}
	old := seed(1, 1, joined.Add(-time.Hour), "")
	seed(2, 1, joined, old)
	root := seed(3, 1, joined, "")
	seed(4, 5, joined.Add(-time.Second), root)
	hidden := seed(5, 5, joined.Add(time.Second), root)
	first := seed(6, 2, joined.Add(2*time.Second), root)
	repeat := seed(7, 2, joined.Add(3*time.Second), root)
	seed(8, 1, joined.Add(4*time.Second), root)
	seed(9, 4, joined.Add(5*time.Second), root)
	last := joined.Add(6*time.Second)
	seed(10, 3, last, root)
	deleted := seed(11, 5, joined.Add(7*time.Second), root)
	if _, err = db.Exec(ctx, `INSERT INTO messenger_message_hides(message_id,account_id) VALUES($1::uuid,2)`, hidden); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `UPDATE messenger_messages SET deleted_at=clock_timestamp(),deleted_by=1 WHERE id=$1::uuid`, deleted); err != nil {
		t.Fatal(err)
	}
	check := func(wantCount int64, wantAuthors []int64) {
		t.Helper()
		got, e := store.MessageContexts(ctx, 2, room.ID, []string{root, old})
		if e != nil || len(got) != 1 || got[0].MessageID != root {
			t.Fatal("exact root access", got, e)
		}
		item := got[0]
		if item.ThreadCount != wantCount || item.ThreadLastAt == nil || !item.ThreadLastAt.Equal(last) || !reflect.DeepEqual(item.ThreadParticipantIDs, wantAuthors) {
			t.Fatal("visible thread projection", item)
		}
	}
	check(5, []int64{2, 1, 4})
	if _, err = db.Exec(ctx, `INSERT INTO messenger_message_hides(message_id,account_id) VALUES($1::uuid,2),($2::uuid,2)`, first, repeat); err != nil {
		t.Fatal(err)
	}
	check(3, []int64{1, 4, 3})
	if got, e := store.MessageContexts(ctx, 99, room.ID, []string{root}); e == nil || len(got) != 0 {
		t.Fatal("outsider acquired thread context", got, e)
	}
	if _, err = db.Exec(ctx, `INSERT INTO messenger_message_hides(message_id,account_id) VALUES($1::uuid,2)`, root); err != nil {
		t.Fatal(err)
	}
	if got, e := store.MessageContexts(ctx, 2, room.ID, []string{root}); e != nil || len(got) != 0 {
		t.Fatal("hidden root leaked participant summary", got, e)
	}
}