//go:build channelpreferencesreview

package main

// Current normal fixed Workspace72 + Messenger11, real auth/PlatformFacade,
// exact production Caddy gateway and compiled browser assets. Synthetic only.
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
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/auth"
	"phara/internal/messenger"
	"phara/internal/platform"
	"phara/internal/testfixture"
)

func TestChannelInfoMetadataReviewBrowserServer(t *testing.T) {
	if os.Getenv("PHARA_CHANNEL_INFO_BROWSER_FIXTURE") != "1" {
		t.Skip("requires explicit current isolated browser fixture")
	}
	routes, e := os.ReadFile("/proc/net/route")
	if e != nil || len(strings.Split(strings.TrimSpace(string(routes)), "\n")) != 1 {
		t.Fatal("requires isolated network-none loopback namespace")
	}
	const origin = "http://127.0.0.1:19081"
	ctx, cancel := context.WithTimeout(t.Context(), 180*time.Second)
	defer cancel()
	parse := func(env, db, user string, port uint16) *pgxpool.Config {
		t.Helper()
		cfg, e := pgxpool.ParseConfig(os.Getenv(env))
		if e != nil || cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.Port != port || cfg.ConnConfig.Database != db || cfg.ConnConfig.User != user || len(cfg.ConnConfig.Fallbacks) != 0 {
			t.Fatal("exact disposable fixture administrator expected", db)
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
		return db
	}
	exec := func(db *pgxpool.Pool, q string, args ...any) {
		t.Helper()
		if _, e = db.Exec(ctx, q, args...); e != nil {
			t.Fatal("fixture SQL", strings.Fields(q)[0], e)
		}
	}
	identityCfg := parse("PHARA_TEST_TASKS_DATABASE_URL", "phara_tasks_fixture", "phara_cluster_admin", 55432)
	messengerCfg := parse("PHARA_TEST_MESSENGER_DATABASE_URL", "phara_messenger_fixture", "phara_messenger_bootstrap", 55433)
	ca, ma := connect(identityCfg), connect(messengerCfg)
	defer ca.Close()
	defer ma.Close()
	identityDB, cleanupIdentity := testfixture.FixedWorkspace(t, ctx, ca, identityCfg, "channel_info_browser")
	platformRole := "info_platform_" + strings.ReplaceAll(platform.RandomID(), "-", "")[:12]
	created := false
	defer func() {
		cleanupIdentity()
		if created {
			final, stop := context.WithTimeout(context.Background(), 8*time.Second)
			defer stop()
			if _, e := ca.Exec(final, "DROP ROLE "+platformRole); e != nil {
				t.Error("exact synthetic role cleanup", e)
			}
		}
	}()
	if e = migrate(ctx, identityDB); e != nil {
		t.Fatal("normal Workspace72 migrate", e)
	}
	var scope string
	var ledger bool
	if e = identityDB.QueryRow(ctx, `SELECT server_scope::text,(SELECT array_agg(version ORDER BY version) FROM phara_schema_migrations)=ARRAY(SELECT generate_series(1,74)) FROM phara_platform_config WHERE singleton`).Scan(&scope, &ledger); e != nil || !ledger || !platform.ValidID(scope) {
		t.Fatal("exact current Workspace72", e)
	}
	const rolePassword = "synthetic-channel-info-fixture-role-password"
	exec(ca, "CREATE ROLE "+platformRole+" LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD '"+rolePassword+"'")
	created = true
	// Same column grants and negative assertions as proven PlatformContracts on
	// the already marker-bound disposable database, not production provisioning.
	grantsRaw, e := os.ReadFile("../../deploy/provision-platform.sh")
	if e != nil {
		t.Fatal(e)
	}
	grants := string(grantsRaw)
	start, end := strings.Index(grants, "GRANT CONNECT ON DATABASE"), strings.LastIndex(grants, "\nCOMMIT;\nSQL")
	if start < 0 || end <= start {
		t.Fatal("platform grants shape")
	}
	grants = grants[start:end]
	grants = strings.ReplaceAll(grants, "TO phara_platform;", "TO "+platformRole+";")
	grants = strings.ReplaceAll(grants, "'phara_platform'", "'"+platformRole+"'")
	exec(identityDB, "REVOKE CONNECT ON DATABASE phara FROM PUBLIC")
	exec(identityDB, grants)
	roleCfg := identityDB.Config()
	roleCfg.ConnConfig.User = platformRole
	roleCfg.ConnConfig.Password = rolePassword
	platformDB := connect(roleCfg)
	defer platformDB.Close()
	for _, q := range []string{"SELECT password_hash FROM phara_accounts", "SELECT * FROM phara_tasks", "UPDATE phara_accounts SET is_first_admin=true", "CREATE TABLE forbidden_test(id int)"} {
		if _, e := platformDB.Exec(ctx, q); e == nil {
			t.Fatal("unexpected platform role access")
		}
	}
	messengerDB, cleanupMessenger := testfixture.FixedMessenger(t, ctx, ma, messengerCfg, "channel_info_browser")
	defer cleanupMessenger()
	store := messenger.Store{DB: messengerDB, Scope: scope}
	if e = store.Migrate(ctx); e != nil {
		t.Fatal("normal Messenger11 migrate", e)
	}
	type actor struct {
		AccountID int64  `json:"accountId"`
		Token     string `json:"token"`
	}
	seed := func(label string) actor {
		t.Helper()
		var id int64
		if e = identityDB.QueryRow(ctx, `INSERT INTO phara_accounts(email,totp_secret,activated_at) VALUES($1,$2,clock_timestamp()) RETURNING id`, label+"@example.invalid", []byte{1}).Scan(&id); e != nil {
			t.Fatal(e)
		}
		exec(identityDB, `UPDATE phara_account_profiles SET display_name=$2 WHERE account_id=$1`, id, label)
		var random [32]byte
		if _, e = rand.Read(random[:]); e != nil {
			t.Fatal(e)
		}
		token := base64.RawURLEncoding.EncodeToString(random[:])
		digest := sha256.Sum256([]byte(token))
		exec(identityDB, `INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES($1,$2,clock_timestamp()+interval '1 hour',false)`, digest[:], id)
		return actor{id, token}
	}
	owner, peer, outsider := seed("InfoOwner"), seed("InfoPeer"), seed("InfoOutsider")
	public, private, e := ed25519.GenerateKey(nil)
	if e != nil {
		t.Fatal(e)
	}
	gatewayKey, serviceKey := bytes.Repeat([]byte{1}, 32), bytes.Repeat([]byte{2}, 32)
	keys := map[string]ed25519.PublicKey{"info-browser-fixture": public}
	reader, e := auth.NewPlatformReader(platformDB, origin)
	if e != nil {
		t.Fatal(e)
	}
	facade, e := auth.NewPlatformFacade(reader, auth.PlatformConfig{Scope: scope, Signer: platform.Signer{KeyID: "info-browser-fixture", Key: private}, Keys: keys, GatewayKey: gatewayKey, ServiceKey: serviceKey, WorkspaceOrigin: "http://127.0.0.1:19084", MessengerOrigin: "http://127.0.0.1:19083"})
	if e != nil {
		t.Fatal(e)
	}
	platformMux := http.NewServeMux()
	facade.Register(platformMux)
	identity, e := messenger.NewRemoteIdentity("http://127.0.0.1:19082", serviceKey)
	if e != nil {
		t.Fatal(e)
	}
	hub := messenger.NewMessageHub()
	go hub.Run(ctx, messengerDB)
	server := messenger.Server{Store: store, Identity: identity, Hub: hub, ReceiptKey: messenger.ReceiptKey(serviceKey), PublicOrigin: origin, Tickets: platform.Verifier{Scope: scope, Audience: "messenger", Keys: keys}}
	review, e := messenger.NewChannelInfoBrowserReview(ctx, server, serviceKey, owner.AccountID, peer.AccountID)
	if e != nil {
		t.Fatal(e)
	}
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
	webDir := os.Getenv("PHARA_CHANNEL_INFO_WEB_DIR")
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
	writeJSON := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if e := json.NewEncoder(w).Encode(v); e != nil {
			t.Error(e)
		}
	}
	control.HandleFunc("GET /fixture", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"owner": owner, "peer": peer, "outsider": outsider, "channelId": review.Room.ID, "channelVersion": review.Room.Version, "directId": review.Direct.ID})
	})
	control.HandleFunc("POST /on", func(w http.ResponseWriter, r *http.Request) { review.Enable(); w.WriteHeader(204) })
	control.HandleFunc("POST /hold", func(w http.ResponseWriter, r *http.Request) {
		if !review.Hold() {
			w.WriteHeader(409)
			return
		}
		w.WriteHeader(204)
	})
	control.HandleFunc("GET /held", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, map[string]bool{"held": review.Held()}) })
	control.HandleFunc("POST /release", func(w http.ResponseWriter, r *http.Request) {
		if !review.Release() {
			w.WriteHeader(409)
			return
		}
		w.WriteHeader(204)
	})
	// This handler exists only in the marker-bound synthetic fixture. Remove
	// the exact ledger row to prove the ordinary capability and transaction
	// refuse a wrong schema even though both tables remain present.
	control.HandleFunc("POST /schema-off", func(w http.ResponseWriter, r *http.Request) {
		if store.Ready(r.Context()) != nil {
			w.WriteHeader(409)
			return
		}
		tag, e := messengerDB.Exec(r.Context(), `DELETE FROM public.messenger_schema_migrations WHERE version=13`)
		if e != nil || tag.RowsAffected() != 1 || store.Ready(r.Context()) == nil {
			t.Error("exact synthetic schema-off transition failed")
			w.WriteHeader(500)
			return
		}
		w.WriteHeader(204)
	})
	control.HandleFunc("POST /schema-on", func(w http.ResponseWriter, r *http.Request) {
		if store.Ready(r.Context()) == nil {
			w.WriteHeader(409)
			return
		}
		tag, e := messengerDB.Exec(r.Context(), `INSERT INTO public.messenger_schema_migrations(version) VALUES(13)`)
		if e != nil || tag.RowsAffected() != 1 || store.Ready(r.Context()) != nil {
			t.Error("exact synthetic schema-on transition failed")
			w.WriteHeader(500)
			return
		}
		w.WriteHeader(204)
	})
	control.HandleFunc("POST /done", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204); doneOnce.Do(func() { close(done) }) })
	servers := []*http.Server{}
	defer func() {
		cancel()
		for _, s := range servers {
			_ = s.Close()
		}
	}()
	serve := func(addr string, h http.Handler) {
		t.Helper()
		ln, e := net.Listen("tcp4", addr)
		if e != nil {
			t.Fatal(e)
		}
		srv := &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second}
		servers = append(servers, srv)
		go func() {
			if e := srv.Serve(ln); e != nil && !errors.Is(e, http.ErrServerClosed) {
				t.Error("fixture listener", e)
			}
		}()
	}
	serve("127.0.0.1:19082", platformMux)
	serve("127.0.0.1:19083", review.Handler)
	serve("127.0.0.1:19084", appMux)
	serve("127.0.0.1:19085", control)
	t.Log("actual current Workspace72/Messenger11 browser review listeners ready")
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("browser fixture did not complete before bounded timeout")
	}
}
