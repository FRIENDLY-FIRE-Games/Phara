package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http/httptest"
	"slices"
	"testing"
)

func verifyTaskBoardFields(t *testing.T, ctx context.Context, db *pgxpool.Pool, request func(int, string, string, string) *httptest.ResponseRecorder) {
	t.Helper()
	var space int64
	if err := db.QueryRow(ctx, `INSERT INTO phara_spaces(name,owner_id) VALUES('Board fields fixture',1) RETURNING id`).Scan(&space); err != nil {
		t.Fatal(err)
	}
	for i, role := range []string{"editor", "reader"} {
		var team int64
		if err := db.QueryRow(ctx, `INSERT INTO phara_teams(name) VALUES($1) RETURNING id`, "Board fields "+role).Scan(&team); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO phara_team_members(team_id,account_id) VALUES($1,$2)`, team, i+2); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO phara_space_teams(space_id,team_id,role) VALUES($1,$2,$3)`, space, team, role); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(ctx, `INSERT INTO phara_space_domains(space_id,domain) VALUES($1,'example.test')`, space); err != nil {
		t.Fatal(err)
	}
	base := fmt.Sprintf("/api/spaces/%d", space)
	tasks := base + "/tasks"
	settings := base + "/task-board-fields"
	send := func(actor int, method, path string, body any, status int, out any) {
		t.Helper()
		var bytes []byte
		if body != nil {
			var err error
			bytes, err = json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
		}
		rec := request(actor, method, path, string(bytes))
		if rec.Code != status {
			t.Fatalf("%s %s actor %d: %d want %d %s", method, path, actor, rec.Code, status, rec.Body)
		}
		if out != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	send(0, "PUT", tasks+"/settings", map[string]any{"code": "BOARD"}, 200, nil)
	type field struct {
		ID      int64
		Options []struct{ ID int64 }
	}
	types := []string{"text", "number", "date", "checkbox", "list", "employee"}
	fields := map[string]field{}
	for i, typ := range types {
		item := map[string]any{"type": typ, "kind": "task", "name": "Board " + typ, "position": i + 1, "required": typ == "text"}
		if typ == "list" {
			item["name"] = "Priority"
			item["options"] = []map[string]any{{"name": "High"}}
		}
		var made field
		send(0, "POST", base+"/task-fields", item, 201, &made)
		fields[typ] = made
	}
	type layout struct {
		Fields  []string
		Version int64
	}
	var initial layout
	send(2, "GET", settings, nil, 200, &initial)
	if initial.Version != 0 || !slices.Contains(initial.Fields, fmt.Sprintf("field:%d", fields["list"].ID)) {
		t.Fatalf("default layout: %+v", initial)
	}
	wanted := []string{"number", "kind", "parent", "assignee", "description", "timelineStart", "dueDate", "author"}
	for _, typ := range types {
		wanted = append(wanted, fmt.Sprintf("field:%d", fields[typ].ID))
	}
	input := layout{wanted, 0}
	send(3, "GET", settings, nil, 404, nil)
	send(1, "PUT", settings, input, 403, nil)
	send(2, "PUT", settings, input, 403, nil)
	send(0, "PUT", settings, layout{[]string{"number", "number"}, 0}, 400, nil)
	send(0, "PUT", settings, layout{[]string{"field:99999999"}, 0}, 400, nil)
	var saved layout
	send(0, "PUT", settings, input, 200, &saved)
	if saved.Version != 1 || !slices.Equal(saved.Fields, wanted) {
		t.Fatalf("layout saved: %+v", saved)
	}
	send(0, "PUT", settings, input, 409, nil)
	var read layout
	send(2, "GET", settings, nil, 200, &read)
	if !slices.Equal(read.Fields, wanted) {
		t.Fatalf("layout not shared: %+v", read)
	}
	type card struct {
		ID, Version int64
		AssigneeID  *int64
		DueDate     *string
	}
	var epic, child card
	send(1, "POST", tasks, map[string]any{"title": "Parent", "kind": "epic"}, 201, &epic)
	val := func(typ string, value any) []map[string]any {
		return []map[string]any{{"id": fields[typ].ID, "value": value}}
	}
	body := map[string]any{"title": "Board card", "parentId": epic.ID, "assigneeId": int64(2), "description": "Visible description", "timelineStart": "2030-01-01", "timelineEnd": "2030-01-05",
		"textValues": val("text", "Required text"), "numberValues": val("number", "3.5"), "dateValues": val("date", "2030-01-03"), "checkboxValues": val("checkbox", "true"), "listValues": val("list", []int64{fields["list"].Options[0].ID}), "employeeValues": val("employee", []int64{2})}
	send(1, "POST", tasks, map[string]any{"title": "Missing required"}, 400, nil)
	body["assigneeId"] = int64(3)
	send(1, "POST", tasks, body, 400, nil)
	body["assigneeId"] = int64(2)
	send(1, "POST", tasks, body, 201, &child)
	if child.AssigneeID == nil || *child.AssigneeID != 2 || child.DueDate == nil || *child.DueDate != "2030-01-05" {
		t.Fatalf("inline creation: %+v", child)
	}
	type boardCard struct {
		ID, Version                                          int64
		Description                                          string
		TimelineStart                                        *string
		Parent                                               *struct{ ID int64 }
		DateValues, TextValues, NumberValues, CheckboxValues []struct {
			ID    int64
			Value *string
		}
		ListValues, EmployeeValues []struct {
			ID    int64
			Value []int64
		}
	}
	var page struct {
		Board *struct {
			Fields    []string
			Assignees []struct{ ID int64 }
			Cards     []boardCard
		}
	}
	send(2, "GET", tasks+"?board=1", nil, 200, &page)
	if page.Board == nil || len(page.Board.Assignees) != 0 || !slices.Equal(page.Board.Fields, wanted) {
		t.Fatalf("reader settings: %+v", page.Board)
	}
	var found *boardCard
	for i := range page.Board.Cards {
		if page.Board.Cards[i].ID == child.ID {
			found = &page.Board.Cards[i]
		}
	}
	if found == nil || found.Parent == nil || found.Parent.ID != epic.ID || found.Description != "Visible description" || found.TimelineStart == nil || *found.TimelineStart != "2030-01-01" ||
		len(found.DateValues) != 1 || len(found.TextValues) != 1 || len(found.NumberValues) != 1 || len(found.CheckboxValues) != 1 || len(found.ListValues) != 1 || len(found.EmployeeValues) != 1 {
		t.Fatalf("enriched card: %+v", found)
	}
	send(1, "GET", tasks+"?board=1", nil, 200, &page)
	if len(page.Board.Assignees) != 1 || page.Board.Assignees[0].ID != 2 {
		t.Fatalf("assignee choices: %+v", page.Board.Assignees)
	}
	target := fmt.Sprintf("%s/%d", tasks, child.ID)
	patch := map[string]any{"version": child.Version, "numberValues": val("number", "8.5")}
	send(2, "PUT", target, patch, 403, nil)
	send(1, "PUT", target, patch, 200, nil)
	send(1, "PUT", target, patch, 409, nil)
	send(0, "PUT", settings, layout{[]string{"number"}, 1}, 200, nil)
	send(1, "GET", tasks+"?board=1", nil, 200, &page)
	for _, x := range page.Board.Cards {
		if x.Description != "" || len(x.NumberValues) != 0 || len(x.TextValues) != 0 {
			t.Fatalf("unselected data sent: %+v", x)
		}
	}
	var plain map[string]any
	send(1, "GET", tasks, nil, 200, &plain)
	if _, exists := plain["board"]; exists {
		t.Fatal("ordinary task list unexpectedly contains board extras")
	}
}
