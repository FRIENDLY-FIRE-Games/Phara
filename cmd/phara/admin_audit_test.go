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

func TestAdminAuditAPI(t *testing.T) {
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
	schema := fmt.Sprintf("admin_audit_%d", time.Now().UnixNano())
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
	exec(`INSERT INTO phara_accounts(email,activated_at,totp_secret,is_first_admin) VALUES ('private-admin-login@example.test',now(),'',true),('private-owner-login@example.test',now(),'',false),('private-service-login@example.test',now(),'',false); INSERT INTO phara_service_accounts(account_id,name) VALUES(3,'Service label'); INSERT INTO phara_spaces(name,owner_id) VALUES('Space label',2); UPDATE phara_account_profiles SET display_name=CASE account_id WHEN 1 THEN 'Audit Admin' ELSE '=Owner label' END WHERE account_id IN (1,2);
 INSERT INTO phara_audit_events(occurred_at,actor_id,space_id,action,origin,outcome,object_kind,object_id)
 VALUES(now()-interval '2 hours',1,NULL,'settings.remember-me','web','success','account',1),
 (now()-interval '3 hours',2,1,'document.read','web','success','document',100),
 (now()-interval '5 days',2,1,'document.read','cli','success','document',101),
 (now()-interval '31 days',NULL,NULL,'totp_requested_console','console','success','account',2),
 (now()-interval '91 days',1,NULL,'login','web','denied','account',1),
 (now()+interval '1 day',1,NULL,'login','web','denied','account',1),
 (now()-interval '1 minute',3,1,'service.credential.issue','cli','success','service',3),
 (now()-interval '1 minute',NULL,NULL,'invalid secret raw value','web','denied','invalid raw secret',NULL);`)
	token := func(actor int, mfa bool) string {
		t.Helper()
		raw := make([]byte, 32)
		raw[0] = byte(actor)
		if mfa {
			raw[1] = 1
		}
		token := base64.RawURLEncoding.EncodeToString(raw)
		digest := sha256.Sum256([]byte(token))
		exec(`INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES($1,$2,now()+interval '1 hour',$3)`, digest[:], actor, mfa)
		return token
	}
	admin, owner, noMFA, service := token(1, true), token(2, true), token(1, false), token(3, true)
	const origin = "http://127.0.0.1:8080"
	app, err := auth.New(db, origin, base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	app.Register(mux)
	const path = "/api/auth/admin/audit"
	call := func(path, token string, headers ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, origin+path, nil)
		if token != "" {
			req.AddCookie(&http.Cookie{Name: "phara_session", Value: token})
		}
		for _, value := range headers {
			req.Header.Add("X-Phara-Account", value)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	type event struct {
		ID         int64  `json:"id"`
		ActorID    *int64 `json:"actorId"`
		Actor      string `json:"actor"`
		Action     string `json:"action"`
		Module     string `json:"module"`
		ObjectKind string `json:"objectKind"`
	}
	type page struct {
		Events                 []event `json:"events"`
		Days, Limit, ScanLimit int
		NextBefore             int64
		ScanLimited, Truncated bool
	}
	expect := func(rec *httptest.ResponseRecorder, status int) page {
		t.Helper()
		if rec.Code != status {
			t.Fatalf("status %d want %d response %s", rec.Code, status, rec.Body.String())
		}
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("cacheable audit")
		}
		var out page
		if status == 200 {
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
		}
		return out
	}
	get := func(query string) page {
		t.Helper()
		rec := call(path+query, admin, "1")
		if strings.Contains(rec.Body.String(), "private-admin-login") || strings.Contains(rec.Body.String(), "private-owner-login") || strings.Contains(rec.Body.String(), "invalid secret raw") || strings.Contains(rec.Body.String(), "invalid raw secret") {
			t.Fatal("private data or malformed action leaked")
		}
		return expect(rec, 200)
	}
	expect(call(path, "", "1"), 401)
	expect(call(path, admin), 401)
	expect(call(path, admin, "2"), 401)
	expect(call(path, admin, "1", "1"), 401)
	expect(call(path, admin, "01"), 401)
	expect(call(path, owner, "2"), 403)
	expect(call(path, noMFA, "1"), 403)
	expect(call(path, service, "3"), 401)
	expect(call(path+"?export=1", owner, "2"), 403)
	// The old server and space-scoped read routes remain compatible.
	expect(call("/api/audit", admin), 200)
	expect(call("/api/audit", owner), 403)
	expect(call("/api/spaces/1/audit", owner), 200)
	expect(call(path+"?days=91", admin, "1"), 400)
	expect(call(path+"?action=login&action=task.read", admin, "1"), 400)
	p := get("?days=90&module=security")
	if len(p.Events) != 2 || p.Events[0].Action != "totp_requested_console" || p.Events[0].ActorID != nil || p.Events[1].Actor != "Audit Admin" {
		t.Fatalf("security %+v", p)
	}
	p = get("?days=1&actorId=2&module=documents&action=document.read")
	if len(p.Events) != 1 || p.Events[0].Actor != "=Owner label" || p.Events[0].Module != "documents" {
		t.Fatalf("filter %+v", p)
	}
	p = get("?days=7&actorName=owner%20LABEL&action=document.read")
	if len(p.Events) != 2 {
		t.Fatalf("name %+v", p)
	}
	p = get("?module=integrations&actorId=3")
	if len(p.Events) != 1 || p.Events[0].Actor != "Service label" {
		t.Fatalf("service %+v", p)
	}
	p = get("?module=other")
	if len(p.Events) != 1 || p.Events[0].Action != "unknown" || p.Events[0].ObjectKind != "" {
		t.Fatalf("neutral malformed %+v", p)
	}
	exec(`INSERT INTO phara_audit_events(occurred_at,actor_id,space_id,action,origin,outcome,object_kind,object_id) SELECT now()-interval '1 minute',2,1,'task.read','web','success','task',g FROM generate_series(1,10005) g`)
	p = get("?days=1&module=tasks")
	if len(p.Events) != 50 || p.NextBefore != p.Events[49].ID || p.ScanLimited {
		t.Fatalf("page %+v", p)
	}
	next := get(fmt.Sprintf("?days=1&module=tasks&before=%d", p.NextBefore))
	if len(next.Events) != 50 || next.Events[0].ID >= p.Events[49].ID {
		t.Fatal("cursor overlap")
	}
	p = get("?days=90&action=document.read")
	if len(p.Events) != 0 || !p.ScanLimited || p.NextBefore <= 0 {
		t.Fatalf("sparse bounded %+v", p)
	}
	next = get(fmt.Sprintf("?days=90&action=document.read&before=%d", p.NextBefore))
	if len(next.Events) != 2 || next.ScanLimited || next.NextBefore != 0 {
		t.Fatalf("sparse continuation %+v", next)
	}
	p = get("?days=1&module=tasks&export=1")
	if len(p.Events) != 1000 || p.Limit != 1000 || p.NextBefore != 0 || !p.Truncated || p.ScanLimit != 10000 {
		t.Fatalf("limited export count=%d truncated=%v", len(p.Events), p.Truncated)
	}
	p = get("?days=90&action=document.read&export=1")
	if len(p.Events) != 0 || !p.Truncated || !p.ScanLimited {
		t.Fatalf("sparse export %+v", p)
	}
	// The same filter fits the bound once narrowed to a small real retained window.
	exec(`DELETE FROM phara_audit_events WHERE action='task.read'`)
	p = get("?days=7&action=document.read&export=1")
	if len(p.Events) != 2 || p.Truncated || p.ScanLimited {
		t.Fatalf("full export %+v", p)
	}
	exec(`UPDATE phara_accounts SET is_first_admin=false WHERE id=1`)
	expect(call(path+"?export=1", admin, "1"), 403)
	exec(`DELETE FROM phara_web_sessions WHERE account_id=1`)
	expect(call(path, admin, "1"), 401)
}
