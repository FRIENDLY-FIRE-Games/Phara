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
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func verifyTaskCLIWrites(t *testing.T, ctx context.Context, db *pgxpool.Pool, mux http.Handler, web func(int, string, string, string) *httptest.ResponseRecorder) {
	t.Helper()
	var spaceID int64
	if err := db.QueryRow(ctx, "INSERT INTO phara_spaces(name,owner_id) VALUES ('CLI writes',1) RETURNING id").Scan(&spaceID); err != nil {
		t.Fatal(err)
	}
	scope := fmt.Sprintf("/api/spaces/%d", spaceID)
	createPath := fmt.Sprintf("/api/v1/spaces/%d/tasks", spaceID)
	type task struct {
		ID, Version, StatusID, SpaceID int64
		Title, Description             string
		AssigneeID, ParentID           *int64
		ActiveBlockers                 []struct{ ID int64 }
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
	issue := func(account int64) string {
		t.Helper()
		var raw [32]byte
		rand.Read(raw[:])
		token := base64.RawURLEncoding.EncodeToString(raw[:])
		hash := sha256.Sum256([]byte(token))
		if _, err := db.Exec(ctx, "INSERT INTO phara_cli_connections (account_id,token_hash,expires_at) VALUES ($1,$2,now()+interval '1 hour')",
			account, hash[:]); err != nil {
			t.Fatal(err)
		}
		return token
	}
	editor, reader := issue(2), issue(3)
	request := func(token, method, uri, key, data string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(ctx, method, "http://127.0.0.1:8080"+uri, strings.NewReader(data))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		req.Header.Set("Content-Type", "application/json")
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	path := func(id int64) string { return fmt.Sprintf("/api/v1/tasks/%d", id) }
	read := func(id int64) task {
		t.Helper()
		var result task
		expect(request(editor, http.MethodGet, path(id), "", ""), http.StatusOK, &result)
		return result
	}
	link := func(source, target, version int64, kind string, linked bool, status int) task {
		t.Helper()
		var result task
		data := fmt.Sprintf("{\"version\":%d,\"targetId\":%d,\"kind\":%q,\"linked\":%t}", version, target, kind, linked)
		rec := request(editor, http.MethodPost, path(source)+"/links", "", data)
		if status == http.StatusOK {
			expect(rec, status, &result)
		} else {
			expect(rec, status, nil)
		}
		return result
	}
	expect(web(0, http.MethodPut, scope+"/domains", "{\"domains\":[\"example.test\"]}"), http.StatusOK, nil)
	expect(web(0, http.MethodPut, scope+"/teams/1", "{\"role\":\"editor\"}"), http.StatusOK, nil)
	expect(web(0, http.MethodPut, scope+"/teams/2", "{\"role\":\"reader\"}"), http.StatusOK, nil)
	expect(web(0, http.MethodPut, scope+"/tasks/settings", "{\"code\":\"CLIW\"}"), http.StatusOK, nil)
	var field struct{ ID int64 }
	expect(web(0, http.MethodPost, scope+"/task-fields", "{\"type\":\"text\",\"kind\":\"task\",\"name\":\"Criteria\",\"position\":1,\"required\":true}"), http.StatusCreated, &field)

	const key = "task-create-acceptance"
	const noFields = "{\"title\":\"Create from terminal\"}"
	expect(request("", http.MethodPost, createPath, key, noFields), http.StatusUnauthorized, nil)
	expect(request(reader, http.MethodPost, createPath, key, noFields), http.StatusForbidden, nil)
	expect(request(editor, http.MethodPost, createPath, key, noFields), http.StatusBadRequest, nil)
	const description = "Preserve the accepted scope."
	payload := fmt.Sprintf("{\"title\":\"Create from terminal\",\"description\":%q,\"textValues\":[{\"id\":%d,\"value\":\"Tested\"}]}", description, field.ID)
	responses := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() { responses <- request(editor, http.MethodPost, createPath, key, payload) }()
	}
	var created task
	newCount := 0
	for range 2 {
		rec := <-responses
		var candidate task
		if rec.Code == http.StatusCreated {
			newCount++
			expect(rec, http.StatusCreated, &candidate)
		} else {
			expect(rec, http.StatusOK, &candidate)
		}
		if created.ID != 0 && created.ID != candidate.ID {
			t.Fatal("parallel retry created a second card")
		}
		created = candidate
	}
	if newCount != 1 || created.SpaceID != spaceID || created.Version != 1 {
		t.Fatalf("invalid result of parallel creation: %+v (%d new response(s))", created, newCount)
	}
	conflict := request(editor, http.MethodPost, createPath, key, strings.Replace(payload, "Create from terminal", "Different card", 1))
	expect(conflict, http.StatusConflict, nil)
	if !strings.Contains(conflict.Body.String(), "task-request-key-conflict") {
		t.Fatalf("wrong idempotency conflict response: %s", conflict.Body)
	}

	var epic, blocker task
	expect(request(editor, http.MethodPost, createPath, "", "{\"title\":\"Parent epic\",\"kind\":\"epic\"}"), http.StatusCreated, &epic)
	expect(request(editor, http.MethodPost, createPath, "", "{\"title\":\"Active blocker\",\"kind\":\"epic\"}"), http.StatusCreated, &blocker)
	expect(request(reader, http.MethodPatch, path(created.ID), "", "{\"version\":1,\"title\":\"Reader edit\"}"), http.StatusForbidden, nil)
	var updated task
	expect(request(editor, http.MethodPatch, path(created.ID), "", "{\"version\":1,\"title\":\"Updated by CLI\",\"assigneeId\":2}"), http.StatusOK, &updated)
	expect(request(editor, http.MethodPatch, path(created.ID), "", "{\"version\":1,\"description\":\"Stale edit\"}"), http.StatusConflict, nil)
	if after := read(created.ID); after.Version != 2 || after.Description != description || after.AssigneeID == nil || *after.AssigneeID != 2 {
		t.Fatalf("patch or failed version check corrupted the task: %+v", after)
	}

	var document int64
	if err := db.QueryRow(ctx, "INSERT INTO phara_documents(space_id,version) VALUES ($1,1) RETURNING id", spaceID).Scan(&document); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, "INSERT INTO phara_document_versions(document_id,version,title,body,author_id) VALUES ($1,1,'Runbook',$2,1)",
		document, []byte("{\"type\":\"doc\",\"content\":[]}")); err != nil {
		t.Fatal(err)
	}
	updated = link(updated.ID, document, updated.Version, "document", true, http.StatusOK)
	updated = link(updated.ID, document, updated.Version, "document", false, http.StatusOK)
	updated = link(updated.ID, epic.ID, updated.Version, "parent", true, http.StatusOK)
	if updated.ParentID == nil || *updated.ParentID != epic.ID {
		t.Fatal("missing parent link")
	}
	link(updated.ID, blocker.ID, updated.Version, "parent", false, http.StatusBadRequest)
	updated = link(updated.ID, epic.ID, updated.Version, "parent", false, http.StatusOK)
	updated = link(updated.ID, blocker.ID, updated.Version, "blockedBy", true, http.StatusOK)
	link(blocker.ID, updated.ID, read(blocker.ID).Version, "blockedBy", true, http.StatusConflict)

	var workflow struct {
		Version  int64
		Statuses []struct {
			ID               int64
			Start, Completed bool
		}
	}
	expect(web(0, http.MethodGet, scope+"/tasks/transitions", ""), http.StatusOK, &workflow)
	var review, done int64
	for _, status := range workflow.Statuses {
		switch {
		case status.Completed:
			done = status.ID
		case !status.Start && review == 0:
			review = status.ID
		}
	}
	if review == 0 || done == 0 {
		t.Fatal("missing standard statuses")
	}
	rules := fmt.Sprintf("{\"version\":%d,\"restricted\":true,\"transitions\":[{\"from\":%d,\"to\":%d}]}",
		workflow.Version, created.StatusID, review)
	expect(web(0, http.MethodPut, scope+"/tasks/transitions", rules), http.StatusOK, nil)
	transition := func(target int64) *httptest.ResponseRecorder {
		return request(editor, http.MethodPost, path(updated.ID)+"/transitions", "", fmt.Sprintf("{\"version\":%d,\"statusId\":%d}", updated.Version, target))
	}
	expect(transition(done), http.StatusConflict, nil)
	expect(transition(review), http.StatusOK, &updated)
	if updated.StatusID != review || len(updated.ActiveBlockers) != 1 || updated.ActiveBlockers[0].ID != blocker.ID {
		t.Fatalf("wrong transition result or missing warning: %+v", updated)
	}
	updated = link(updated.ID, blocker.ID, updated.Version, "blockedBy", false, http.StatusOK)
	var audited int64
	if err := db.QueryRow(ctx, "SELECT count(*) FROM phara_audit_events WHERE action='task.create' AND origin='cli' AND object_id=$1", updated.ID).Scan(&audited); err != nil || audited != 1 {
		t.Fatalf("expected one creation audit for both retry responses, got %d (%v)", audited, err)
	}
	expect(web(0, http.MethodDelete, scope+"/teams/1", ""), http.StatusOK, nil)
	expect(request(editor, http.MethodPatch, path(updated.ID), "", fmt.Sprintf("{\"version\":%d,\"title\":\"Revoked\"}", updated.Version)), http.StatusNotFound, nil)
	expect(request(editor, http.MethodPost, createPath, key, payload), http.StatusNotFound, nil)
}
