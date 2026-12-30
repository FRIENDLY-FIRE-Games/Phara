package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/auth"
	"phara/internal/messenger"
	"phara/internal/platform"
)

type overviewIdentityCheck func(context.Context, string) (bool, error)

func (f overviewIdentityCheck) Check(ctx context.Context, ticket string) (bool, error) {
	return f(ctx, ticket)
}

func TestPlatformContracts(t *testing.T) {
	identityDSN, messengerDSN := os.Getenv("PHARA_TEST_TASKS_DATABASE_URL"), os.Getenv("PHARA_TEST_MESSENGER_DATABASE_URL")
	if identityDSN == "" || messengerDSN == "" {
		t.Skip("requires explicit disposable local platform and messenger databases")
	}
	budget := 2 * time.Minute
	if os.Getenv("PHARA_MESSENGER_LOAD") == "1" {
		budget = 7 * time.Minute
	}
	ctx, cancel := context.WithTimeout(t.Context(), budget)
	defer cancel()
	parse := func(dsn, name string) *pgxpool.Config {
		t.Helper()
		config, err := pgxpool.ParseConfig(dsn)
		if err != nil || config.ConnConfig.Host != "127.0.0.1" || config.ConnConfig.Database != name {
			t.Fatal("expected disposable loopback database " + name)
		}
		config.MaxConns = 4
		return config
	}
	identityConfig := parse(identityDSN, "phara_tasks_fixture")
	messengerConfig := parse(messengerDSN, "phara_messenger_fixture")
	connect := func(config *pgxpool.Config) *pgxpool.Pool {
		t.Helper()
		pool, err := pgxpool.NewWithConfig(ctx, config)
		if err != nil {
			t.Fatal(err)
		}
		if err = pool.Ping(ctx); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(pool.Close)
		return pool
	}
	clusterAdmin, messengerAdmin := connect(identityConfig), connect(messengerConfig)
	identityAdmin, cleanupIdentity := newMigrationFixtureDB(t, ctx, clusterAdmin, identityConfig, "platform_contracts")
	identityConfig = identityAdmin.Config()
	var platformRole string
	var platformCreated bool
	defer func() {
		cleanupIdentity()
		if platformCreated {
			final, stop := context.WithTimeout(context.Background(), 8*time.Second)
			defer stop()
			if _, err := clusterAdmin.Exec(final, "DROP ROLE "+platformRole); err != nil {
				t.Error("cleanup exact synthetic platform role", err)
			}
		}
	}()
	exec := func(db *pgxpool.Pool, sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("fixture operation failed (%s): %v", strings.Fields(sql)[0], err)
		}
	}
	if err := migrate(ctx, identityAdmin); err != nil {
		t.Fatal(err)
	}
	var scope string
	if err := identityAdmin.QueryRow(ctx, `SELECT server_scope::text FROM phara_platform_config`).Scan(&scope); err != nil {
		t.Fatal(err)
	}
	// Roles are unique to this test, created only in the explicitly named fixtures.
	suffix := strings.ReplaceAll(platform.RandomID(), "-", "")[:12]
	platformRole = "platform_test_" + suffix
	messengerRole := "messenger_test_" + suffix
	exec(clusterAdmin, "CREATE ROLE "+platformRole+" LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD 'fixture-password-not-for-production'")
	platformCreated = true
	exec(messengerAdmin, "CREATE ROLE "+messengerRole+" LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD 'fixture-password-not-for-production'")
	// Apply the same column grants as optional Compose provisioning.
	script, err := os.ReadFile("../../deploy/provision-platform.sh")
	if err != nil {
		t.Fatal(err)
	}
	grants := string(script)
	start, end := strings.Index(grants, "GRANT CONNECT ON DATABASE"), strings.LastIndex(grants, "\nCOMMIT;\nSQL")
	if start < 0 || end <= start {
		t.Fatal("missing platform role grants")
	}
	grants = grants[start:end]
	grants = strings.ReplaceAll(grants, "TO phara_platform;", "TO "+platformRole+";")
	grants = strings.ReplaceAll(grants, "'phara_platform'", "'"+platformRole+"'")
	exec(identityAdmin, "REVOKE CONNECT ON DATABASE phara FROM PUBLIC")
	exec(identityAdmin, grants)
	exec(messengerAdmin, "REVOKE CONNECT ON DATABASE phara_messenger_fixture FROM PUBLIC; GRANT CONNECT ON DATABASE phara_messenger_fixture TO "+messengerRole+"; GRANT USAGE,CREATE ON SCHEMA public TO "+messengerRole)
	roleConfig := func(admin *pgxpool.Config, role string) *pgxpool.Config {
		out := admin.Copy()
		out.ConnConfig.User = role
		out.ConnConfig.Password = "fixture-password-not-for-production"
		return out
	}
	identityRoleConfig, messengerRoleConfig := roleConfig(identityConfig, platformRole), roleConfig(messengerConfig, messengerRole)
	identityDB, messengerDB := connect(identityRoleConfig), connect(messengerRoleConfig)
	defer identityDB.Close()
	for _, sql := range []string{"SELECT password_hash FROM phara_accounts", "SELECT * FROM phara_tasks", "UPDATE phara_accounts SET is_first_admin=true", "CREATE TABLE forbidden_test(id int)"} {
		if _, err = identityDB.Exec(ctx, sql); err == nil {
			t.Fatalf("identity role has forbidden access: %s", sql)
		}
	}
	for _, config := range []*pgxpool.Config{roleConfig(identityConfig, messengerRole), roleConfig(messengerConfig, platformRole)} {
		pool, makeErr := pgxpool.NewWithConfig(ctx, config)
		if makeErr != nil {
			t.Fatal(makeErr)
		}
		if pool.Ping(ctx) == nil {
			pool.Close()
			t.Fatal("cross-service database connection accepted")
		}
		pool.Close()
	}
	store := messenger.Store{DB: messengerDB, Scope: scope}
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err = store.Migrate(ctx); err != nil {
		t.Fatal("migration retry", err)
	}
	if err = (messenger.Store{DB: messengerDB, Scope: platform.RandomID()}).Ready(ctx); err == nil {
		t.Fatal("wrong server scope database accepted")
	}
	var account int64
	if err = identityAdmin.QueryRow(ctx, `INSERT INTO phara_accounts(email,totp_secret,activated_at,is_first_admin) VALUES('platform-fixture@example.invalid',$1,clock_timestamp(),true) RETURNING id`, []byte{1}).Scan(&account); err != nil {
		t.Fatal(err)
	}
	sessionToken := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32))
	digest := sha256.Sum256([]byte(sessionToken))
	exec(identityAdmin, `INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES($1,$2,clock_timestamp()+interval '1 hour',true)`, digest[:], account)
	outbox := platform.Outbox{DB: identityDB}
	stats, err := outbox.Stats(ctx)
	if err != nil || stats.Pending != 0 {
		t.Fatalf("default must not capture: %+v %v", stats, err)
	}
	exec(identityDB, `UPDATE phara_platform_config SET capture_enabled=true WHERE singleton`)
	tx, err := identityAdmin.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE phara_account_profiles SET display_name='Rolled back' WHERE account_id=$1`, account); err != nil {
		t.Fatal(err)
	}
	_ = tx.Rollback(ctx)
	stats, err = outbox.Stats(ctx)
	if err != nil || stats.Pending != 0 {
		t.Fatal("rolled back identity mutation escaped outbox", err)
	}
	exec(identityAdmin, `UPDATE phara_account_profiles SET display_name='Fixture Roman' WHERE account_id=$1`, account)
	stats, err = outbox.Stats(ctx)
	if err != nil || stats.Pending != 1 {
		t.Fatal("committed identity write missing durable outbox", err)
	}

	var messengerDown, workspaceDown, loseAck atomic.Bool
	messengerMux := http.NewServeMux()
	messengerHTTP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if messengerDown.Load() {
			w.WriteHeader(503)
			return
		}
		if loseAck.Load() && r.URL.Path == "/internal/webhooks/v1/events" {
			committed := httptest.NewRecorder()
			messengerMux.ServeHTTP(committed, r)
			if committed.Code == http.StatusOK {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.WriteHeader(committed.Code)
			return
		}
		messengerMux.ServeHTTP(w, r)
	}))
	defer messengerHTTP.Close()
	workspaceHTTP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if workspaceDown.Load() {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(200)
	}))
	defer workspaceHTTP.Close()
	public, private, _ := ed25519.GenerateKey(nil)
	gateway, service, webhook := bytes.Repeat([]byte{1}, 32), bytes.Repeat([]byte{2}, 32), bytes.Repeat([]byte{3}, 32)
	keys := map[string]ed25519.PublicKey{"ticket-v1": public}
	reader, err := auth.NewPlatformReader(identityDB, "http://127.0.0.1:8080")
	if err != nil {
		t.Fatal(err)
	}
	facade, err := auth.NewPlatformFacade(reader, auth.PlatformConfig{Scope: scope, Signer: platform.Signer{KeyID: "ticket-v1", Key: private}, Keys: keys, GatewayKey: gateway, ServiceKey: service, WorkspaceOrigin: workspaceHTTP.URL, MessengerOrigin: messengerHTTP.URL})
	if err != nil {
		t.Fatal(err)
	}
	platformMux := http.NewServeMux()
	facade.Register(platformMux)
	platformHTTP := httptest.NewServer(platformMux)
	defer platformHTTP.Close()
	identity, err := messenger.NewRemoteIdentity(platformHTTP.URL, service)
	if err != nil {
		t.Fatal(err)
	}
	hookKey := platform.WebhookKey{ID: "hook-v1", Secret: webhook}
	messengerMux.Handle("/", (messenger.Server{Store: store, Identity: identity, ReceiptKey: messenger.ReceiptKey(service), PublicOrigin: "http://127.0.0.1:8080", Tickets: platform.Verifier{Scope: scope, Audience: "messenger", Keys: keys}, Webhooks: platform.WebhookVerifier{Scope: scope, Keys: map[string][]byte{hookKey.ID: webhook}}}).Handler())
	client := platform.InternalClient(3 * time.Second)
	request := func(method, path string, headers http.Header, body []byte) (int, http.Header, []byte) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header = headers
		reply, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer reply.Body.Close()
		payload, err := io.ReadAll(reply.Body)
		if err != nil {
			t.Fatal(err)
		}
		return reply.StatusCode, reply.Header, payload
	}
	cookie := make(http.Header)
	cookie.Set("Cookie", "phara_session="+sessionToken)
	cookie.Set("X-Phara-Gateway-Key", base64.StdEncoding.EncodeToString(gateway))
	if code, _, _ := request("GET", platformHTTP.URL+"/internal/platform/ticket", http.Header{"X-Phara-Account": []string{fmt.Sprint(account)}}, nil); code != 401 {
		t.Fatal("forged identity accepted")
	}
	wrong := cookie.Clone()
	wrong.Set("X-Phara-Account", "999")
	if code, _, _ := request("GET", platformHTTP.URL+"/internal/platform/ticket", wrong, nil); code != 401 {
		t.Fatal("cross-account ticket minted")
	}
	code, header, _ := request("GET", platformHTTP.URL+"/internal/platform/ticket", cookie, nil)
	if code != 204 || header.Get("X-Phara-Capability") == "" {
		t.Fatal("trusted facade did not issue ticket", code)
	}
	capability := header.Get("X-Phara-Capability")
	guest := make(http.Header)
	guest.Set("X-Phara-Capability", capability)
	if code, _, _ := request("GET", messengerHTTP.URL+"/api/messenger/session", http.Header{"X-Phara-Account": []string{fmt.Sprint(account)}}, nil); code != 401 {
		t.Fatal("messenger trusted identity header")
	}
	if code, _, body := request("GET", messengerHTTP.URL+"/api/messenger/session", guest, nil); code != 200 || !bytes.Contains(body, []byte(fmt.Sprintf(`"accountId":%d`, account))) || bytes.Contains(body, []byte(capability)) {
		t.Fatalf("session wrong: %d", code)
	}
	wrongGuest := guest.Clone()
	wrongGuest.Set("X-Phara-Account", "999")
	if code, _, _ := request("GET", messengerHTTP.URL+"/api/messenger/v1/session", wrongGuest, nil); code != 401 {
		t.Fatal("bound account mismatch accepted", code)
	}
	selectHeaders := cookie.Clone()
	selectHeaders.Set("Content-Type", "application/json")
	selectHeaders.Set("Origin", "http://127.0.0.1:8080")
	if code, h, body := request("POST", platformHTTP.URL+"/api/platform/v1/service-session", selectHeaders, []byte(`{"serviceId":"messenger"}`)); code != 200 || h.Get("X-Phara-Capability") != "" || !bytes.Contains(body, []byte(`"capabilityMode":"gateway"`)) {
		t.Fatal("browser-facing service selection emitted invalid grant", code)
	}
	selectHeaders.Set("Origin", "https://foreign.invalid")
	if code, _, _ := request("POST", platformHTTP.URL+"/api/platform/v1/service-session", selectHeaders, []byte(`{"serviceId":"messenger"}`)); code != 403 {
		t.Fatal("cross-origin service selection accepted", code)
	}
	internal := make(http.Header)
	internal.Set("Authorization", "Bearer "+base64.StdEncoding.EncodeToString(service))
	if code, _, body := request("GET", platformHTTP.URL+fmt.Sprintf("/internal/platform/snapshot/account/%d", account), internal, nil); code != 200 || !bytes.Contains(body, []byte("Fixture Roman")) || bytes.Contains(body, []byte("@example")) {
		t.Fatal("snapshot leaked private fields or failed")
	}
	workspaceDown.Store(true)
	if code, _, body := request("GET", platformHTTP.URL+"/api/platform/services", cookie, nil); code != 200 || !bytes.Contains(body, []byte(`"availability":"unavailable"`)) || !bytes.Contains(body, []byte(`"availability":"available"`)) {
		t.Fatal("registry ignored availability")
	}
	if code, _, _ := request("GET", messengerHTTP.URL+"/api/messenger/session", guest, nil); code != 200 {
		t.Fatal("workspace failure broke authenticated messenger")
	}
	sender, err := platform.NewSender(outbox, messengerHTTP.URL, scope, hookKey)
	if err != nil {
		t.Fatal(err)
	}
	claimed, ok, err := outbox.Claim(ctx)
	if err != nil || !ok {
		t.Fatal("event lease not acquired", err)
	}
	if _, ok, err = outbox.Claim(ctx); err != nil || ok {
		t.Fatal("same event claimed while lease live", err)
	}
	exec(identityAdmin, `UPDATE phara_platform_outbox SET lease_until=clock_timestamp()-interval '1 second' WHERE event_id=$1::uuid`, claimed.Event.EventID)
	messengerDown.Store(true)
	if ok, err := sender.SendOne(ctx, time.Now()); !ok || err != nil {
		t.Fatal("delivery outage was not recorded", err)
	}
	stats, err = outbox.Stats(ctx)
	if err != nil || stats.Pending != 1 {
		t.Fatal("event lost on outage", err)
	}
	exec(identityAdmin, `UPDATE phara_platform_outbox SET next_attempt_at=clock_timestamp()-interval '1 second' WHERE delivered_at IS NULL`)
	messengerDown.Store(false)
	loseAck.Store(true)
	if ok, err := sender.SendOne(ctx, time.Now()); !ok || err != nil {
		t.Fatal("delivery after outage failed", err)
	}
	var durableBeforeAck int
	if err = messengerDB.QueryRow(ctx, `SELECT count(*) FROM messenger_webhook_inbox`).Scan(&durableBeforeAck); err != nil || durableBeforeAck != 1 {
		t.Fatal("receiver failed durable commit before lost acknowledgement", err)
	}
	stats, err = outbox.Stats(ctx)
	if err != nil || stats.Pending != 1 {
		t.Fatal("lost response incorrectly acknowledged", err)
	}
	exec(identityAdmin, `UPDATE phara_platform_outbox SET next_attempt_at=clock_timestamp()-interval '1 second' WHERE delivered_at IS NULL`)
	loseAck.Store(false)
	if ok, err := sender.SendOne(ctx, time.Now()); !ok || err != nil {
		t.Fatal("idempotent retry after lost acknowledgement failed", err)
	}
	stats, err = outbox.Stats(ctx)
	if err != nil || stats.Delivered != 1 || stats.Pending != 0 {
		t.Fatal("event not committed before delivery ack", err)
	}
	var pendingSnapshot bool
	aggregate := fmt.Sprintf("account:%d", account)
	if err = messengerDB.QueryRow(ctx, `SELECT needs_snapshot FROM messenger_identity_projection WHERE aggregate_id=$1`, aggregate).Scan(&pendingSnapshot); err != nil || !pendingSnapshot {
		t.Fatal("version gap did not persist snapshot work", err)
	}
	if processed, err := store.ReconcileOne(ctx, identity); !processed || err != nil {
		t.Fatal("snapshot reconciliation failed", err)
	}
	if err = messengerDB.QueryRow(ctx, `SELECT needs_snapshot FROM messenger_identity_projection WHERE aggregate_id=$1`, aggregate).Scan(&pendingSnapshot); err != nil || pendingSnapshot {
		t.Fatal("authoritative snapshot did not close gap", err)
	}
	var inbox int
	if err = messengerDB.QueryRow(ctx, `SELECT count(*) FROM messenger_webhook_inbox`).Scan(&inbox); err != nil || inbox != 1 {
		t.Fatal("inbox durable count", err)
	}

	event := platform.Event{EventID: platform.RandomID(), Version: 1, Source: "identity", Audience: "messenger", ServerScope: scope, Type: "identity.profile.updated", AggregateID: "account:999", AggregateVersion: 9, OccurredAt: time.Now().UTC(), Payload: json.RawMessage(`{"accountId":999}`)}
	signed := func(e platform.Event) (http.Header, []byte) {
		body, _ := json.Marshal(e)
		h, err := hookKey.Sign(body, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return h, body
	}
	h, body := signed(event)
	if code, _, _ := request("POST", messengerHTTP.URL+"/internal/webhooks/v1/events", h, body); code != 200 {
		t.Fatal("new event rejected", code)
	}
	if code, _, result := request("POST", messengerHTTP.URL+"/internal/webhooks/v1/events", h, body); code != 200 || !bytes.Contains(result, []byte(`"duplicate":true`)) {
		t.Fatal("exact replay not idempotent", code)
	}
	// Valid signature but the same replay nonce is reused for different content.
	stale := event
	stale.EventID = platform.RandomID()
	stale.AggregateVersion = 8
	oldH, oldBody := signed(stale)
	nonce, timestamp := h.Get(platform.HeaderNonce), oldH.Get(platform.HeaderTime)
	oldH.Set(platform.HeaderNonce, nonce)
	mac := hmac.New(sha256.New, webhook)
	fmt.Fprintf(mac, "phara-webhook-v1\n%s\n%s\n%s\n", hookKey.ID, timestamp, nonce)
	mac.Write(oldBody)
	oldH.Set(platform.HeaderSignature, hex.EncodeToString(mac.Sum(nil)))
	if code, _, _ := request("POST", messengerHTTP.URL+"/internal/webhooks/v1/events", oldH, oldBody); code != 409 {
		t.Fatal("nonce replay on distinct event accepted", code)
	}
	oldH, oldBody = signed(stale)
	if code, _, result := request("POST", messengerHTTP.URL+"/internal/webhooks/v1/events", oldH, oldBody); code != 200 || !bytes.Contains(result, []byte(`"applied":false`)) {
		t.Fatal("out-of-order event overwrote aggregate", code)
	}
	var revision int64
	if err = messengerDB.QueryRow(ctx, `SELECT aggregate_version FROM messenger_identity_projection WHERE aggregate_id='account:999'`).Scan(&revision); err != nil || revision != 9 {
		t.Fatal("projection stale", revision, err)
	}

	// Dead-letter is recoverable with the original event ID and a fresh signature.
	exec(identityAdmin, `UPDATE phara_account_profiles SET display_name='Fixture renamed' WHERE account_id=$1`, account)
	wrongSender, err := platform.NewSender(outbox, messengerHTTP.URL, scope, platform.WebhookKey{ID: "wrong", Secret: webhook})
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := wrongSender.SendOne(ctx, time.Now()); !ok || err != nil {
		t.Fatal("dead-letter attempt failed", err)
	}
	var deadID string
	if err = identityDB.QueryRow(ctx, `SELECT event_id::text FROM phara_platform_outbox WHERE dead_at IS NOT NULL`).Scan(&deadID); err != nil {
		t.Fatal("failed delivery not in DLQ", err)
	}
	if ok, err := outbox.Replay(ctx, deadID); !ok || err != nil {
		t.Fatal("manual replay failed", err)
	}
	if ok, err := sender.SendOne(ctx, time.Now()); !ok || err != nil {
		t.Fatal("replay delivery failed", err)
	}
	if err = messengerDB.QueryRow(ctx, `SELECT count(*) FROM messenger_webhook_inbox WHERE event_id=$1::uuid`, deadID).Scan(&inbox); err != nil || inbox != 1 {
		t.Fatal("replay changed event ID", err)
	}
	exec(identityAdmin, `DELETE FROM phara_web_sessions WHERE token_hash=$1`, digest[:])
	if code, _, _ := request("GET", messengerHTTP.URL+"/api/messenger/session", guest, nil); code != 401 {
		t.Fatal("revoked session still authorized before webhook", code)
	}
	if ok, err := sender.SendOne(ctx, time.Now()); !ok || err != nil {
		t.Fatal("session revoke event missing", err)
	}
	secondToken := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{10}, 32))
	secondHash := sha256.Sum256([]byte(secondToken))
	exec(identityAdmin, `INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES($1,$2,clock_timestamp()+interval '1 hour',true)`, secondHash[:], account)
	otherCookie := cookie.Clone()
	otherCookie.Set("Cookie", "phara_session="+secondToken)
	code, secondHeader, _ := request("GET", platformHTTP.URL+"/internal/platform/ticket", otherCookie, nil)
	if code != 204 {
		t.Fatal("second valid ticket not issued", code)
	}
	fresh := make(http.Header)
	fresh.Set("X-Phara-Capability", secondHeader.Get("X-Phara-Capability"))
	if code, _, _ := request("GET", messengerHTTP.URL+"/api/messenger/session", fresh, nil); code != 200 {
		t.Fatal("second valid session unavailable", code)
	}

	t.Run("messenger-admin-overview", func(t *testing.T) {
		const path = "/api/messenger/v1/admin/overview"
		bound := fresh.Clone()
		bound.Set("X-Phara-Account", fmt.Sprint(account))
		bad := bound.Clone()
		bad.Set("X-Phara-Account", "999")
		foreignTicket, err := (platform.Signer{KeyID: "ticket-v1", Key: private}).Issue(platform.Capability{Subject: account, SessionID: platform.RandomID(), SessionEpoch: 1, Permissions: []string{"messenger:access", "platform:admin"}}, time.Now(), platform.RandomID(), time.Now().Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		foreign := bound.Clone()
		foreign.Set("X-Phara-Capability", foreignTicket)
		duplicate := bound.Clone()
		duplicate.Add("X-Phara-Account", fmt.Sprint(account))
		for _, h := range []http.Header{fresh, bad, foreign, duplicate, {}} {
			if code, _, _ := request("GET", messengerHTTP.URL+path, h, nil); code != 401 {
				t.Fatal("invalid actor binding accepted", code)
			}
		}
		if code, _, _ := request("GET", messengerHTTP.URL+path+"?channel=private", bound, nil); code != 400 {
			t.Fatal("arbitrary aggregate query accepted", code)
		}
		// Separate synthetic MFA-less session cannot use the admin aggregate.
		weakToken := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{22}, 32))
		weakHash := sha256.Sum256([]byte(weakToken))
		exec(identityAdmin, `INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES($1,$2,clock_timestamp()+interval '1 hour',false)`, weakHash[:], account)
		weakCookie := cookie.Clone()
		weakCookie.Set("Cookie", "phara_session="+weakToken)
		weakCode, weakHeader, _ := request("GET", platformHTTP.URL+"/internal/platform/ticket", weakCookie, nil)
		if weakCode != 204 {
			t.Fatal("MFA-less non-admin ticket unavailable", weakCode)
		}
		weak := bound.Clone()
		weak.Set("X-Phara-Capability", weakHeader.Get("X-Phara-Capability"))
		if code, _, _ := request("GET", messengerHTTP.URL+path, weak, nil); code != 403 {
			t.Fatal("MFA-less aggregate accepted", code)
		}

		privateID, archivedID := platform.RandomID(), platform.RandomID()
		exec(messengerDB, `INSERT INTO messenger_channels(id,kind,visibility,name,creator_id,archived_at) VALUES($1,'text','private','aggregate-private-marker',$3,NULL),($2,'text','public','aggregate-archived-marker',$3,clock_timestamp())`, privateID, archivedID, account)
		defer exec(messengerDB, `DELETE FROM messenger_channels WHERE id IN ($1,$2)`, privateID, archivedID)
		defer exec(messengerDB, `DELETE FROM messenger_messages WHERE channel_id=$1`, privateID)
		for i, days := range []int{1, 15, 60, 100, 1} {
			exec(messengerDB, `INSERT INTO messenger_messages(channel_id,message_seq,author_id,client_message_id,created_at,schema_version,body_json,plain_text,request_hash)
                VALUES($1,$2,$3,$4,clock_timestamp()-make_interval(days=>$5),1,'{"type":"doc"}','aggregate-private-message-marker',$6)`, privateID, i+1, account, platform.RandomID(), days, bytes.Repeat([]byte{1}, 32))
		}
		exec(messengerDB, `UPDATE messenger_messages SET deleted_at=clock_timestamp(),deleted_by=$2 WHERE channel_id=$1 AND message_seq=5`, privateID, account)
		code, headers, body := request("GET", messengerHTTP.URL+path, bound, nil)
		if code != 200 || headers.Get("Cache-Control") != "no-store" {
			t.Fatal("aggregate unavailable", code)
		}
		var actual map[string]any
		if json.Unmarshal(body, &actual) != nil || len(actual) != 4 || strings.Contains(string(body), "aggregate-private") || strings.Contains(string(body), privateID) {
			t.Fatal("aggregate disclosed private fields")
		}
		channels, _ := actual["activeChannels"].(map[string]any)
		messages, _ := actual["retainedMessages"].(map[string]any)
		if len(channels) != 2 || channels["state"] != "exact" || channels["value"] != float64(1) || len(messages) != 5 || messages["state"] != "exact" || messages["total"] != float64(4) || messages["days7"] != float64(1) || messages["days30"] != float64(2) || messages["days90"] != float64(3) {
			t.Fatalf("incorrect aggregate counts: %s", body)
		}

		// Table lock demonstrates that the actual bounded query fails closed
		// rather than blocking indefinitely or reporting zero.
		fixtureServer := func(inter messenger.Introspector) http.Handler {
			return (messenger.Server{Store: store, Identity: inter, Tickets: platform.Verifier{Scope: scope, Audience: "messenger", Keys: keys}}).Handler()
		}
		check := func(handler http.Handler, h http.Header) (int, string) {
			req := httptest.NewRequest("GET", path, nil).WithContext(ctx)
			req.Header = h.Clone()
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			return w.Code, w.Body.String()
		}
		lock, err := messengerDB.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = lock.Exec(ctx, "LOCK TABLE messenger_messages IN ACCESS EXCLUSIVE MODE"); err != nil {
			_ = lock.Rollback(ctx)
			t.Fatal(err)
		}
		code, raw := check(fixtureServer(identity), bound)
		_ = lock.Rollback(ctx)
		if code != 503 || strings.Contains(raw, "retainedMessages") {
			t.Fatal("locked overview leaked partial snapshot", code)
		}

		// Promote only the temporary test session, then revoke its MFA after
		// the first real identity check and before the final real check.
		exec(identityAdmin, `UPDATE phara_web_sessions SET mfa_verified=true WHERE token_hash=$1`, weakHash[:])
		code, newTicket, _ := request("GET", platformHTTP.URL+"/internal/platform/ticket", weakCookie, nil)
		if code != 204 {
			t.Fatal("synthetic admin ticket missing", code)
		}
		revoked := weak.Clone()
		revoked.Set("X-Phara-Capability", newTicket.Get("X-Phara-Capability"))
		checks := 0
		inter := overviewIdentityCheck(func(c context.Context, ticket string) (bool, error) {
			checks++
			if checks == 2 {
				exec(identityAdmin, `UPDATE phara_web_sessions SET mfa_verified=false WHERE token_hash=$1`, weakHash[:])
			}
			return identity.Check(c, ticket)
		})
		if code, raw := check(fixtureServer(inter), revoked); code != 401 || checks != 2 || strings.Contains(raw, "retainedMessages") {
			t.Fatal("mid-read MFA revocation did not invalidate aggregate", code, checks)
		}
		// Fresh admission after committed revocation, with the original signed ticket.
		oldBound := guest.Clone()
		oldBound.Set("X-Phara-Account", fmt.Sprint(account))
		if code, _, _ := request("GET", messengerHTTP.URL+path, oldBound, nil); code != 401 {
			t.Fatal("old revoked ticket accepted", code)
		}
	})
	t.Run("messenger-channel-membership-navigation", func(t *testing.T) {
		testMessengerChannels(t, ctx, identityAdmin, messengerDB, store, platformHTTP.URL, messengerHTTP.URL, gateway, account, fresh, request)
	})
	restartServer := httptest.NewServer((messenger.Server{Store: store, Identity: identity, ReceiptKey: messenger.ReceiptKey(service), PublicOrigin: "http://127.0.0.1:8080", Tickets: platform.Verifier{Scope: scope, Audience: "messenger", Keys: keys}, Webhooks: platform.WebhookVerifier{Scope: scope, Keys: map[string][]byte{hookKey.ID: webhook}}}).Handler())
	defer restartServer.Close()
	t.Run("messenger-durable-messages-websocket", func(t *testing.T) {
		testMessengerMessages(t, ctx, identityAdmin, messengerDB, scope, platformHTTP.URL, messengerHTTP.URL, restartServer.URL, gateway, request)
	})
	t.Run("messenger-recipient-receipts-reactions-search", func(t *testing.T) {
		testMessengerReceipts(t, ctx, identityAdmin, messengerDB, platformHTTP.URL, messengerHTTP.URL, restartServer.URL, gateway, account, fresh, request)

	})

	t.Run("messenger-message-actions", func(t *testing.T) {
		testMessengerActions(t, ctx, identityAdmin, messengerDB, platformHTTP.URL, messengerHTTP.URL, gateway, account, fresh, request)

	})

	if os.Getenv("PHARA_MESSENGER_LOAD") == "1" {
		t.Run("messenger-synthetic-text-load", func(t *testing.T) {
			testMessengerTextLoad(t, ctx, identityAdmin, messengerDB, platformHTTP.URL, messengerHTTP.URL, restartServer.URL, gateway)
		})
	}
	platformHTTP.Close()
	if code, _, _ := request("GET", messengerHTTP.URL+"/api/messenger/session", guest, nil); code != 401 {
		t.Fatal("local revoke did not fail closed during identity outage", code)
	}
	if code, _, _ := request("GET", messengerHTTP.URL+"/api/messenger/session", fresh, nil); code != 503 {
		t.Fatal("identity outage did not fail closed", code)
	}
}
