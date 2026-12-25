package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func verifyTaskTimeline(t *testing.T, ctx context.Context, db *pgxpool.Pool, request func(int, string, string, string) *httptest.ResponseRecorder) {
	t.Helper()
	var space int64
	if err := db.QueryRow(ctx, `INSERT INTO phara_spaces(name,owner_id) VALUES('Timeline fixture',1) RETURNING id`).Scan(&space); err != nil {
		t.Fatal(err)
	}
	for index, role := range []string{"editor", "reader"} {
		var team int64
		if err := db.QueryRow(ctx, `INSERT INTO phara_teams(name) VALUES($1) RETURNING id`, "Timeline "+role).Scan(&team); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO phara_team_members(team_id,account_id) VALUES($1,$2)`, team, index+2); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO phara_space_teams(space_id,team_id,role) VALUES($1,$2,$3)`, space, team, role); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(ctx, `INSERT INTO phara_space_domains(space_id,domain) VALUES($1,'example.test')`, space); err != nil {
		t.Fatal(err)
	}
	base := fmt.Sprintf("/api/spaces/%d/tasks", space)
	send := func(actor int, method, path, body string, status int, result any) {
		t.Helper()
		resp := request(actor, method, path, body)
		if resp.Code != status {
			t.Fatalf("%s %s: %d want %d: %s", method, path, resp.Code, status, resp.Body)
		}
		if result != nil {
			if err := json.Unmarshal(resp.Body.Bytes(), result); err != nil {
				t.Fatal(err)
			}
		}
	}
	send(0, http.MethodPut, base+"/settings", `{"code":"TIME"}`, 200, nil)
	type rangeValue struct{ Start, End *string }
	type card struct {
		ID, Version int64
		DueDate     *string
		DateValues  []struct {
			ID    int64
			Value *string
		}
		History []struct {
			TimelineChange *struct{ From, To rangeValue }
		}
	}
	create := func(title, kind string, parent int64) card {
		var result card
		send(1, http.MethodPost, base, fmt.Sprintf(`{"title":%q,"kind":%q,"parentId":%d}`, title, kind, parent), 201, &result)
		return result
	}
	epic := create("Timeline parent", "epic", 0)
	child := create("Timeline child unique", "task", epic.ID)
	sub := create("Timeline nested", "subtask", child.ID)
	other := create("Timeline second", "task", epic.ID)
	path := func(c card) string { return fmt.Sprintf("%s/%d", base, c.ID) }
	set := func(actor int, c card, start, end string, version int64, status int) card {
		var result card
		send(actor, http.MethodPut, path(c)+"/timeline", fmt.Sprintf(`{"version":%d,"start":%q,"end":%q}`, version, start, end), status, &result)
		return result
	}
	send(3, http.MethodGet, base+"/timeline", "", 404, nil)
	set(2, epic, "2030-01-03", "2030-01-10", 1, 403)
	set(1, epic, "2030-02-29", "2030-03-01", 1, 400)
	set(1, epic, "2030-01-10", "2030-01-03", 1, 400)
	send(1, http.MethodPut, path(epic)+"/timeline", `{"version":1}`, 400, nil)
	epic = set(1, epic, "2030-01-03", "2030-01-10", 1, 200)
	if epic.DueDate == nil || *epic.DueDate != "2030-01-10" || epic.Version != 2 {
		t.Fatalf("fallback dates: %+v", epic)
	}
	set(1, epic, "2030-01-04", "2030-01-11", 1, 409)
	var same card
	send(1, http.MethodPut, path(epic)+"/timeline", `{"version":2,"start":"2030-01-03","end":"2030-01-10"}`, 200, &same)
	if same.Version != 2 {
		t.Fatal("no-op incremented task version")
	}
	var deadline struct{ ID int64 }
	send(0, http.MethodPost, fmt.Sprintf("/api/spaces/%d/task-date-fields", space), `{"kind":"task","name":"Delivery","position":1,"deadline":true,"required":true}`, 201, &deadline)
	child = set(1, child, "2030-01-12", "2030-01-15", 1, 200)
	var detail card
	send(2, http.MethodGet, path(child), "", 200, &detail)
	if detail.DueDate == nil || *detail.DueDate != "2030-01-15" || len(detail.DateValues) != 1 || detail.DateValues[0].ID != deadline.ID || detail.DateValues[0].Value == nil || *detail.DateValues[0].Value != "2030-01-15" || len(detail.History) == 0 || detail.History[0].TimelineChange == nil {
		t.Fatalf("deadline and history wrong: %+v", detail)
	}
	send(1, http.MethodPut, path(child)+"/timeline", fmt.Sprintf(`{"version":%d,"clear":true,"start":null,"end":null}`, child.Version), 400, nil)
	send(1, http.MethodPut, path(child), fmt.Sprintf(`{"version":%d,"dateValues":[{"id":%d,"value":"2030-01-11"}]}`, child.Version, deadline.ID), 400, nil)
	sub = set(1, sub, "2030-01-14", "2030-01-14", 1, 200)
	send(1, http.MethodPut, path(epic)+"/dependencies", fmt.Sprintf(`{"version":2,"taskId":%d,"direction":"blocks","linked":true}`, child.ID), 200, &epic)
	send(1, http.MethodPut, path(epic)+"/dependencies", fmt.Sprintf(`{"version":%d,"taskId":%d,"direction":"blocks","linked":true}`, epic.Version, sub.ID), 200, &epic)
	type row struct {
		ID         int64
		ParentID   *int64
		Context    bool
		Start, End *string
	}
	type page struct {
		Tasks    []row
		Edges    []struct{ From, To int64 }
		Writable bool
		Today    string
	}
	var list page
	send(2, http.MethodGet, base+"/timeline?q=Timeline%20child%20unique", "", 200, &list)
	if list.Writable || len(list.Tasks) != 2 || len(list.Edges) < 2 || list.Today == "" {
		t.Fatalf("unexpected filtered hierarchy: %+v", list)
	}
	foundParent, foundChild := false, false
	for _, item := range list.Tasks {
		if item.ID == epic.ID && item.Context {
			foundParent = true
		}
		if item.ID == child.ID && !item.Context && item.ParentID != nil && *item.ParentID == epic.ID && item.Start != nil && *item.Start == "2030-01-12" {
			foundChild = true
		}
	}
	if !foundParent || !foundChild {
		t.Fatalf("parent/child context missing: %+v", list)
	}
	send(1, http.MethodPut, path(epic)+"/dependencies", fmt.Sprintf(`{"version":%d,"taskId":%d,"direction":"blocks","linked":false}`, epic.Version, child.ID), 200, &epic)
	send(1, http.MethodPut, path(epic)+"/timeline", fmt.Sprintf(`{"version":%d,"clear":true,"start":null,"end":null}`, epic.Version), 200, &epic)
	if epic.DueDate != nil {
		t.Fatal("clearing fallback retained due date")
	}
	send(1, http.MethodPut, path(other), `{"version":1,"archived":true}`, 200, &other)
	set(1, other, "2030-01-04", "2030-01-05", other.Version, 409)
}
