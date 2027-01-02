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

func TestCalendarWrites(t *testing.T) {
	dsn := os.Getenv("PHARA_TEST_TASKS_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires a local PostgreSQL database named phara_tasks_fixture")
	}
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if config.ConnConfig.Host != "127.0.0.1" || config.ConnConfig.Database != "phara_tasks_fixture" {
		t.Fatal("expected a local PostgreSQL database named phara_tasks_fixture")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	adminDB, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer adminDB.Close()
	db, cleanupDB := newMigrationFixtureDB(t, ctx, adminDB, config.Copy(), "calendar_writes")
	defer cleanupDB()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO phara_accounts(email,activated_at,totp_secret)
		VALUES ('owner@example.test',now(),''),('other@example.test',now(),'')`); err != nil {
		t.Fatal(err)
	}
	tokens := make([]string, 2)
	for idx := range tokens {
		token := make([]byte, 32)
		token[0] = byte(idx)
		tokens[idx] = base64.RawURLEncoding.EncodeToString(token)
		hash := sha256.Sum256([]byte(tokens[idx]))
		if _, err := db.Exec(ctx, `INSERT INTO phara_web_sessions (token_hash,account_id,expires_at,mfa_verified)
			VALUES ($1,$2,now()+interval '1 hour',$3)`, hash[:], idx+1, idx == 0); err != nil {
			t.Fatal(err)
		}
	}
	const origin = "http://127.0.0.1:8080"
	app, err := auth.New(db, origin, base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	app.Register(mux)

	send := func(actor int, method, path, key, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(ctx, method, origin+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		req.AddCookie(&http.Cookie{Name: "phara_session", Value: tokens[actor]})
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	type saved struct{ ID, Version int64 }
	save := func(rec *httptest.ResponseRecorder, status int) saved {
		t.Helper()
		if rec.Code != status {
			t.Fatalf("got HTTP %d, want %d: %s", rec.Code, status, rec.Body.String())
		}
		var result saved
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	refuse := func(rec *httptest.ResponseRecorder, status int, code string) {
		t.Helper()
		if rec.Code != status || !strings.Contains(rec.Body.String(), `"`+code+`"`) {
			t.Fatalf("got HTTP %d %s, want %d %s", rec.Code, rec.Body.String(), status, code)
		}
	}
	count := func(query string, args ...any) (total int) {
		t.Helper()
		if err := db.QueryRow(ctx, query, args...).Scan(&total); err != nil {
			t.Fatal(err)
		}
		return total
	}
	key := func(number int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", number) }

	const offline = "/api/calendar/offline"
	var allowed struct {
		AccountID      int64  `json:"accountId"`
		ServerScope    string `json:"serverScope"`
		OfflineSeconds int    `json:"offlineSeconds"`
	}
	answer := send(0, http.MethodGet, offline, "", "")
	if err := json.Unmarshal(answer.Body.Bytes(), &allowed); err != nil || answer.Code != http.StatusOK || allowed.AccountID != 1 || allowed.ServerScope == "" || allowed.OfflineSeconds != 7*24*60*60 {
		t.Fatalf("offline access: HTTP %d %s", answer.Code, answer.Body.String())
	}
	anonymous := httptest.NewRecorder()
	mux.ServeHTTP(anonymous, httptest.NewRequestWithContext(ctx, http.MethodGet, origin+offline, nil))
	if anonymous.Code != http.StatusUnauthorized {
		t.Fatalf("offline access without a session: HTTP %d", anonymous.Code)
	}

	const categories = "/api/calendar/categories"
	const home = `{"name":"Home","color":"#336699","common":false,"editors":[]}`
	category := save(send(0, http.MethodPost, categories, key(1), home), http.StatusCreated)
	if again := save(send(0, http.MethodPost, categories, key(1), home), http.StatusCreated); again != category {
		t.Fatalf("replay returned %+v, want %+v", again, category)
	}
	refuse(send(0, http.MethodPost, categories, key(1), strings.Replace(home, "Home", "Work", 1)), http.StatusConflict, "calendar-key-reused")
	if total := count(`SELECT count(*) FROM phara_calendar_categories`); total != 1 {
		t.Fatalf("%d categories after a replay", total)
	}

	const items = "/api/calendar/items"
	itemBody := func(fields string) string { return fmt.Sprintf(`{"categoryId":%d,%s}`, category.ID, fields) }
	single := save(send(0, http.MethodPost, items, "", itemBody(`"title":"Call","startDate":"2027-03-01","endDate":"2027-03-01"`)), http.StatusCreated)
	singlePath := fmt.Sprintf("%s/%d", items, single.ID)
	change := itemBody(`"title":"Call back","startDate":"2027-03-02","endDate":"2027-03-02","version":1`)
	refuse(send(1, http.MethodPut, singlePath, "", change), http.StatusNotFound, "calendar-not-found")
	for range 2 {
		if result := save(send(0, http.MethodPut, singlePath, key(2), change), http.StatusOK); result.Version != 2 {
			t.Fatalf("edit returned version %d", result.Version)
		}
	}
	refuse(send(0, http.MethodPut, singlePath, key(3), change), http.StatusConflict, "calendar-conflict")

	series := save(send(0, http.MethodPost, items, "", itemBody(`"title":"Exercise","startDate":"2027-03-01","endDate":"2027-03-01","timeZone":"UTC","rule":{"frequency":"daily","interval":1,"count":5}`)), http.StatusCreated)
	seriesPath := fmt.Sprintf("%s/%d", items, series.ID)
	complete := func(operation, day string) *httptest.ResponseRecorder {
		return send(0, http.MethodPut, seriesPath+"/completion", operation, fmt.Sprintf(`{"completed":true,"occurrence":"%s","version":1}`, day))
	}
	first := save(complete(key(4), "2027-03-02"), http.StatusOK)
	if again := save(complete(key(4), "2027-03-02"), http.StatusOK); again != first {
		t.Fatalf("replay returned %+v, want %+v", again, first)
	}
	refuse(complete(key(5), "2027-03-02"), http.StatusConflict, "calendar-conflict")
	save(complete(key(6), "2027-03-03"), http.StatusOK)

	one := itemBody(`"title":"Stretch","startDate":"2027-03-04","endDate":"2027-03-04","timeZone":"UTC","scope":"this","occurrence":"2027-03-04","version":1`)
	save(send(0, http.MethodPut, seriesPath, key(7), one), http.StatusOK)
	refuse(send(0, http.MethodPut, seriesPath, key(8), one), http.StatusConflict, "calendar-conflict")
	if total := count(`SELECT count(*) FROM phara_calendar_items WHERE series_id=$1`, series.ID); total != 3 {
		t.Fatalf("%d detached occurrences, want 3", total)
	}

	save(send(0, http.MethodDelete, seriesPath+"?version=1&scope=following&occurrence=2027-03-05", "", ""), http.StatusOK)
	refuse(send(0, http.MethodDelete, seriesPath+"?version=1&scope=all", "", ""), http.StatusConflict, "calendar-conflict")
	save(send(0, http.MethodDelete, seriesPath+"?version=2&scope=all", "", ""), http.StatusOK)
	// The single task and both completed occurrences remain.
	if total := count(`SELECT count(*) FROM phara_calendar_items`); total != 3 {
		t.Fatalf("%d items after deleting the series, want 3", total)
	}
	if total := count(`SELECT count(*) FROM phara_calendar_items WHERE completed_at IS NOT NULL`); total != 2 {
		t.Fatalf("%d completed occurrences, want 2", total)
	}
}
