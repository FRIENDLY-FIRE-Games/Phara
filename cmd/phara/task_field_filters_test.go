package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func verifyTaskFieldFilters(t *testing.T, ctx context.Context, db *pgxpool.Pool, request func(int, string, string, string) *httptest.ResponseRecorder) {
	t.Helper()
	var spaceID int64
	if err := db.QueryRow(ctx, `INSERT INTO phara_spaces (name,owner_id) VALUES ('Field filters',1) RETURNING id`).Scan(&spaceID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO phara_space_domains (space_id,domain) VALUES ($1,'example.test')`, spaceID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO phara_space_teams (space_id,team_id,role) VALUES ($1,1,'editor'),($1,2,'reader')`, spaceID); err != nil {
		t.Fatal(err)
	}
	space := fmt.Sprintf("/api/spaces/%d", spaceID)
	tasks, fields, views := space+"/tasks", space+"/task-fields", space+"/task-views"
	type field struct {
		ID, Version      int64
		Type, Kind, Name string
		Position         int
		Archived, Watch  bool
		Multiple         bool
		Options          []struct {
			ID   int64
			Name string
		} `json:",omitempty"`
	}
	type item struct{ ID int64 }
	type condition struct {
		FieldID  int64  `json:"fieldId"`
		Type     string `json:"type"`
		Operator string `json:"operator"`
		Value    string `json:"value,omitempty"`
		ChoiceID int64  `json:"choiceId,omitempty"`
	}
	type page struct {
		Tasks               []item
		Next                *int64
		FieldFilterProblems []struct {
			Index             int
			FieldName, Reason string
		}
	}
	send := func(actor int, method, uri string, body any, status int, dest any) {
		t.Helper()
		var data []byte
		if body != nil {
			var err error
			data, err = json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
		}
		rec := request(actor, method, uri, string(data))
		if rec.Code != status {
			t.Fatalf("%s %s: got HTTP %d, want %d: %s", method, uri, rec.Code, status, rec.Body)
		}
		if dest != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), dest); err != nil {
				t.Fatal(err)
			}
		}
	}
	send(0, http.MethodPut, tasks+"/settings", map[string]any{"code": "FIELDS"}, http.StatusOK, nil)
	createField := func(kind string, position int) field {
		t.Helper()
		input := field{Type: kind, Kind: "task", Name: "Filter " + kind, Position: position, Watch: kind == "employee", Multiple: kind == "employee"}
		if kind == "list" {
			input.Options = append(input.Options, struct {
				ID   int64
				Name string
			}{Name: "First option"})
		}
		var saved field
		send(0, http.MethodPost, fields, input, http.StatusCreated, &saved)
		return saved
	}
	text, date, number := createField("text", 1), createField("date", 2), createField("number", 3)
	checkbox, list, employee := createField("checkbox", 4), createField("list", 5), createField("employee", 6)
	choice := list.Options[0].ID
	entry := func(field field, value any) []map[string]any {
		return []map[string]any{{"id": field.ID, "value": value}}
	}
	create := func(i int, kind string, flag any, matches bool) int64 {
		t.Helper()
		body := map[string]any{"kind": kind, "title": fmt.Sprintf("Field cohort %d", i)}
		if flag != nil {
			body["checkboxValues"] = entry(checkbox, flag)
		}
		if matches {
			body["textValues"] = entry(text, "Готово 100%")
			body["dateValues"] = entry(date, "2026-06-02")
			body["numberValues"] = entry(number, "-12.50")
			body["listValues"] = entry(list, []int64{choice})
			body["employeeValues"] = entry(employee, []int64{2})
		}
		var saved item
		send(1, http.MethodPost, tasks, body, http.StatusCreated, &saved)
		return saved.ID
	}
	var wanted []int64
	for i := 0; i < 51; i++ {
		wanted = append(wanted, create(i, "task", "false", true))
	}
	empty := create(51, "task", nil, false)
	create(52, "task", "true", false)
	create(53, "epic", nil, false)
	combined := []condition{
		{FieldID: text.ID, Type: text.Type, Operator: "contains", Value: "готово 100%"},
		{FieldID: date.ID, Type: date.Type, Operator: "lte", Value: "2026-06-02"},
		{FieldID: number.ID, Type: number.Type, Operator: "eq", Value: "-12.5"},
		{FieldID: checkbox.ID, Type: checkbox.Type, Operator: "eq", Value: "false"},
		{FieldID: list.ID, Type: list.Type, Operator: "has", ChoiceID: choice},
		{FieldID: employee.ID, Type: employee.Type, Operator: "has", ChoiceID: 2},
	}
	query := func(conditions []condition) string {
		t.Helper()
		data, err := json.Marshal(conditions)
		if err != nil {
			t.Fatal(err)
		}
		return "?q=Field+cohort&completion=open&fieldFilters=" + url.QueryEscape(string(data))
	}
	ids := func(items []item) []int64 {
		result := make([]int64, 0, len(items))
		for _, item := range items {
			result = append(result, item.ID)
		}
		return result
	}
	gets := func(search string) page {
		t.Helper()
		var result page
		send(2, http.MethodGet, tasks+search, nil, http.StatusOK, &result)
		return result
	}
	search := query(combined)
	first := gets(search)
	if len(first.Tasks) != 50 || first.Next == nil || len(first.FieldFilterProblems) != 0 {
		t.Fatalf("unexpected first page: %+v", first)
	}
	second := gets(search + fmt.Sprintf("&before=%d", *first.Next))
	all := ids(append(first.Tasks, second.Tasks...))
	slices.Sort(all)
	if second.Next != nil || !slices.Equal(all, wanted) {
		t.Fatalf("paginated result = %v, want %v", all, wanted)
	}
	if got := ids(gets(query([]condition{{FieldID: checkbox.ID, Type: checkbox.Type, Operator: "empty"}})).Tasks); !slices.Equal(got, []int64{empty}) {
		t.Fatalf("empty checkbox matched %v, want only %d", got, empty)
	}
	var preview struct{ Items []item }
	bulk := map[string]any{"all": true, "action": map[string]any{"kind": "checkbox", "id": checkbox.ID, "value": "true"}}
	send(1, http.MethodPost, tasks+"/bulk/preview"+search+"&mine=watching", bulk, http.StatusOK, &preview)
	selected := ids(preview.Items)
	slices.Sort(selected)
	if !slices.Equal(selected, wanted) {
		t.Fatalf("bulk preview selected %v, want %v", selected, wanted)
	}

	view := func(name string, shared bool, filters []condition) map[string]any {
		return map[string]any{"name": name, "shared": shared, "settings": map[string]any{"layout": "board", "fieldFilters": filters}}
	}
	send(0, http.MethodPost, views, view("Shared filters", true, combined), http.StatusOK, nil)
	list.Archived = true
	send(0, http.MethodPut, fmt.Sprintf("%s/%d", fields, list.ID), list, http.StatusOK, nil)
	broken := gets(search)
	if len(broken.Tasks) != 0 || broken.Next != nil || len(broken.FieldFilterProblems) != 1 ||
		broken.FieldFilterProblems[0].Index != 4 || broken.FieldFilterProblems[0].Reason != "archived" || broken.FieldFilterProblems[0].FieldName != list.Name {
		t.Fatalf("saved filter did not report the archived condition: %+v", broken)
	}
	var rejected struct{ Error string }
	send(1, http.MethodPost, tasks+"/bulk/preview"+search, bulk, http.StatusBadRequest, &rejected)
	if rejected.Error != "task-field-filter-unavailable" {
		t.Fatalf("unexpected bulk preview error: %s", rejected.Error)
	}
	repaired := append(slices.Clone(combined[:4]), combined[5])
	send(2, http.MethodPost, views, view("Personal filters", false, repaired), http.StatusOK, nil)
	var catalog struct {
		Views []struct {
			Name     string
			Settings struct{ FieldFilters []condition }
		}
	}
	send(2, http.MethodGet, views, nil, http.StatusOK, &catalog)
	if len(catalog.Views) != 2 {
		t.Fatalf("unexpected view catalog: %+v", catalog)
	}
	for _, saved := range catalog.Views {
		want := combined
		if saved.Name == "Personal filters" {
			want = repaired
		}
		if !slices.Equal(saved.Settings.FieldFilters, want) {
			t.Fatalf("view %q lost its conditions: %+v", saved.Name, saved.Settings.FieldFilters)
		}
	}

	// Give the second actor edit access without changing the first actor's grant.
	send(0, http.MethodPut, space+"/teams/2", map[string]string{"role": "editor"}, http.StatusOK, nil)
	var card item
	send(2, http.MethodPost, tasks, map[string]any{"title": "Employee observation", "employeeValues": entry(employee, []int64{2, 3})}, http.StatusCreated, &card)
	task := fmt.Sprintf("%s/%d", tasks, card.ID)
	type detail struct {
		Watching, WatchingManually, NotificationsMuted bool
		EmployeeValues                                 []struct{ Value []int64 }
		History                                        []struct {
			EmployeeChanges []struct {
				From, To *string
				Reason   string
			}
		}
	}
	read := func() detail {
		t.Helper()
		var result detail
		send(1, http.MethodGet, task, nil, http.StatusOK, &result)
		return result
	}
	if got := read(); !got.Watching || got.WatchingManually {
		t.Fatalf("employee field alone did not establish observation: %+v", got)
	}
	watch := func(on bool) {
		send(1, http.MethodPut, task+"/watch", map[string]bool{"watching": on}, http.StatusOK, nil)
	}
	comment := func(key string) {
		send(2, http.MethodPost, task+"/comments", map[string]string{"requestId": key, "body": key}, http.StatusOK, nil)
	}
	notifications := func() int {
		t.Helper()
		var inbox struct {
			Notifications []struct {
				TaskID int64
				Kind   string
			}
		}
		send(1, http.MethodGet, "/api/task-notifications", nil, http.StatusOK, &inbox)
		count := 0
		for _, n := range inbox.Notifications {
			if n.TaskID == card.ID && n.Kind == "comment" {
				count++
			}
		}
		return count
	}
	watch(true)
	comment("two-watch-reasons")
	if got := notifications(); got != 1 {
		t.Fatalf("manual and employee observation produced %d comment notifications, want 1", got)
	}
	watch(false)
	send(1, http.MethodPut, task+"/notifications", map[string]bool{"muted": true}, http.StatusOK, nil)
	comment("muted-field-watcher")
	if got := read(); !got.Watching || got.WatchingManually || !got.NotificationsMuted || notifications() != 1 {
		t.Fatalf("mute changed observation or did not suppress the notification: %+v", got)
	}
	send(1, http.MethodPut, task+"/notifications", map[string]bool{"muted": false}, http.StatusOK, nil)
	comment("field-observation-resumed")
	if got := notifications(); got != 2 {
		t.Fatalf("field observer after unmute has %d notifications, want 2", got)
	}
	send(0, http.MethodPut, space+"/teams/1", map[string]string{"role": "reader"}, http.StatusOK, nil)
	got := read()
	if got.Watching || got.WatchingManually || !slices.Equal(got.EmployeeValues[0].Value, []int64{3}) {
		t.Fatalf("loss of edit access did not remove only the affected employee and their observation: %+v", got)
	}
	changes := got.History[0].EmployeeChanges
	if len(changes) != 1 || changes[0].Reason != "edit-access-revoked" || changes[0].From == nil || *changes[0].From != "editor@example.test, reader@example.test" ||
		changes[0].To == nil || *changes[0].To != "reader@example.test" {
		t.Fatalf("missing employee change history after edit access revocation: %+v", changes)
	}
	comment("after-losing-edit-access")
	if got := notifications(); got != 2 {
		t.Fatalf("former field observer has %d notifications, want 2", got)
	}
}
