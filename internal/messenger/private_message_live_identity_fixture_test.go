package messenger

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/auth"
	"phara/internal/platform"
)

// A distinct, fresh, explicitly owned fixture cluster is mandatory. This test
// never provisions a production service or shares DB credentials between services.
func TestPrivateMessageReceiptLiveIdentityFixture(t *testing.T) {
	if os.Getenv("PHARA_TEST_MESSAGE_LIVE_IDENTITY") != "1" {
		t.Skip("requires dedicated two-database live identity fixture")
	}
	budget := 40 * time.Second
	if os.Getenv("PHARA_TEST_MESSAGE_LIVE_PROVIDER") == "1" {
		budget = 225 * time.Second
	}
	ctx, cancel := context.WithTimeout(t.Context(), budget)
	defer cancel()
	marker := os.Getenv("PHARA_TEST_RESTORATION_AUTHORITY_CLUSTER")
	if !regexp.MustCompile("^phara-cache-proof-[0-9a-f]{24}$").MatchString(marker) {
		t.Fatal("owned fixture cluster marker required")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal("live identity fixture operation failed (redacted)")
		}
	}
	connect := func(config *pgxpool.Config) *pgxpool.Pool {
		t.Helper()
		pool, e := pgxpool.NewWithConfig(ctx, config)
		must(e)
		t.Cleanup(pool.Close)
		must(pool.Ping(ctx))
		return pool
	}
	guarded := func(env, name string) (*pgxpool.Config, *pgxpool.Pool) {
		t.Helper()
		cfg, e := pgxpool.ParseConfig(os.Getenv(env))
		if e != nil || cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.Database != name || cfg.ConnConfig.Port == 0 || cfg.ConnConfig.Port == 5432 || len(cfg.ConnConfig.Fallbacks) != 0 || cfg.ConnConfig.TLSConfig != nil {
			t.Fatal("dedicated database guard failed")
		}
		cfg.MaxConns = 4
		db := connect(cfg)
		var valid bool
		must(db.QueryRow(ctx, `SELECT current_database()=$1 AND inet_server_addr()=inet '127.0.0.1' AND inet_client_addr()=inet '127.0.0.1' AND inet_server_port()=$2 AND current_setting('cluster_name')=$3 AND current_setting('listen_addresses')='127.0.0.1'`, name, int(cfg.ConnConfig.Port), marker).Scan(&valid))
		if !valid {
			t.Fatal("actual cluster guard failed")
		}
		return cfg, db
	}
	icfg, ia := guarded("PHARA_TEST_MESSAGE_IDENTITY_DATABASE_URL", "phara_cache_message_identity_fixture")
	mcfg, ma := guarded("PHARA_TEST_MESSAGE_MESSENGER_DATABASE_URL", "phara_cache_message_messenger_fixture")
	if icfg.ConnConfig.Port != mcfg.ConnConfig.Port {
		t.Fatal("expected same isolated cluster")
	}
	var empty bool
	must(ia.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM phara_accounts) AND (SELECT max(version)=67 FROM phara_schema_migrations)`).Scan(&empty))
	if !empty {
		t.Fatal("fresh migrated identity fixture required")
	}
	must(ma.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM pg_tables WHERE schemaname='public')`).Scan(&empty))
	if !empty {
		t.Fatal("fresh empty messenger fixture required")
	}
	var scope string
	must(ia.QueryRow(ctx, `SELECT server_scope::text FROM phara_platform_config WHERE singleton`).Scan(&scope))
	exec := func(db *pgxpool.Pool, sql string, args ...any) {
		t.Helper()
		_, e := db.Exec(ctx, sql, args...)
		must(e)
	}
	suffix := strings.ReplaceAll(platform.RandomID(), "-", "")[:12]
	ir, mr := "cache_identity_"+suffix, "cache_messenger_"+suffix
	// Same restricted grant block checked by TestPlatformContracts; no real password.
	exec(ia, "CREATE ROLE "+ir+" LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD 'fixture-password-not-for-production'")
	exec(ma, "CREATE ROLE "+mr+" LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD 'fixture-password-not-for-production'")
	script, e := os.ReadFile("../../deploy/provision-platform.sh")
	must(e)
	grants := string(script)
	start, end := strings.Index(grants, "GRANT CONNECT ON DATABASE"), strings.LastIndex(grants, "\nSQL")
	if start < 0 || end <= start {
		t.Fatal("missing existing platform grant block")
	}
	grants = strings.ReplaceAll(grants[start:end], "DATABASE phara TO", "DATABASE phara_cache_message_identity_fixture TO")
	grants = strings.ReplaceAll(grants, "TO phara_platform;", "TO "+ir+";")
	grants = strings.ReplaceAll(grants, "'phara_platform'", "'"+ir+"'")
	exec(ia, "REVOKE CONNECT ON DATABASE phara_cache_message_identity_fixture FROM PUBLIC")
	exec(ia, grants)
	exec(ma, "REVOKE CONNECT ON DATABASE phara_cache_message_messenger_fixture FROM PUBLIC; GRANT CONNECT ON DATABASE phara_cache_message_messenger_fixture TO "+mr+"; GRANT USAGE,CREATE ON SCHEMA public TO "+mr)
	roleConfig := func(admin *pgxpool.Config, role string) *pgxpool.Config {
		out := admin.Copy()
		out.ConnConfig.User = role
		out.ConnConfig.Password = "fixture-password-not-for-production"
		return out
	}
	idDB, msDB := connect(roleConfig(icfg, ir)), connect(roleConfig(mcfg, mr))
	for _, pair := range []*pgxpool.Config{roleConfig(icfg, mr), roleConfig(mcfg, ir)} {
		pool, e := pgxpool.NewWithConfig(ctx, pair)
		must(e)
		e = pool.Ping(ctx)
		pool.Close()
		if e == nil {
			t.Fatal("cross-service database connection accepted")
		}
	}
	store := Store{DB: msDB, Scope: scope}
	must(store.Migrate(ctx))
	newActor := func(email string, admin bool) int64 {
		t.Helper()
		var id int64
		must(ia.QueryRow(ctx, `INSERT INTO phara_accounts(email,totp_secret,activated_at,is_first_admin) VALUES($1,$2,clock_timestamp(),$3) RETURNING id`, email, []byte{1}, admin).Scan(&id))
		return id
	}
	owner, reader, outside := newActor("cache-owner@example.invalid", false), newActor("cache-reader@example.invalid", false), newActor("cache-admin@example.invalid", true)
	newSession := func(actor int64) (string, []byte) {
		t.Helper()
		b := make([]byte, 32)
		_, e := rand.Read(b)
		must(e)
		token := base64.RawURLEncoding.EncodeToString(b)
		clear(b)
		digest := sha256.Sum256([]byte(token))
		exec(ia, `INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES($1,$2,clock_timestamp()+interval '1 hour',true)`, digest[:], actor)
		return token, digest[:]
	}
	ownerToken, _ := newSession(owner)
	readerToken, readerHash := newSession(reader)
	outsideToken, _ := newSession(outside)
	exec(idDB, `UPDATE phara_platform_config SET capture_enabled=true WHERE singleton`)
	public, private, e := ed25519.GenerateKey(rand.Reader)
	must(e)
	randomKey := func() []byte { b := make([]byte, 32); _, e := rand.Read(b); must(e); return b }
	gateway, service, webhook := randomKey(), randomKey(), randomKey()
	keys := map[string]ed25519.PublicKey{"cache-fixture": public}
	origin := "https://cache-fixture.invalid"
	identityReader, e := auth.NewPlatformReader(idDB, origin)
	must(e)
	msMux := http.NewServeMux()
	msHTTP := httptest.NewServer(msMux)
	defer msHTTP.Close()
	facade, e := auth.NewPlatformFacade(identityReader, auth.PlatformConfig{Scope: scope, Signer: platform.Signer{KeyID: "cache-fixture", Key: private}, Keys: keys, GatewayKey: gateway, ServiceKey: service, WorkspaceOrigin: msHTTP.URL, MessengerOrigin: msHTTP.URL})
	must(e)
	authMux := http.NewServeMux()
	facade.Register(authMux)
	var introspections atomic.Int64
	authHTTP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/internal/platform/introspect" {
			introspections.Add(1)
		}
		authMux.ServeHTTP(w, r)
	}))
	defer authHTTP.Close()
	identity, e := NewRemoteIdentity(authHTTP.URL, service)
	must(e)
	verifier := platform.Verifier{Scope: scope, Audience: "messenger", Keys: keys}
	hook := platform.WebhookKey{ID: "cache-fixture", Secret: webhook}
	server := Server{Store: store, Identity: identity, PublicOrigin: origin, Tickets: verifier, Webhooks: platform.WebhookVerifier{Scope: scope, Keys: map[string][]byte{hook.ID: webhook}}}
	msMux.Handle("/", server.Handler())
	sender, e := platform.NewSender(platform.Outbox{DB: idDB}, msHTTP.URL, scope, hook)
	must(e)
	client := platform.InternalClient(3 * time.Second)
	issue := func(token string, account int64) (string, int) {
		t.Helper()
		r, e := http.NewRequestWithContext(ctx, "GET", authHTTP.URL+"/internal/platform/ticket", nil)
		must(e)
		r.AddCookie(&http.Cookie{Name: "__Host-phara_session", Value: token})
		r.Header.Set("X-Phara-Gateway-Key", base64.StdEncoding.EncodeToString(gateway))
		r.Header.Set("X-Phara-Account", strconv.FormatInt(account, 10))
		res, e := client.Do(r)
		must(e)
		defer res.Body.Close()
		return res.Header.Get("X-Phara-Capability"), res.StatusCode
	}
	legitimate := func(token string, account int64) (string, platform.Capability) {
		t.Helper()
		ticket, code := issue(token, account)
		if code != 204 || ticket == "" {
			t.Fatal("real gateway capability missing")
		}
		cap, e := verifier.Verify(ticket, time.Now())
		must(e)
		if cap.Subject != account {
			t.Fatal("wrong signed actor")
		}
		return ticket, cap
	}
	ownerTicket, ownerCap := legitimate(ownerToken, owner)
	readerTicket, readerCap := legitimate(readerToken, reader)
	outsideTicket, outsideCap := legitimate(outsideToken, outside)
	if !outsideCap.Has("platform:admin") {
		t.Fatal("fixture admin role absent")
	}
	if tkt, code := issue(readerToken, owner); code != 401 || tkt != "" {
		t.Fatal("cross-account ticket minted")
	}
	channel, e := store.CreateChannel(ctx, owner, channelInput{Kind: "text", Visibility: "private", Name: "fixture"})
	must(e)
	must(store.ChangeMember(ctx, owner, channel.ID, reader, true))
	sent, e := store.SendMessage(ctx, ownerCap, ownerTicket, channel.ID, MessageInput{ClientMessageID: platform.RandomID(), SchemaVersion: 1, Body: json.RawMessage(fixtureBody)}, nil, identity)
	must(e)
	target := messageFixtureTarget{"message", channel.ID, sent.Message.ID, sent.Message.Version}
	f := messageReceiptFixture{server: server, lineage: platform.RandomID()}
	req := func(ticket string, account int64) *http.Request {
		r := httptest.NewRequest("POST", origin+"/fixture/private-message-receipt", nil).WithContext(ctx)
		r.Header.Set("Origin", origin)
		r.Header.Set("X-Phara-Capability", ticket)
		r.Header.Set("X-Phara-Account", strconv.FormatInt(account, 10))
		return r
	}
	reject := func(err error) {
		t.Helper()
		if err == nil {
			t.Fatal("unauthorized proof accepted")
		}
	}
	r := req(readerTicket, reader)
	before := introspections.Load()
	p, e := f.enroll(r, target)
	must(e)
	if introspections.Load() != before+2 || p.Account != reader || p.Scope != scope {
		t.Fatal("real double introspection or receipt scope absent")
	}
	fresh, e := f.inspect(r, target)
	must(e)
	if fresh != p {
		t.Fatal("live receipt changed")
	}
	_, e = f.enroll(req(outsideTicket, outside), target)
	reject(e)
	_, e = f.enroll(req(readerTicket, owner), target)
	reject(e)
	wrong := req(readerTicket, reader)
	wrong.Header.Set("Origin", "https://foreign.invalid")
	_, e = f.enroll(wrong, target)
	reject(e)
	_, e = f.enroll(r, target)
	must(e)
	// Real identity credential rotation changes session epoch in existing DB trigger,
	// before messenger receives any webhook. New ticket cannot reuse prior receipt.
	exec(ia, `UPDATE phara_web_sessions SET expires_at=expires_at+interval '1 minute' WHERE token_hash=$1`, readerHash)
	_, e = f.inspect(r, target)
	reject(e)
	replacement, replacementCap := legitimate(readerToken, reader)
	if replacementCap.SessionID != readerCap.SessionID || replacementCap.SessionEpoch <= readerCap.SessionEpoch {
		t.Fatal("real session epoch did not advance")
	}
	r = req(replacement, reader)
	_, e = f.enroll(r, target)
	must(e)
	exec(ia, `DELETE FROM phara_web_sessions WHERE token_hash=$1`, readerHash)
	revoked, e := store.Revoked(ctx, replacementCap)
	must(e)
	if revoked {
		t.Fatal("fixture expected pre-webhook state")
	}
	before = introspections.Load()
	_, e = f.inspect(r, target)
	reject(e)
	if introspections.Load() != before+1 {
		t.Fatal("live facade did not deny revoked session")
	}
	if tkt, code := issue(readerToken, reader); code != 401 || tkt != "" {
		t.Fatal("revoked cookie minted ticket")
	}
	for i := 0; i < 8; i++ {
		ok, e := sender.SendOne(ctx, time.Now())
		must(e)
		if !ok {
			break
		}
	}
	revoked, e = store.Revoked(ctx, replacementCap)
	must(e)
	if !revoked {
		t.Fatal("actual webhook failed to propagate revoke")
	}
	// Local projection now denies before calling identity; no synthetic override.
	before = introspections.Load()
	_, e = f.enroll(r, target)
	reject(e)
	if introspections.Load() != before {
		t.Fatal("local revocation short circuit missing")
	}
	otherToken, _ := newSession(reader)
	other, _ := legitimate(otherToken, reader)
	_, e = f.enroll(req(other, reader), target)
	must(e)
	must(store.ChangeMember(ctx, owner, channel.ID, reader, false))
	_, e = f.inspect(req(other, reader), target)
	reject(e)
	must(store.ChangeMember(ctx, owner, channel.ID, reader, true))
	_, e = f.enroll(req(other, reader), target)
	reject(e)
	// Same-origin owner unaffected by reader revocation/rejoin.
	_, e = f.enroll(req(ownerTicket, owner), target)
	must(e)
	if bytes.Contains([]byte(p.SessionBinding), []byte(readerCap.SessionID)) {
		t.Fatal("raw session identity exposed")
	}
	if os.Getenv("PHARA_TEST_MESSAGE_LIVE_PROVIDER") == "1" {
		// Exercise actual attachment send and the reader's current authorized message.
		// An incomplete text-only snapshot is never a receipt for an attachment message.
		ownerTicket, ownerCap = legitimate(ownerToken, owner)
		var channelVersion int64
		must(store.DB.QueryRow(ctx, "SELECT version FROM messenger_channels WHERE id=$1::uuid", channel.ID).Scan(&channelVersion))
		admitted, e := store.attachmentAdmission(ctx, ownerCap, channel.ID, channelVersion)
		must(e)
		attached, e := store.sendMessageWithAttachments(ctx, ownerCap, ownerTicket, channel.ID, MessageInput{ClientMessageID: platform.RandomID(), SchemaVersion: 1, Body: json.RawMessage(fixtureBody)}, nil, identity, []attachmentUpload{{Filename: "fixture.txt", ContentType: "text/plain", Data: []byte("fixture")}}, func() bool { return true }, &admitted)
		must(e)
		actual, e := store.MessageByID(ctx, reader, channel.ID, attached.Message.ID)
		must(e)
		if len(actual.Attachments) != 1 || actual.PlainText != fixturePlain {
			t.Fatal("actual attachment fixture unavailable")
		}
		other, _ = legitimate(otherToken, reader)
		_, e = f.enroll(req(other, reader), messageFixtureTarget{"message", channel.ID, attached.Message.ID, attached.Message.Version})
		reject(e)
		if f.receipt != nil {
			t.Fatal("attachment message retained incomplete receipt")
		}
		t.Log("private-message-live-attachment: actual stored attachment + current reader ACL + incomplete projection denied")
		runMessageLiveProvider(t, idDB, ia, store, platform.Signer{KeyID: "cache-fixture", Key: private}, verifier, gateway, service, reader, otherToken, ownerCap, ownerTicket, identity)
	}
	t.Log("private-message-live-identity: actual cookie ticket + live identity introspection + independent PG stores + pre-webhook and propagated revocation + member interval PASS")
}
