package messenger

// Isolated hosted recovery fixture. Synthetic echo tables are deliberately
// outside the production contracts. No production restore or receipt route.
import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/auth"
	"phara/internal/platform"
)

func TestCacheRecoveryPGSessionFixture(t *testing.T) {
	if os.Getenv("PHARA_TEST_CACHE_RECOVERY_PG") != "1" {
		t.Skip("requires separately guarded hosted recovery fixture")
	}
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || os.Getenv("RUNNER_OS") != "Linux" {
		t.Fatal("hosted Linux fixture required")
	}
	phase, cluster := os.Getenv("PHARA_TEST_CACHE_RECOVERY_PHASE"), os.Getenv("PHARA_TEST_RESTORATION_AUTHORITY_CLUSTER")
	if !regexp.MustCompile("^phara-cache-proof-[0-9a-f]{24}$").MatchString(cluster) || (phase != "seed" && phase != "revoke") {
		t.Fatal("exact fixture phase/cluster required")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal("recovery fixture operation refused (redacted)")
		}
	}
	identityName, messageName := "phara_cache_recovery_identity_fixture", "phara_cache_recovery_messenger_fixture"
	if phase == "revoke" {
		identityName, messageName = "phara_cache_recovery_identity_restored", "phara_cache_recovery_messenger_restored"
	}
	connect := func(name, env string) *pgxpool.Pool {
		t.Helper()
		cfg, e := pgxpool.ParseConfig(os.Getenv(env))
		if e != nil || cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.Port != 55439 || cfg.ConnConfig.Database != name ||
			cfg.ConnConfig.User != "phara_fixture" || cfg.ConnConfig.TLSConfig != nil || len(cfg.ConnConfig.Fallbacks) != 0 {
			t.Fatal("fixture DB config refused")
		}
		cfg.MaxConns = 3
		pool, e := pgxpool.NewWithConfig(ctx, cfg)
		must(e)
		t.Cleanup(pool.Close)
		var exact bool
		must(pool.QueryRow(ctx, `SELECT current_database()=$1 AND inet_server_addr()=inet '127.0.0.1' AND inet_client_addr()=inet '127.0.0.1' AND inet_server_port()=55439 AND current_setting('cluster_name')=$2 AND current_setting('listen_addresses')='127.0.0.1'`, name, cluster).Scan(&exact))
		if !exact {
			t.Fatal("actual fixture DB identity refused")
		}
		return pool
	}
	idDB := connect(identityName, "PHARA_TEST_CACHE_RECOVERY_IDENTITY_URL")
	msDB := connect(messageName, "PHARA_TEST_CACHE_RECOVERY_MESSENGER_URL")
	var scope string
	var version, accounts, sessions int
	must(idDB.QueryRow(ctx, `SELECT server_scope::text,(SELECT max(version) FROM phara_schema_migrations),(SELECT count(*) FROM phara_accounts),(SELECT count(*) FROM phara_web_sessions) FROM phara_platform_config WHERE singleton`).Scan(&scope, &version, &accounts, &sessions))
	if version != 67 || phase == "seed" && (accounts != 0 || sessions != 0) || phase == "revoke" && (accounts != 1 || sessions != 1) {
		t.Fatal("fixture identity schema/account admission refused")
	}
	store := Store{DB: msDB, Scope: scope}
	if phase == "seed" {
		var empty bool
		must(msDB.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM pg_tables WHERE schemaname='public')`).Scan(&empty))
		if !empty {
			t.Fatal("fresh messenger fixture required")
		}
		must(store.Migrate(ctx))
	} else {
		var exact bool
		must(msDB.QueryRow(ctx, `SELECT server_scope::text=$1 AND (SELECT max(version) FROM messenger_schema_migrations)=9 FROM messenger_platform_config WHERE singleton`, scope).Scan(&exact))
		if !exact {
			t.Fatal("restored messenger fixture schema/scope refused")
		}
	}
	const email = "cache-recovery-fixture@example.invalid"
	var account int64
	if phase == "seed" {
		must(idDB.QueryRow(ctx, `INSERT INTO phara_accounts(email,totp_secret,activated_at,is_first_admin) VALUES($1,$2,clock_timestamp(),false) RETURNING id`, email, []byte{1}).Scan(&account))
		_, e := idDB.Exec(ctx, `UPDATE phara_platform_config SET capture_enabled=true WHERE singleton`)
		must(e)
	} else {
		must(idDB.QueryRow(ctx, `SELECT id FROM phara_accounts WHERE email=$1 AND activated_at IS NOT NULL AND NOT is_first_admin`, email).Scan(&account))
	}
	// Unique synthetic token reproducible only across these fixture phases;
	// never output a token, signature, key, account id or database contents.
	syntheticToken := func(label string) string {
		h := sha256.Sum256([]byte(cluster + "\x00" + label))
		return base64.RawURLEncoding.EncodeToString(h[:])
	}
	seedSession := func(token string) {
		h := sha256.Sum256([]byte(token))
		_, e := idDB.Exec(ctx, `INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES($1,$2,clock_timestamp()+interval '1 hour',true)`, h[:], account)
		must(e)
	}
	oldToken := syntheticToken("before-restore")
	if phase == "seed" {
		seedSession(oldToken)
	}
	public, private, e := ed25519.GenerateKey(rand.Reader)
	must(e)
	defer clear(private)
	newKey := func() []byte {
		key := make([]byte, 32)
		_, e := rand.Read(key)
		must(e)
		return key
	}
	gateway, service, webhook := newKey(), newKey(), newKey()
	defer clear(gateway)
	defer clear(service)
	defer clear(webhook)
	keys := map[string]ed25519.PublicKey{"recovery-fixture": public}
	const origin = "https://cache-recovery-fixture.invalid"
	reader, e := auth.NewPlatformReader(idDB, origin)
	must(e)
	msMux := http.NewServeMux()
	msHTTP := httptest.NewServer(msMux)
	defer msHTTP.Close()
	facade, e := auth.NewPlatformFacade(reader, auth.PlatformConfig{Scope: scope, Signer: platform.Signer{KeyID: "recovery-fixture", Key: private}, Keys: keys, GatewayKey: gateway, ServiceKey: service, WorkspaceOrigin: msHTTP.URL, MessengerOrigin: msHTTP.URL})
	must(e)
	authMux := http.NewServeMux()
	facade.Register(authMux)
	authHTTP := httptest.NewServer(authMux)
	defer authHTTP.Close()
	identity, e := NewRemoteIdentity(authHTTP.URL, service)
	must(e)
	verifier := platform.Verifier{Scope: scope, Audience: "messenger", Keys: keys}
	hook := platform.WebhookKey{ID: "recovery-fixture", Secret: webhook}
	server := Server{Store: store, Identity: identity, PublicOrigin: origin, Tickets: verifier, Webhooks: platform.WebhookVerifier{Scope: scope, Keys: map[string][]byte{hook.ID: webhook}}}
	msMux.Handle("/", server.Handler())
	sender, e := platform.NewSender(platform.Outbox{DB: idDB}, msHTTP.URL, scope, hook)
	must(e)
	client := platform.InternalClient(3 * time.Second)
	issue := func(token string) (string, int) {
		t.Helper()
		req, e := http.NewRequestWithContext(ctx, http.MethodGet, authHTTP.URL+"/internal/platform/ticket", nil)
		must(e)
		req.AddCookie(&http.Cookie{Name: "__Host-phara_session", Value: token})
		req.Header.Set("X-Phara-Gateway-Key", base64.StdEncoding.EncodeToString(gateway))
		req.Header.Set("X-Phara-Account", strconv.FormatInt(account, 10))
		res, e := client.Do(req)
		must(e)
		defer res.Body.Close()
		return res.Header.Get("X-Phara-Capability"), res.StatusCode
	}
	oldTicket, status := issue(oldToken)
	if status != 204 || oldTicket == "" {
		t.Fatal("expected actual synthetic pre-recovery session")
	}
	oldCap, e := verifier.Verify(oldTicket, time.Now())
	must(e)
	wasValid, e := identity.Check(ctx, oldTicket)
	must(e)
	revoked, e := store.Revoked(ctx, oldCap)
	must(e)
	if !wasValid || revoked || oldCap.Subject != account {
		t.Fatal("actual synthetic session baseline refused")
	}
	if phase == "seed" {
		t.Log("cache-recovery-pg-session: actual migrated identity + messenger + old cookie/ticket admitted")
		return
	}
	// The restored snapshot really resurrected the old cookie/session. Before
	// any synthetic activation, invalidate it and deliver actual revocation.
	result, e := idDB.Exec(ctx, `DELETE FROM phara_web_sessions WHERE account_id=$1`, account)
	must(e)
	if result.RowsAffected() != 1 {
		t.Fatal("exact restored session invalidation refused")
	}
	if ticket, code := issue(oldToken); code != 401 || ticket != "" {
		t.Fatal("old cookie accepted after recovered-session invalidation")
	}
	wasValid, e = identity.Check(ctx, oldTicket)
	must(e)
	if wasValid {
		t.Fatal("old signed capability introspection accepted")
	}
	for i := 0; i < 32; i++ {
		ok, e := sender.SendOne(ctx, time.Now())
		must(e)
		if !ok {
			break
		}
	}
	revoked, e = store.Revoked(ctx, oldCap)
	must(e)
	if !revoked {
		t.Fatal("restored messenger did not receive actual revocation")
	}
	freshToken := syntheticToken("after-restore")
	seedSession(freshToken)
	freshTicket, status := issue(freshToken)
	if status != 204 || freshTicket == "" {
		t.Fatal("fresh synthetic login refused")
	}
	freshCap, e := verifier.Verify(freshTicket, time.Now())
	must(e)
	wasValid, e = identity.Check(ctx, freshTicket)
	must(e)
	revoked, e = store.Revoked(ctx, freshCap)
	must(e)
	if !wasValid || revoked || freshCap.SessionID == oldCap.SessionID {
		t.Fatal("fresh actual session does not replace old binding")
	}
	t.Log("cache-recovery-pg-session: restored old cookie/ticket observed; old session revoked by actual introspection + Messenger outbox; fresh session accepted")
}
