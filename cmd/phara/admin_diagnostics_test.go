package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/auth"
)

// Standard authorized synthetic admin read; no lifecycle mutation, auth flow,
// remote probes or actual server configuration.
func TestAdminDiagnosticsAPI(t *testing.T) {
	dsn := os.Getenv("PHARA_TEST_TASKS_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires isolated local PostgreSQL fixture")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.Database != "phara_tasks_fixture" || len(cfg.ConnConfig.Fallbacks) > 0 {
		t.Fatal("not exact isolated fixture")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	base, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer base.Close()
	schema := fmt.Sprintf("admin_diagnostics_%d", time.Now().UnixNano())
	if _, err := base.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if _, err := base.Exec(cleanup, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	}()
	config := cfg.Copy()
	config.ConnConfig.RuntimeParams["search_path"] = schema
	config.MaxConns = 4
	db, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `INSERT INTO phara_accounts(email,activated_at,totp_secret,is_first_admin) VALUES ('synthetic-diagnostics@example.test',now(),'',true)`); err != nil {
		t.Fatal(err)
	}
	raw := make([]byte, 32)
	raw[0] = 1
	token := base64.RawURLEncoding.EncodeToString(raw)
	digest := sha256.Sum256([]byte(token))
	if _, err = db.Exec(ctx, `INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES($1,1,now()+interval '1 hour',true)`, digest[:]); err != nil {
		t.Fatal(err)
	}
	const origin = "http://127.0.0.1:8080"
	newMux := func(check func(context.Context) error) *http.ServeMux {
		t.Helper()
		app, err := auth.New(db, origin, base64.StdEncoding.EncodeToString(make([]byte, 32)))
		if err != nil {
			t.Fatal(err)
		}
		app.SetDiagnosticsReadiness(check)
		mux := http.NewServeMux()
		app.Register(mux)
		return mux
	}
	type process struct {
		State, GoVersion                                   string
		UptimeSeconds, Goroutines, HeapBytes, RuntimeBytes *uint64
	}
	type pool struct {
		Max, Total, Acquired, Idle, Constructing int
		AcquireCount, CanceledAcquireCount       *uint64
	}
	type snapshot struct {
		AsOf      time.Time
		Process   process
		Readiness string
		Pool      *pool
	}
	read := func(mux *http.ServeMux, path string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequestWithContext(ctx, "GET", origin+path, nil)
		r.AddCookie(&http.Cookie{Name: "phara_session", Value: token})
		r.Header.Set("X-Phara-Account", "1")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("authorized read status %d", w.Code)
		}
		return w
	}
	get := func(mux *http.ServeMux) snapshot {
		t.Helper()
		w := read(mux, "/api/auth/admin/diagnostics")
		for _, unexpected := range []string{"synthetic-diagnostics@example.test", "postgres://", "DATABASE_URL", "synthetic internal diagnostic detail", `"hostname"`, `"environment"`, `"token"`} {
			if strings.Contains(w.Body.String(), unexpected) {
				t.Fatal("unexpected private/nonmetric output")
			}
		}
		var out snapshot
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	mux := newMux(func(ctx context.Context) error { return checkSchema(ctx, db) })
	first := get(mux)
	if first.Readiness != "ready" || first.Process.State != "responding" || first.Process.GoVersion != runtime.Version() || first.Process.UptimeSeconds == nil || first.Process.Goroutines == nil || *first.Process.Goroutines < 1 || first.Process.HeapBytes == nil || *first.Process.HeapBytes == 0 || first.Process.RuntimeBytes == nil || *first.Process.RuntimeBytes == 0 || first.AsOf.IsZero() {
		t.Fatalf("runtime metrics missing %+v", first)
	}
	if first.Pool == nil || first.Pool.Max != 4 || first.Pool.Total < 1 || first.Pool.Total > 4 || first.Pool.Total != first.Pool.Acquired+first.Pool.Idle+first.Pool.Constructing || first.Pool.AcquireCount == nil || first.Pool.CanceledAcquireCount == nil {
		t.Fatalf("pool snapshot %+v", first.Pool)
	}
	second := get(mux)
	if second.Process.UptimeSeconds == nil || *second.Process.UptimeSeconds < *first.Process.UptimeSeconds || second.Pool == nil || second.Pool.AcquireCount == nil || *second.Pool.AcquireCount < *first.Pool.AcquireCount {
		t.Fatal("uptime/pool cumulative counters moved backwards")
	}
	unavailable := get(newMux(func(context.Context) error { return errors.New("synthetic internal diagnostic detail") }))
	if unavailable.Readiness != "unavailable" || unavailable.Process.State != "responding" || unavailable.Pool == nil {
		t.Fatal("unavailable local readiness not reflected")
	}
	// The existing default registry is independent of these local runtime metrics.
	registry := read(mux, "/api/platform/services")
	if !strings.Contains(registry.Body.String(), `"id":"workspace"`) || !strings.Contains(registry.Body.String(), `"id":"messenger"`) {
		t.Fatal("existing service registry unavailable")
	}
}
