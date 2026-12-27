package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/auth"
)

// A read-only directory exercise with the standard authorized synthetic admin
// fixture. No account lifecycle action, invitation send, or auth-flow change.
func TestAdminUsersDirectory(t *testing.T) {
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
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	base, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer base.Close()
	schema := fmt.Sprintf("admin_users_%d", time.Now().UnixNano())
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
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	// Synthetic statuses are seeded as metadata only. No activation or mail flow
	// is called and there is no real recipient or service credential.
	exec(`INSERT INTO phara_accounts(email,activated_at,totp_secret,is_first_admin,activation_hash,activation_expires_at) VALUES
 ('admin-directory@example.test',now()-interval '2 days','',true,NULL,NULL),('member-directory@example.test',now()-interval '1 day','',false,NULL,NULL),
 ('pending-directory@example.test',NULL,'',false,decode('01','hex'),now()+interval '1 hour'),('expired-directory@example.test',NULL,'',false,decode('02','hex'),now()-interval '1 hour'),
 ('inactive-directory@example.test',NULL,'',false,NULL,NULL),('service-directory@example.test',now(),'',false,NULL,NULL);
 INSERT INTO phara_service_accounts(account_id,name) VALUES(6,'Synthetic service'); UPDATE phara_account_profiles SET display_name='Directory Member',handle='directory-member' WHERE account_id=2;`)
	raw := make([]byte, 32)
	raw[0] = 1
	token := base64.RawURLEncoding.EncodeToString(raw)
	digest := sha256.Sum256([]byte(token))
	exec(`INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES($1,1,now()+interval '1 hour',true)`, digest[:])
	const origin = "http://127.0.0.1:8080"
	app, err := auth.New(db, origin, base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	app.Register(mux)
	const path = "/api/auth/admin/users"
	type user struct {
		ID                                       int64 `json:"id"`
		Email, DisplayName, Handle, Role, Status string
		ActivatedAt                              *time.Time
	}
	type page struct {
		Users            []user
		Limit, ScanLimit int
		NextBefore       int64
		ScanLimited      bool
	}
	get := func(query string) page {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, "GET", origin+path+query, nil)
		req.AddCookie(&http.Cookie{Name: "phara_session", Value: token})
		req.Header.Set("X-Phara-Account", "1")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("directory status %d", rec.Code)
		}
		for _, key := range []string{`"passwordHash"`, `"totpSecret"`, `"activationHash"`, `"token"`, `"session"`, `service-directory@example.test`} {
			if strings.Contains(rec.Body.String(), key) {
				t.Fatal("unexpected private/nonhuman field")
			}
		}
		var out page
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	p := get("")
	if len(p.Users) != 5 || p.Limit != 50 || p.ScanLimit != 10000 || p.NextBefore != 0 {
		t.Fatalf("directory count %d", len(p.Users))
	}
	index := map[int64]user{}
	for _, u := range p.Users {
		index[u.ID] = u
	}
	if index[1].Role != "admin" || index[1].Status != "active" || index[1].ActivatedAt == nil || index[2].Role != "member" || index[2].DisplayName != "Directory Member" || index[3].Status != "invited" || index[3].ActivatedAt != nil || index[4].Status != "inactive" || index[5].Status != "inactive" {
		t.Fatal("unexpected role/status metadata")
	}
	for _, query := range []string{"?id=2", "?q=directory%20MEMBER", "?q=%40directory-member", "?q=member-directory%40example.test"} {
		p = get(query)
		if len(p.Users) != 1 || p.Users[0].ID != 2 {
			t.Fatalf("search %s results %d", query, len(p.Users))
		}
	}
	p = get("?status=invited&role=member")
	if len(p.Users) != 1 || p.Users[0].ID != 3 {
		t.Fatal("invited filter")
	}
	p = get("?status=inactive")
	if len(p.Users) != 2 {
		t.Fatal("inactive filter")
	}
	p = get("?role=admin")
	if len(p.Users) != 1 || p.Users[0].ID != 1 {
		t.Fatal("role filter")
	}
	exec(`INSERT INTO phara_accounts(email) SELECT 'synthetic-directory-'||g||'@example.test' FROM generate_series(1,10005) g`)
	p = get("?id=1")
	if len(p.Users) != 1 || p.Users[0].ID != 1 || p.ScanLimited {
		t.Fatal("indexed exact ID search behind large directory")
	}
	p = get("?role=admin")
	if len(p.Users) != 1 || p.Users[0].ID != 1 || p.ScanLimited {
		t.Fatal("role filter behind large directory")
	}
	p = get("?status=inactive")
	if len(p.Users) != 50 || p.NextBefore != p.Users[49].ID || p.ScanLimited {
		t.Fatal("bounded page")
	}
	next := get(fmt.Sprintf("?status=inactive&before=%d", p.NextBefore))
	if len(next.Users) != 50 || next.Users[0].ID >= p.Users[49].ID {
		t.Fatal("cursor overlap")
	}
	p = get("?q=pending-directory")
	if len(p.Users) != 0 || !p.ScanLimited || p.NextBefore == 0 {
		t.Fatal("sparse bounded window")
	}
	next = get(fmt.Sprintf("?q=pending-directory&before=%d", p.NextBefore))
	if len(next.Users) != 1 || next.Users[0].ID != 3 || next.ScanLimited {
		t.Fatal("sparse continuation")
	}
}
