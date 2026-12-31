//go:build channelpreferencesreview

package messenger

// Review-only loopback browser server. Actual Auth Service, PlatformFacade,
// signed Caddy gateway capability, Messenger handler, PG store; no mocked API.
import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/auth"
	"phara/internal/platform"
)

func TestChannelFavoriteReviewBrowserServer(t *testing.T) {
	if os.Getenv("PHARA_CHANNEL_FAVORITE_BROWSER_FIXTURE") != "1" {
		t.Skip("requires explicit disposable favorite browser fixture")
	}
	routes, err := os.ReadFile("/proc/net/route")
	if err != nil || len(strings.Split(strings.TrimSpace(string(routes)), "\n")) != 1 {
		t.Fatal("requires isolated network-none loopback namespace")
	}
	const origin = "http://127.0.0.1:19081"
	ctx, cancel := context.WithTimeout(t.Context(), 180*time.Second)
	defer cancel()
	parse := func(env, database string) *pgxpool.Config {
		t.Helper()
		dsn := os.Getenv(env)
		cfg, e := pgxpool.ParseConfig(dsn)
		if dsn == "" || e != nil || cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.Database != database {
			t.Fatal("expected disposable loopback database", database)
		}
		cfg.MaxConns = 4
		return cfg
	}
	connect := func(cfg *pgxpool.Config) *pgxpool.Pool {
		t.Helper()
		db, e := pgxpool.NewWithConfig(ctx, cfg)
		if e != nil {
			t.Fatal(e)
		}
		if e = db.Ping(ctx); e != nil {
			db.Close()
			t.Fatal(e)
		}
		t.Cleanup(db.Close)
		return db
	}
	identityCfg, messengerCfg := parse("PHARA_TEST_PLATFORM_DATABASE_URL", "phara_platform_fixture"), parse("PHARA_TEST_MESSENGER_DATABASE_URL", "phara_messenger_fixture")
	identityDB, messengerAdmin := connect(identityCfg), connect(messengerCfg)
	exec := func(db *pgxpool.Pool, sql string, args ...any) {
		t.Helper()
		if _, e := db.Exec(ctx, sql, args...); e != nil {
			t.Fatal("fixture SQL", strings.Fields(sql)[0], e)
		}
	}
	var scope string
	var workspaceVersion int
	if err = identityDB.QueryRow(ctx, `SELECT server_scope::text,(SELECT max(version) FROM phara_schema_migrations) FROM phara_platform_config WHERE singleton`).Scan(&scope, &workspaceVersion); err != nil || workspaceVersion != 68 || !platform.ValidID(scope) {
		t.Fatal("real current workspace migration required", err, workspaceVersion)
	}
	// Reuse existing exact platform role grants, not an unrestricted fake identity reader.
	suffix := strings.ReplaceAll(platform.RandomID(), "-", "")[:12]
	platformRole := "favorite_platform_" + suffix
	messengerRole := "favorite_messenger_" + suffix
	schema := "favorite_review_" + suffix
	const rolePassword = "synthetic-role-password-not-production"
	exec(identityDB, "CREATE ROLE "+platformRole+" LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD '"+rolePassword+"'")
	exec(messengerAdmin, "CREATE ROLE "+messengerRole+" LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD '"+rolePassword+"'")
	grantsRaw, e := os.ReadFile("../../deploy/provision-platform.sh")
	if e != nil {
		t.Fatal(e)
	}
	grants := string(grantsRaw)
	start, end := strings.Index(grants, "GRANT CONNECT ON DATABASE"), strings.LastIndex(grants, "\nSQL")
	if start < 0 || end <= start {
		t.Fatal("platform grants shape")
	}
	grants = grants[start:end]
	grants = strings.ReplaceAll(grants, "DATABASE phara TO", "DATABASE phara_platform_fixture TO")
	grants = strings.ReplaceAll(grants, "TO phara_platform;", "TO "+platformRole+";")
	grants = strings.ReplaceAll(grants, "'phara_platform'", "'"+platformRole+"'")
	exec(identityDB, "REVOKE CONNECT ON DATABASE phara_platform_fixture FROM PUBLIC")
	exec(identityDB, grants)
	exec(messengerAdmin, "REVOKE CONNECT ON DATABASE phara_messenger_fixture FROM PUBLIC; GRANT CONNECT ON DATABASE phara_messenger_fixture TO "+messengerRole+"; CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()+" AUTHORIZATION "+messengerRole)
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if _, e := messengerAdmin.Exec(cleanup, "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE"); e != nil {
			t.Error("review schema cleanup", e)
		}
	})
	roleCfg := func(base *pgxpool.Config, role string) *pgxpool.Config {
		cfg := base.Copy()
		cfg.ConnConfig.User = role
		cfg.ConnConfig.Password = rolePassword
		return cfg
	}
	platformDB := connect(roleCfg(identityCfg, platformRole))
	local := roleCfg(messengerCfg, messengerRole)
	local.ConnConfig.RuntimeParams["search_path"] = schema
	messengerDB := connect(local)
	if _, e = platformDB.Exec(ctx, "SELECT password_hash FROM phara_accounts"); e == nil {
		t.Fatal("platform role read credential column")
	}
	var actualSchema string
	if e = messengerDB.QueryRow(ctx, `SELECT current_schema()`).Scan(&actualSchema); e != nil || actualSchema != schema {
		t.Fatal("wrong isolated schema", e)
	}
	store := Store{DB: messengerDB, Scope: scope}
	if e = store.Migrate(ctx); e != nil {
		t.Fatal(e)
	}
	exec(messengerDB, channelPreferenceReviewDDL)
	type actor struct {
		AccountID int64  `json:"accountId"`
		Token     string `json:"token"`
	}
	seedActor := func(label string) actor {
		t.Helper()
		var id int64
		if e := identityDB.QueryRow(ctx, `INSERT INTO phara_accounts(email,totp_secret,activated_at) VALUES($1,$2,clock_timestamp()) RETURNING id`, label+"@example.invalid", []byte{1}).Scan(&id); e != nil {
			t.Fatal(e)
		}
		exec(identityDB, `UPDATE phara_account_profiles SET display_name=$2 WHERE account_id=$1`, id, label)
		var random [32]byte
		if _, e := rand.Read(random[:]); e != nil {
			t.Fatal(e)
		}
		token := base64.RawURLEncoding.EncodeToString(random[:])
		digest := sha256.Sum256([]byte(token))
		exec(identityDB, `INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES($1,$2,clock_timestamp()+interval '1 hour',false)`, digest[:], id)
		return actor{id, token}
	}
	owner, peer, outsider := seedActor("Favorite Owner"), seedActor("Favorite Peer"), seedActor("Favorite Outsider")
	room, e := store.CreateChannel(ctx, owner.AccountID, channelInput{Kind: "text", Visibility: "private", Name: "Synthetic favorite browser room"})
	if e != nil {
		t.Fatal(e)
	}
	if e = store.ChangeMember(ctx, owner.AccountID, room.ID, peer.AccountID, true); e != nil {
		t.Fatal(e)
	}
	public, private, e := ed25519.GenerateKey(nil)
	if e != nil {
		t.Fatal(e)
	}
	gatewayKey, serviceKey := bytes.Repeat([]byte{1}, 32), bytes.Repeat([]byte{2}, 32)
	keys := map[string]ed25519.PublicKey{"favorite-browser-fixture": public}
	reader, e := auth.NewPlatformReader(platformDB, origin)
	if e != nil {
		t.Fatal(e)
	}
	facade, e := auth.NewPlatformFacade(reader, auth.PlatformConfig{Scope: scope, Signer: platform.Signer{KeyID: "favorite-browser-fixture", Key: private}, Keys: keys, GatewayKey: gatewayKey, ServiceKey: serviceKey, WorkspaceOrigin: "http://127.0.0.1:19084", MessengerOrigin: "http://127.0.0.1:19083"})
	if e != nil {
		t.Fatal(e)
	}
	platformMux := http.NewServeMux()
	facade.Register(platformMux)
	identity, e := NewRemoteIdentity("http://127.0.0.1:19082", serviceKey)
	if e != nil {
		t.Fatal(e)
	}
	hub := NewMessageHub()
	go hub.Run(ctx, messengerDB)
	server := Server{Store: store, Identity: identity, Hub: hub, ReceiptKey: ReceiptKey(serviceKey), PublicOrigin: origin, Tickets: platform.Verifier{Scope: scope, Audience: "messenger", Keys: keys}}
	normal := server.Handler()
	favoriteKey := channelPreferenceReviewKey(serviceKey)
	reviewMux := http.NewServeMux()
	const pattern = "/api/messenger/v1/channels/{id}/personal-preferences"
	reviewMux.HandleFunc("GET "+pattern, server.channelFavoriteReviewHTTP(favoriteKey, true))
	reviewMux.HandleFunc("PUT "+pattern, server.channelFavoriteReviewHTTP(favoriteKey, true))
	var enabled atomic.Bool
	var gateMu sync.Mutex
	var release chan struct{}
	var armed, held bool
	copyResponse := func(w http.ResponseWriter, rec *httptest.ResponseRecorder) {
		for k, vs := range rec.Header() {
			for _, v := range vs {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(rec.Code)
		_, _ = w.Write(rec.Body.Bytes())
	}
	messengerHTTP := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !enabled.Load() {
			normal.ServeHTTP(w, r)
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/api/messenger/v1/session" {
			rec := httptest.NewRecorder()
			normal.ServeHTTP(rec, r)
			if rec.Code != http.StatusOK {
				copyResponse(w, rec)
				return
			}
			var out struct {
				AccountID    int64    `json:"accountId"`
				ServerScope  string   `json:"serverScope"`
				Admin        bool     `json:"platformAdmin"`
				Capabilities []string `json:"capabilities"`
			}
			var exists bool
			if json.Unmarshal(rec.Body.Bytes(), &out) != nil || store.DB.QueryRow(r.Context(), `SELECT to_regclass('messenger_channel_personal_preferences') IS NOT NULL`).Scan(&exists) != nil || !exists {
				unavailable(w)
				return
			}
			out.Capabilities = append(out.Capabilities, "channel-favorites-v1")
			response(w, http.StatusOK, out)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/messenger/v1/channels/") && strings.HasSuffix(r.URL.Path, "/personal-preferences") {
			gateMu.Lock()
			var wait chan struct{}
			if armed && r.Method == http.MethodPut {
				armed = false
				wait = release
			}
			gateMu.Unlock()
			if wait == nil {
				reviewMux.ServeHTTP(w, r)
				return
			}
			// Hold only the actual completed PG HTTP response; do not mock an ACK.
			rec := httptest.NewRecorder()
			reviewMux.ServeHTTP(rec, r)
			gateMu.Lock()
			held = true
			gateMu.Unlock()
			select {
			case <-wait:
				copyResponse(w, rec)
			case <-r.Context().Done():
			case <-ctx.Done():
			}
			return
		}
		normal.ServeHTTP(w, r)
	})
	accounts, e := auth.New(identityDB, origin, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{3}, 32)))
	if e != nil {
		t.Fatal(e)
	}
	appMux := http.NewServeMux()
	accounts.Register(appMux)
	appMux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if identityDB.Ping(r.Context()) != nil {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(200)
	})
	webDir := os.Getenv("PHARA_CHANNEL_FAVORITE_WEB_DIR")
	if webDir != "/source/web/dist" {
		t.Fatal("expected exact mounted compiled web dist")
	}
	if _, e = os.Stat(filepath.Join(webDir, "messenger", "app.js")); e != nil {
		t.Fatal(e)
	}
	appMux.Handle("/", http.FileServer(http.Dir(webDir)))
	done := make(chan struct{})
	var doneOnce sync.Once
	control := http.NewServeMux()
	control.HandleFunc("GET /fixture", func(w http.ResponseWriter, r *http.Request) {
		response(w, 200, map[string]any{"owner": owner, "peer": peer, "outsider": outsider, "channelId": room.ID})
	})
	control.HandleFunc("POST /on", func(w http.ResponseWriter, r *http.Request) { enabled.Store(true); w.WriteHeader(204) })
	control.HandleFunc("POST /hold", func(w http.ResponseWriter, r *http.Request) {
		gateMu.Lock()
		defer gateMu.Unlock()
		if release != nil {
			w.WriteHeader(409)
			return
		}
		release = make(chan struct{})
		armed = true
		held = false
		w.WriteHeader(204)
	})
	control.HandleFunc("GET /held", func(w http.ResponseWriter, r *http.Request) {
		gateMu.Lock()
		defer gateMu.Unlock()
		response(w, 200, map[string]bool{"held": held})
	})
	control.HandleFunc("POST /release", func(w http.ResponseWriter, r *http.Request) {
		gateMu.Lock()
		defer gateMu.Unlock()
		if !held || release == nil {
			w.WriteHeader(409)
			return
		}
		close(release)
		release = nil
		held = false
		w.WriteHeader(204)
	})
	control.HandleFunc("POST /done", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204); doneOnce.Do(func() { close(done) }) })
	serve := func(addr string, h http.Handler) {
		t.Helper()
		ln, e := net.Listen("tcp4", addr)
		if e != nil {
			t.Fatal(e)
		}
		srv := &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second}
		t.Cleanup(func() { _ = srv.Close() })
		go func() {
			if e := srv.Serve(ln); e != nil && !errors.Is(e, http.ErrServerClosed) {
				t.Error("fixture listener", e)
			}
		}()
	}
	serve("127.0.0.1:19082", platformMux)
	serve("127.0.0.1:19083", messengerHTTP)
	serve("127.0.0.1:19084", appMux)
	serve("127.0.0.1:19085", control)
	t.Log("actual auth/platform/Messenger review listeners ready on isolated loopback")
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("favorite browser did not complete", ctx.Err())
	}
	var ledger int
	if e = messengerDB.QueryRow(ctx, `SELECT max(version) FROM messenger_schema_migrations`).Scan(&ledger); e != nil || ledger != schemaVersion {
		t.Fatal("review ledger changed", e, ledger)
	}
	// Deferred context cancellation stops the hub before pool cleanup. The
	// registered cleanup drops only our exact random review schema.
}
