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

func TestAdminOverviewAPI(t *testing.T) {
	dsn := os.Getenv("PHARA_TEST_TASKS_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL fixture")
	}
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if config.ConnConfig.Host != "127.0.0.1" || config.ConnConfig.Database != "phara_tasks_fixture" {
		t.Fatal("not isolated fixture")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	admin, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	schema := fmt.Sprintf("admin_overview_%d", time.Now().UnixNano())
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if _, err = admin.Exec(cleanup, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	}()
	fixture := config.Copy()
	fixture.ConnConfig.RuntimeParams["search_path"] = schema
	db, err := pgxpool.NewWithConfig(ctx, fixture)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `INSERT INTO phara_accounts(email,activated_at,totp_secret,is_first_admin) VALUES
 ('overview-admin@example.test',now()-interval '2 days','',true),('private-space-owner@example.test',now()-interval '20 days','',false),('pending@example.test',NULL,'',false),('service@example.test',now()-interval '1 day','',false);
 INSERT INTO phara_service_accounts(account_id,name) VALUES(4,'Private service');
 INSERT INTO phara_spaces(name,owner_id) VALUES('Private workspace',2);
 INSERT INTO phara_task_spaces(space_id,code) VALUES(1,'OV');
 INSERT INTO phara_task_statuses(space_id,name,position,is_start) VALUES(1,'To Do',1,true);
 INSERT INTO phara_tasks(space_id,number,status_id,title,author_id,archived) VALUES
 (1,1,1,'Private task one',2,false),(1,2,1,'Private task two',2,true),(1,3,1,'Private task three',2,false);
 INSERT INTO phara_task_versions(task_id,version,title,author_id,created_at,status_id,status) VALUES
 (1,1,'Private version one',2,now()-interval '2 days',1,'To Do'),(2,1,'Private version two',2,now()-interval '20 days',1,'To Do'),(3,1,'Private version three',2,now()-interval '60 days',1,'To Do');
 INSERT INTO phara_documents(space_id,version) VALUES(1,2),(1,1),(1,1),(1,1),(1,0);
 INSERT INTO phara_document_versions(document_id,version,title,body,author_id,published_at) VALUES
 (1,1,'Private document first','{}',2,now()-interval '2 days'),(1,2,'Private document latest','{}',2,now()-interval '1 day'),
 (2,1,'Private document two','{}',2,now()-interval '20 days'),(3,1,'Private document three','{}',2,now()-interval '60 days'),(4,1,'Private older document','{}',2,now()-interval '100 days');
 INSERT INTO phara_document_images(id,document_id,uploader_id,content_type,size) VALUES(repeat('B',43),1,2,'image/png',123);
 INSERT INTO phara_task_attachment_files(id,name,size,preview) VALUES(repeat('A',43),'private.dat',200,false),(repeat('C',43),'orphan.dat',999,false);
 INSERT INTO phara_task_attachments(task_id,file_id) VALUES(1,repeat('A',43)),(2,repeat('A',43));`); err != nil {
		t.Fatal(err)
	}
	const origin = "http://127.0.0.1:8080"
	token := func(actor int, mfa bool) string {
		t.Helper()
		raw := make([]byte, 32)
		raw[0] = byte(actor)
		if mfa {
			raw[1] = 1
		}
		token := base64.RawURLEncoding.EncodeToString(raw)
		hash := sha256.Sum256([]byte(token))
		if _, err = db.Exec(ctx, `INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES($1,$2,now()+interval '1 hour',$3)`, hash[:], actor, mfa); err != nil {
			t.Fatal(err)
		}
		return token
	}
	adminToken, ownerToken, noMFAToken, serviceToken := token(1, true), token(2, true), token(1, false), token(4, true)
	server := func() *http.ServeMux {
		t.Helper()
		app, err := auth.New(db, origin, base64.StdEncoding.EncodeToString(make([]byte, 32)))
		if err != nil {
			t.Fatal(err)
		}
		mux := http.NewServeMux()
		app.Register(mux)
		return mux
	}
	mux := server()
	send := func(mux *http.ServeMux, cookie, path string, headers []string, expected int) []byte {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, origin+path, nil)
		if cookie != "" {
			req.AddCookie(&http.Cookie{Name: "phara_session", Value: cookie})
		}
		for _, value := range headers {
			req.Header.Add("X-Phara-Account", value)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != expected {
			t.Fatalf("overview status %d, want %d: %s", rec.Code, expected, rec.Body.String())
		}
		if rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("overview must never be cached")
		}
		return rec.Body.Bytes()
	}
	const route = "/api/auth/admin/overview"
	send(mux, "", route, []string{"1"}, 401)
	send(mux, adminToken, route, nil, 401)
	send(mux, adminToken, route, []string{"01"}, 401)
	send(mux, adminToken, route, []string{"1", "1"}, 401)
	send(mux, adminToken, route, []string{"2"}, 401)
	send(mux, ownerToken, route, []string{"2"}, 403)
	send(mux, noMFAToken, route, []string{"1"}, 403)
	send(mux, serviceToken, route, []string{"4"}, 401)
	send(mux, adminToken, route+"?limit=999999", []string{"1"}, 400)
	type metric struct {
		State string
		Value *int64
	}
	type snapshot struct {
		AsOf                                                                               time.Time
		RowLimit                                                                           int
		HistoryLimit                                                                       int
		Metrics                                                                            map[string]metric
		RetainedTaskCreations, ActiveAccountActivations, RetainedDocumentFirstPublications struct {
			State                 string
			Days7, Days30, Days90 *int64
		}
	}
	decode := func(data []byte) snapshot {
		t.Helper()
		for _, forbidden := range []string{"example.test", "Private", "private.dat", "orphan.dat", "email", "title", "body"} {
			if strings.Contains(string(data), forbidden) {
				t.Fatal("private fields in aggregate")
			}
		}
		var value snapshot
		if err := json.Unmarshal(data, &value); err != nil {
			t.Fatal(err)
		}
		if value.AsOf.IsZero() || value.RowLimit != 50000 || value.HistoryLimit != 10000 || len(value.Metrics) != 5 {
			t.Fatal(value)
		}
		return value
	}
	value := decode(send(mux, adminToken, route, []string{"1"}, 200))
	for key, want := range map[string]int64{"accounts": 3, "activeAccounts": 2, "tasks": 3, "documents": 5, "attachmentBytes": 323} {
		m := value.Metrics[key]
		if m.State != "exact" || m.Value == nil || *m.Value != want {
			t.Fatalf("%s aggregate: %+v", key, m)
		}
	}
	h := value.RetainedTaskCreations
	if h.State != "exact" || h.Days7 == nil || *h.Days7 != 1 || *h.Days30 != 2 || *h.Days90 != 3 {
		t.Fatal(h)
	}
	if h = value.ActiveAccountActivations; h.State != "exact" || h.Days7 == nil || *h.Days7 != 1 || *h.Days30 != 2 || *h.Days90 != 2 {
		t.Fatal(h)
	}
	if h = value.RetainedDocumentFirstPublications; h.State != "exact" || h.Days7 == nil || *h.Days7 != 1 || *h.Days30 != 2 || *h.Days90 != 3 {
		t.Fatal(h)
	}
	// Future activation metadata and missing version 1 cannot be fabricated
	// into counts. Current totals and independent task history still work.
	if _, err = db.Exec(ctx, `UPDATE phara_accounts SET activated_at=now()+interval '1 day' WHERE id=2;
 DELETE FROM phara_document_versions WHERE document_id=2 AND version=1;`); err != nil {
		t.Fatal(err)
	}
	value = decode(send(server(), adminToken, route, []string{"1"}, 200))
	if value.ActiveAccountActivations.State != "unavailable" || value.ActiveAccountActivations.Days7 != nil || value.RetainedDocumentFirstPublications.State != "unavailable" || value.RetainedDocumentFirstPublications.Days7 != nil || value.RetainedTaskCreations.State != "exact" {
		t.Fatal(value)
	}
	if _, err = db.Exec(ctx, `UPDATE phara_accounts SET activated_at=now()-interval '20 days' WHERE id=2;`); err != nil {
		t.Fatal(err)
	}
	// A fixture exceeding the bound cannot return a truncated count as an exact
	// one. The new synthetic service also tests a cold, uncached snapshot.
	if _, err = db.Exec(ctx, `INSERT INTO phara_documents(space_id) SELECT 1 FROM generate_series(1,50001);
 DELETE FROM phara_task_versions WHERE task_id=3 AND version=1;`); err != nil {
		t.Fatal(err)
	}
	value = decode(send(server(), adminToken, route, []string{"1"}, 200))
	if m := value.Metrics["documents"]; m.State != "limit" || m.Value != nil {
		t.Fatal(m)
	}
	if h = value.RetainedTaskCreations; h.State != "unavailable" || h.Days7 != nil {
		t.Fatal(h)
	}
	if h = value.RetainedDocumentFirstPublications; h.State != "limit" || h.Days7 != nil {
		t.Fatal(h)
	}
	if h = value.ActiveAccountActivations; h.State != "exact" || h.Days90 == nil || *h.Days90 != 2 {
		t.Fatal(h)
	}
	// Revoking the actual server admin bit (not a space ACL) takes effect even
	// when the same previously authenticated cookie is presented.
	if _, err = db.Exec(ctx, `UPDATE phara_accounts SET is_first_admin=false WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	send(mux, adminToken, route, []string{"1"}, 403)
	if _, err = db.Exec(ctx, `UPDATE phara_accounts SET is_first_admin=true WHERE id=1;
 DELETE FROM phara_web_sessions WHERE account_id=1`); err != nil {
		t.Fatal(err)
	}
	send(mux, adminToken, route, []string{"1"}, 401)
}
