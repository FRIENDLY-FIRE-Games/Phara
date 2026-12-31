//go:build channelpreferencesreview

package messenger

import (
	"context"
	_ "embed"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"os"
	"phara/internal/platform"
	"phara/internal/schema11"
	"phara/internal/schema72"
	"phara/internal/testfixture"
	"testing"
	"time"
)

// Measurement only, never production admission. The exact normal schema10
// fixture is first migrated and verified through the historical runtime.
//
//go:embed migrations/011_channel_info.sql
var measureM011 string

func TestChannelInfoM011MeasurePostgres(t *testing.T) {
	if os.Getenv("PHARA_CHANNEL_INFO_M011_MEASURE_FIXTURE") != "1" {
		t.Skip("requires exact disposable fixed Messenger allocator")
	}
	cfg, e := pgxpool.ParseConfig(os.Getenv("PHARA_TEST_MESSENGER_DATABASE_URL"))
	if e != nil || cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.Port != 55433 || cfg.ConnConfig.Database != "phara_messenger_fixture" || cfg.ConnConfig.User != "phara_messenger_bootstrap" || len(cfg.ConnConfig.Fallbacks) != 0 {
		t.Fatal("wrong isolated allocator")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	admin, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer admin.Close()
	db, cleanup := testfixture.FixedMessenger(t, ctx, admin, cfg, "channelm011measure")
	defer cleanup()
	scope := platform.RandomID()
	s := Store{DB: db, Scope: scope}
	if e = s.migrate(ctx, schema72.MessengerVersion); e != nil {
		t.Fatal(e)
	}
	if e = schema72.CheckMessenger(ctx, db, scope); e != nil {
		t.Fatal(e)
	}
	e = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error { _, e := tx.Exec(ctx, measureM011); return e })
	if e != nil {
		t.Fatal(e)
	}
	if e = schema72.CheckMessenger(ctx, db, scope); e == nil {
		t.Fatal("old admission accepted M011")
	}
	tx, e := db.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead})
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	if _, e = tx.Exec(ctx, "SET LOCAL search_path=pg_catalog"); e != nil {
		t.Fatal(e)
	}
	for _, name := range []string{"messenger-catalog11.query", "messenger-quiet-catalog11.query"} {
		q, e := schema11.Query(name)
		if e != nil {
			t.Fatal(e)
		}
		var got string
		if e = tx.QueryRow(ctx, q).Scan(&got); e != nil || len(got) != 64 {
			t.Fatal("invalid catalogue measurement", name, e)
		}
		t.Log(name, got)
		if name == "messenger-quiet-catalog11.query" && got != schema72.MessengerPin {
			t.Fatal("historical M010 catalogue changed")
		}
	}
	q, e := schema11.Query("messenger-acl11.query")
	if e != nil {
		t.Fatal(e)
	}
	var ok bool
	if e = tx.QueryRow(ctx, q).Scan(&ok); e != nil || !ok {
		t.Fatal("actual target ACL refused", e)
	}
}
