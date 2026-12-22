package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func verifyTaskCLIReads(t *testing.T, ctx context.Context, db *pgxpool.Pool, mux http.Handler, web func(int, string, string, string) *httptest.ResponseRecorder) {
	t.Helper()
	const space = "/api/spaces/1"
	const other = "/api/spaces/2"
	const cliSearch = "/api/v1/spaces/1/tasks"
	type card struct {
		ID, SpaceID, Version                     int64
		Number, Title, Description, Kind, Status string
		Archived                                 bool
		History                                  []json.RawMessage
	}
	expect := func(rec *httptest.ResponseRecorder, status int, dest any) {
		t.Helper()
		if rec.Code != status {
			t.Fatalf("got HTTP %d, want %d: %s", rec.Code, status, rec.Body)
		}
		if dest != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), dest); err != nil {
				t.Fatal(err)
			}
		}
	}
	create := func(path, title string) card {
		t.Helper()
		var result card
		expect(web(1, http.MethodPost, path+"/tasks", fmt.Sprintf("{\"kind\":\"epic\",\"title\":%q,\"description\":\"Checklist for CLI acceptance.\"}", title)),
			http.StatusCreated, &result)
		return result
	}
	issue := func(account int64, expiration *time.Time) (string, int64) {
		t.Helper()
		var raw [32]byte
		rand.Read(raw[:])
		token := base64.RawURLEncoding.EncodeToString(raw[:])
		hash := sha256.Sum256([]byte(token))
		var id int64
		if err := db.QueryRow(ctx, "INSERT INTO phara_cli_connections (account_id,token_hash,expires_at) VALUES ($1,$2,$3) RETURNING id",
			account, hash[:], expiration).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return token, id
	}
	request := func(token, method, uri string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, method, "http://127.0.0.1:8080"+uri, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	var serviceID int64
	if err := db.QueryRow(ctx, "INSERT INTO phara_accounts(email) VALUES ('task-cli-service@example.test') RETURNING id").Scan(&serviceID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, "INSERT INTO phara_service_accounts(account_id,name) VALUES ($1,'Task CLI');", serviceID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, "INSERT INTO phara_service_space_grants(space_id,account_id,role) VALUES (1,$1,'reader');", serviceID); err != nil {
		t.Fatal(err)
	}
	active, past := time.Now().Add(time.Hour), time.Now().Add(-time.Hour)
	readerToken, _ := issue(3, &active)
	serviceToken, serviceConnection := issue(serviceID, nil)
	expired, _ := issue(3, &past)

	normal := create(space, "CLI acceptance regular")
	archived := create(space, "CLI acceptance archived")
	foreign := create(other, "CLI acceptance in another space")
	expect(web(1, http.MethodPut, fmt.Sprintf("%s/tasks/%d", space, archived.ID), "{\"version\":1,\"archived\":true}"), http.StatusOK, nil)
	normalPath := fmt.Sprintf("/api/v1/tasks/%d", normal.ID)
	archivePath := fmt.Sprintf("/api/v1/tasks/%d", archived.ID)
	query := "?q=" + url.QueryEscape("CLI acceptance")

	for _, token := range []string{"", "not-a-token", expired} {
		expect(request(token, http.MethodGet, cliSearch+query), http.StatusUnauthorized, nil)
		expect(request(token, http.MethodGet, normalPath), http.StatusUnauthorized, nil)
	}
	search := func(token, suffix string) []struct {
		TaskID   int64
		Archived bool
	} { t.Helper(); var matches struct {
		Results []struct {
			TaskID   int64
			Archived bool
		}
	}; expect(request(token, http.MethodGet, cliSearch+suffix), http.StatusOK, &matches); return matches.Results }
	if found := search(readerToken, query); len(found) != 1 || found[0].TaskID != normal.ID || found[0].Archived {
		t.Fatalf("wrong scoped results: %+v", found)
	}
	if found := search(serviceToken, query+"&includeArchived=1"); len(found) != 2 || found[0].TaskID != archived.ID || !found[0].Archived {
		t.Fatalf("wrong archived results for service account: %+v", found)
	}
	if found := search(readerToken, "?q="+strings.ToLower(archived.Number)+"&includeArchived=1"); len(found) != 1 || found[0].TaskID != archived.ID {
		t.Fatalf("exact archived number did not resolve: %+v", found)
	}
	if len(search(readerToken, query+"&offset=1")) != 0 || len(search(readerToken, query+"&completion=completed")) != 0 {
		t.Fatal("offset or completion filter was ignored")
	}
	expect(request(readerToken, http.MethodGet, cliSearch+"?q=x&includeArchived=true"), http.StatusBadRequest, nil)
	expect(request(readerToken, http.MethodGet, "/api/v1/spaces/2/tasks"+query), http.StatusNotFound, nil)
	expect(request(serviceToken, http.MethodGet, fmt.Sprintf("/api/v1/tasks/%d", foreign.ID)), http.StatusNotFound, nil)

	var browser, cli card
	expect(web(2, http.MethodGet, fmt.Sprintf("%s/tasks/%d", space, archived.ID), ""), http.StatusOK, &browser)
	expect(request(readerToken, http.MethodGet, archivePath), http.StatusOK, &cli)
	if !cli.Archived || cli.SpaceID != 1 || cli.Number != browser.Number || cli.Version != browser.Version ||
		cli.Description != browser.Description || cli.Status != browser.Status || cli.Kind != browser.Kind || len(cli.History) != len(browser.History) {
		t.Fatalf("CLI and browser task detail disagree: browser %+v, CLI %+v", browser, cli)
	}
	expect(request(serviceToken, http.MethodHead, normalPath), http.StatusOK, nil)
	var audited int64
	if err := db.QueryRow(ctx, "SELECT count(*) FROM phara_audit_events WHERE action='task.read' AND origin='cli' AND object_id=$1", archived.ID).Scan(&audited); err != nil || audited != 1 {
		t.Fatalf("CLI read audit count = %d (%v)", audited, err)
	}
	expect(web(0, http.MethodDelete, space+"/teams/2", ""), http.StatusOK, nil)
	expect(request(readerToken, http.MethodGet, normalPath), http.StatusNotFound, nil)
	expect(request(readerToken, http.MethodGet, cliSearch+query), http.StatusNotFound, nil)
	expect(request(serviceToken, http.MethodGet, normalPath), http.StatusOK, nil)
	if _, err := db.Exec(ctx, "DELETE FROM phara_cli_connections WHERE id=$1", serviceConnection); err != nil {
		t.Fatal(err)
	}
	expect(request(serviceToken, http.MethodGet, normalPath), http.StatusUnauthorized, nil)
}
