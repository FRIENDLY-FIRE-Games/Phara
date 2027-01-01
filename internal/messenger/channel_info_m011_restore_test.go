//go:build channelpreferencesreview

package messenger

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"os"
	"os/exec"
	"path/filepath"
	"phara/internal/platform"
	"phara/internal/schema11"
	"phara/internal/schema72"
	"phara/internal/testfixture"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Only the project-owned exact portable tools may run. Both source and restore
// databases are allocated separately by the existing OID/marker-bound allocator.
// This proves logical custom dump and restore, not encryption or production helper.
func TestChannelInfoM011RegisteredRestorePostgres(t *testing.T) {
	if os.Getenv("PHARA_CHANNEL_INFO_M011_RESTORE_FIXTURE") != "1" {
		t.Skip("requires exact disposable fixed Messenger allocator and pinned tools")
	}
	tool := func(env, hash string) string {
		t.Helper()
		p := os.Getenv(env)
		real, e := filepath.EvalSymlinks(p)
		if e != nil || !filepath.IsAbs(p) || !strings.EqualFold(real, p) {
			t.Fatal("wrong portable tool path", env)
		}
		b, e := os.ReadFile(p)
		if e != nil {
			t.Fatal("portable tool unavailable", env)
		}
		sum := sha256.Sum256(b)
		if hex.EncodeToString(sum[:]) != hash {
			t.Fatal("portable tool digest mismatch", env)
		}
		return p
	}
	dumpTool := tool("PHARA_CHANNEL_INFO_M011_PG_DUMP", "44af4a2db82ef381524990da57d9fd34e680c5f71e28a3836076aac8a5f8529a")
	restoreTool := tool("PHARA_CHANNEL_INFO_M011_PG_RESTORE", "b0fae58ca028bf4e291b7708e5ab8144f1fc2c75154e5eaf0b025c1dab8785e3")
	cfg, e := pgxpool.ParseConfig(os.Getenv("PHARA_TEST_MESSENGER_DATABASE_URL"))
	if e != nil || cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.Port != 55433 || cfg.ConnConfig.Database != "phara_messenger_fixture" || cfg.ConnConfig.User != "phara_messenger_bootstrap" || len(cfg.ConnConfig.Fallbacks) != 0 {
		t.Fatal("wrong disposable allocator")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	admin, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer admin.Close()
	db, clean := testfixture.FixedMessenger(t, ctx, admin, cfg, "m011source")
	defer clean()
	scope := platform.RandomID()
	s := Store{DB: db, Scope: scope}
	x := func(d *pgxpool.Pool, sql string, args ...any) {
		t.Helper()
		if _, e := d.Exec(ctx, sql, args...); e != nil {
			t.Fatal("synthetic SQL", e)
		}
	}
	check := func(d *pgxpool.Pool, sql string, args ...any) {
		t.Helper()
		var ok bool
		if e := d.QueryRow(ctx, sql, args...).Scan(&ok); e != nil || !ok {
			t.Fatal("exact synthetic assertion", e)
		}
	}
	oid := func(d *pgxpool.Pool) uint32 {
		t.Helper()
		var id uint32
		if e := d.QueryRow(ctx, `SELECT oid FROM pg_database WHERE datname=current_database()`).Scan(&id); e != nil || id == 0 {
			t.Fatal("synthetic db OID", e)
		}
		return id
	}
	sourceOID := oid(db)
	if e = s.migrate(ctx, schema72.MessengerVersion); e != nil {
		t.Fatal("historical migration", e)
	}
	channel, epoch, event, nonce, lease := platform.RandomID(), platform.RandomID(), platform.RandomID(), platform.RandomID(), platform.RandomID()
	x(db, `INSERT INTO messenger_channels(id,kind,visibility,name,description,creator_id) VALUES($1,'text','public','Synthetic original','Synthetic purpose',7)`, channel)
	x(db, `INSERT INTO messenger_channel_members(channel_id,account_id,role) VALUES($1,7,'creator')`, channel)
	x(db, `INSERT INTO messenger_draft_quiet_fence_context VALUES(true,$1,$2,1,'open',NULL)`, scope, epoch)
	x(db, `INSERT INTO messenger_draft_quiet_fence_recipient VALUES(7,1,'open',NULL)`)
	x(db, `INSERT INTO messenger_draft_quiet_fence_inbox(event_id,server_scope,incarnation,kind,recipient_id,generation,body_hash,deadline,drain_state) VALUES($1,$2,$3,'global',0,1,decode(repeat('11',32),'hex'),clock_timestamp()+interval '1 hour','pending')`, event, scope, epoch)
	x(db, `INSERT INTO messenger_draft_quiet_fence_nonces VALUES('fixture',$1,$2,decode(repeat('11',32),'hex'),clock_timestamp()+interval '1 hour')`, nonce, event)
	x(db, `INSERT INTO messenger_draft_quiet_receiver_leases VALUES($1,$2,7,$3,1,$4,clock_timestamp()+interval '1 hour',1,0,'active')`, platform.RandomID(), platform.RandomID(), platform.RandomID(), lease)
	t.Setenv("PHARA_MESSENGER_M011_APPROVAL", "")
	if s.migrate(ctx, schema11.MessengerVersion) == nil {
		t.Fatal("unapproved migration admitted")
	}
	check(db, `SELECT (SELECT array_agg(version ORDER BY version) FROM public.messenger_schema_migrations)=ARRAY(SELECT generate_series(1,10)) AND to_regclass('public.messenger_channel_personal_preferences') IS NULL AND to_regclass('public.messenger_channel_info_metadata') IS NULL AND EXISTS(SELECT 1 FROM messenger_channels WHERE id=$1 AND name='Synthetic original')`, channel)
	t.Setenv("PHARA_MESSENGER_M011_APPROVAL", schema11.CatalogPin)
	if e = s.migrate(ctx, schema11.MessengerVersion); e != nil {
		t.Fatal("actual registered migration", e)
	}
	t.Setenv("PHARA_MESSENGER_M011_APPROVAL", "")
	if e = s.migrate(ctx, schema11.MessengerVersion); e != nil {
		t.Fatal("actual idempotent admission", e)
	}
	if schema72.CheckMessenger(ctx, db, scope) == nil {
		t.Fatal("old admission accepted M011")
	}
		if e = schema11.Check(ctx, db, scope); e != nil {
		t.Fatal("exact historical ready", e)
	}
	if e = s.Ready(ctx); e == nil {
		t.Fatal("ordinary readiness admitted historical M011")
	}
	if schema11.Check(ctx, db, platform.RandomID()) == nil {
		t.Fatal("foreign scope admitted")
	}
	check(db, `SELECT EXISTS(SELECT 1 FROM messenger_channels WHERE id=$1 AND name='Synthetic original' AND description='Synthetic purpose') AND EXISTS(SELECT 1 FROM messenger_channel_members WHERE channel_id=$1 AND account_id=7) AND NOT EXISTS(SELECT 1 FROM messenger_channel_personal_preferences) AND NOT EXISTS(SELECT 1 FROM messenger_channel_info_metadata) AND EXISTS(SELECT 1 FROM messenger_draft_quiet_fence_context WHERE incarnation=$2 AND phase='open')`, channel, epoch)
	for _, sql := range []string{`ALTER TABLE messenger_channel_info_metadata ADD COLUMN unexpected text`, `GRANT SELECT ON messenger_channel_personal_preferences TO PUBLIC`, `INSERT INTO messenger_schema_migrations VALUES(12)`} {
		tx, e := db.Begin(ctx)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = tx.Exec(ctx, sql); e != nil {
			tx.Rollback(ctx)
			t.Fatal(e)
		}
		if schema11.CheckTx(ctx, tx, scope) == nil {
			tx.Rollback(ctx)
			t.Fatal("tampered catalogue/ACL admitted")
		}
		if e = tx.Rollback(ctx); e != nil {
			t.Fatal(e)
		}
	}
	x(db, `INSERT INTO messenger_channel_personal_preferences(membership_id,version,favorite,mute_requested) SELECT id,3,true,false FROM messenger_channel_members WHERE channel_id=$1 AND account_id=7`, channel)
	x(db, `INSERT INTO messenger_channel_info_metadata(channel_id,kind,visibility,version,header,handle) VALUES($1,'text','public',4,'Synthetic header','synthetic_handle')`, channel)
	path := filepath.Join(t.TempDir(), "synthetic-m011.dump")
	run := func(d *pgxpool.Pool, program string, args ...string) []byte {
		t.Helper()
		c := d.Config().ConnConfig
		if c.Host != "127.0.0.1" || c.Port != 55433 || c.User != "phara_messenger" || c.Database != "messenger" || len(c.Fallbacks) != 0 {
			t.Fatal("unexpected disposable runtime connection")
		}
		cmd := exec.CommandContext(ctx, program, args...)
		cmd.Env = []string{"PGHOST=127.0.0.1", "PGPORT=55433", "PGDATABASE=messenger", "PGUSER=phara_messenger", "PGPASSWORD=" + c.Password, "PGSSLMODE=disable", "PGCONNECT_TIMEOUT=5"}
		for _, name := range []string{"SystemRoot", "WINDIR", "TEMP", "TMP"} {
			if v := os.Getenv(name); v != "" {
				cmd.Env = append(cmd.Env, name+"="+v)
			}
		}
		out, e := cmd.Output()
		if e != nil {
			t.Fatal("pinned logical backup command failed", filepath.Base(program), e)
		}
		if len(out) > 4*1024*1024 {
			t.Fatal("bounded dump inventory exceeded")
		}
		return out
	}
	run(db, dumpTool, "--no-password", "--format=custom", "--no-owner", "--no-privileges", "--file="+path)
	if st, e := os.Stat(path); e != nil || st.Size() <= 0 || st.Size() > 16*1024*1024 {
		t.Fatal("invalid bounded synthetic archive", e)
	}
	toc := string(run(db, restoreTool, "--list", path))
	t.Logf("native TOC newline counts CRLF=%d LF=%d", strings.Count(toc, "\r\n"), strings.Count(toc, "\n"))
	if failure := m011DurableInventory(toc); failure != "" {
		t.Fatal("exact durable dump inventory missing or duplicate", failure)
	}
	// Source still exact and unchanged before its own verified cleanup; target is independently allocated new OID.
	check(db, `SELECT EXISTS(SELECT 1 FROM messenger_draft_quiet_fence_context WHERE incarnation=$1 AND phase='open') AND EXISTS(SELECT 1 FROM messenger_channel_info_metadata WHERE channel_id=$2 AND header='Synthetic header')`, epoch, channel)
	clean()
	target, done := testfixture.FixedMessenger(t, ctx, admin, cfg, "m011restore")
	defer done()
	if oid(target) == sourceOID {
		t.Fatal("restore did not allocate independent database")
	}
	check(target, `SELECT NOT EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public')`)
	run(target, restoreTool, "--no-password", "--dbname=messenger", "--single-transaction", "--exit-on-error", "--no-owner", "--no-privileges", path)
	if e = schema11.Check(ctx, target, scope); e != nil {
		t.Fatal("restored exact schema", e)
	}
	retire, e := schema11.RetirementSQL()
	if e != nil {
		t.Fatal(e)
	}
	if e = pgx.BeginFunc(ctx, target, func(tx pgx.Tx) error { _, e := tx.Exec(ctx, retire); return e }); e != nil {
		t.Fatal("exact M010 retirement at schema11", e)
	}
	if e = schema11.Check(ctx, target, scope); e != nil {
		t.Fatal("post-retirement exact schema", e)
	}
	check(target, `SELECT EXISTS(SELECT 1 FROM messenger_channel_info_metadata WHERE channel_id=$1 AND version=4 AND header='Synthetic header' AND handle='synthetic_handle' AND public_handle='synthetic_handle') AND EXISTS(SELECT 1 FROM messenger_channel_personal_preferences p JOIN messenger_channel_members m ON m.id=p.membership_id WHERE m.channel_id=$1 AND m.account_id=7 AND p.version=3 AND p.favorite AND NOT p.mute_requested) AND EXISTS(SELECT 1 FROM messenger_channels WHERE id=$1 AND name='Synthetic original' AND description='Synthetic purpose') AND EXISTS(SELECT 1 FROM messenger_draft_quiet_fence_context WHERE server_scope=$2 AND incarnation<>$3 AND phase='unknown') AND EXISTS(SELECT 1 FROM messenger_draft_quiet_fence_recipient WHERE recipient_id=7 AND phase='unknown') AND EXISTS(SELECT 1 FROM messenger_draft_quiet_fence_inbox WHERE event_id=$4 AND drain_state='unconfirmed' AND terminal_at IS NOT NULL) AND EXISTS(SELECT 1 FROM messenger_draft_quiet_fence_nonces WHERE nonce=$5 AND event_id=$4) AND EXISTS(SELECT 1 FROM messenger_draft_quiet_receiver_leases WHERE lease_id=$6 AND state='closed')`, channel, scope, epoch, event, nonce, lease)
	restored := Store{DB: target, Scope: scope}
	t.Setenv("PHARA_MESSENGER_M011_APPROVAL", "")
	if e = restored.migrate(ctx, schema11.MessengerVersion); e != nil {
		t.Fatal("restored normal exact startup", e)
	}
	t.Log("M011 normal migration, exact ACL/catalog/foreign/future denial, old boundary refusal, independent custom dump/restore, durable rows and exact quiet retirement passed")
}

var m011DurableTables = []string{"messenger_channel_personal_preferences", "messenger_channel_info_metadata", "messenger_draft_quiet_fence_context", "messenger_draft_quiet_fence_recipient", "messenger_draft_quiet_fence_inbox", "messenger_draft_quiet_fence_nonces", "messenger_draft_quiet_receiver_leases", "messenger_draft_quiet_fence_expected", "messenger_draft_quiet_writer_claims", "messenger_channel_mention_review_rate", "messenger_channel_mention_review_intent", "messenger_channel_mention_review_dispatch"}

// Native pg_restore emits CRLF on Windows. Normalize only line endings, then
// require the same exact TABLE and TABLE DATA match count for every durable table.
func m011DurableInventory(toc string) string {
	toc = strings.ReplaceAll(toc, "\r\n", "\n")
	if strings.ContainsRune(toc, '\r') {
		return "malformed-line-ending"
	}
	for _, name := range m011DurableTables {
		for _, kind := range []string{"TABLE", "TABLE DATA"} {
			r := regexp.MustCompile(`(?m)^\d+; \d+ \d+ ` + kind + ` public ` + name + ` [^\r\n]+$`)
			if len(r.FindAllString(toc, -1)) != 1 {
				return name + " " + kind
			}
		}
	}
	return ""
}
func TestM011NativeDumpInventoryLineEndings(t *testing.T) {
	var rows strings.Builder
	for _, name := range m011DurableTables {
		rows.WriteString("1; 1259 42 TABLE public " + name + " phara_messenger\n2; 0 42 TABLE DATA public " + name + " phara_messenger\n")
	}
	lf := rows.String()
	crlf := strings.ReplaceAll(lf, "\n", "\r\n")
	old := regexp.MustCompile(`(?m)^\d+; \d+ \d+ TABLE public messenger_channel_personal_preferences [^\r\n]+$`)
	if len(old.FindAllString(lf, -1)) != 1 || len(old.FindAllString(crlf, -1)) != 0 {
		t.Fatal("old exact matcher failure not reproduced")
	}
	for _, toc := range []string{lf, crlf} {
		if got := m011DurableInventory(toc); got != "" {
			t.Fatal(got)
		}
	}
	missing := strings.Replace(lf, "2; 0 42 TABLE DATA public messenger_channel_personal_preferences phara_messenger\n", "", 1)
	duplicate := lf + "1; 1259 42 TABLE public messenger_channel_personal_preferences phara_messenger\n"
	wrongSchema := strings.Replace(lf, "TABLE public messenger_channel_personal_preferences", "TABLE other messenger_channel_personal_preferences", 1)
	for _, toc := range []string{missing, duplicate, wrongSchema, lf + "\r"} {
		if m011DurableInventory(toc) == "" {
			t.Fatal("malformed/missing/duplicate inventory accepted")
		}
	}
}
