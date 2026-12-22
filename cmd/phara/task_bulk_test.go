package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func verifyTaskBulk(t *testing.T, ctx context.Context, db *pgxpool.Pool, request func(int, string, string, string) *httptest.ResponseRecorder) {
	var spaceID int64
	if err := db.QueryRow(ctx, `INSERT INTO phara_spaces (name,owner_id) VALUES ('Bulk operations',1) RETURNING id`).Scan(&spaceID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO phara_space_domains (space_id,domain) VALUES ($1,'example.test')`, spaceID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO phara_space_teams (space_id,team_id,role) VALUES ($1,1,'editor'),($1,2,'reader')`, spaceID); err != nil {
		t.Fatal(err)
	}
	space := fmt.Sprintf("/api/spaces/%d", spaceID)
	tasks, bulk := space+"/tasks", space+"/tasks/bulk"
	type card struct {
		ID, Version, StatusID int64
		Archived              bool
		AssigneeID            *int64
		History               []json.RawMessage
		TextValues            []struct{ Value *string }
		DateValues            []struct{ Value *string }
		CheckboxValues        []struct{ Value *string }
		ListValues            []struct{ Value []int64 }
		EmployeeValues        []struct{ Value []int64 }
	}
	type run struct {
		ID       int64
		Revision string
		Items    []struct {
			ID      int64
			Outcome *string
		}
	}
	type progress struct {
		Next    *int64
		Outcome string
	}

	send := func(actor int, method, uri string, body any, status int, dest any) {
		t.Helper()
		var encoded []byte
		if body != nil {
			var err error
			encoded, err = json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
		}
		rec := request(actor, method, uri, string(encoded))
		if rec.Code != status {
			t.Fatalf("%s %s: got HTTP %d, want %d: %s", method, uri, rec.Code, status, rec.Body)
		}
		if dest != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), dest); err != nil {
				t.Fatal(err)
			}
		}
	}

	cardPath := func(id int64) string { return fmt.Sprintf("%s/%d", tasks, id) }
	create := func(title, kind string, parentID int64) card {
		t.Helper()
		var result card
		send(1, http.MethodPost, tasks, map[string]any{"title": title, "kind": kind, "parentId": parentID}, http.StatusCreated, &result)
		return result
	}
	read := func(id int64) card {
		t.Helper()
		var result card
		send(2, http.MethodGet, cardPath(id), nil, http.StatusOK, &result)
		return result
	}
	runPath := func(draft run) string { return fmt.Sprintf("%s/%d", bulk, draft.ID) }
	confirm := func(draft run) progress {
		t.Helper()
		var step progress
		send(1, http.MethodPost, runPath(draft)+"/confirm", map[string]any{"revision": draft.Revision}, http.StatusOK, &step)
		return step
	}
	step := func(draft run, id int64) progress {
		t.Helper()
		var result progress
		send(1, http.MethodPost, runPath(draft)+"/next", map[string]any{"revision": draft.Revision, "taskId": id}, http.StatusOK, &result)
		return result
	}
	finish := func(draft run) {
		t.Helper()
		for result := confirm(draft); result.Next != nil; result = step(draft, *result.Next) {
		}
	}
	latest := func(actor int) *run {
		t.Helper()
		var result struct{ Run *run }
		send(actor, http.MethodGet, bulk, nil, http.StatusOK, &result)
		return result.Run
	}
	outcome := func(result run, id int64) string {
		t.Helper()
		for _, item := range result.Items {
			if item.ID == id {
				if item.Outcome == nil {
					return ""
				}
				return *item.Outcome
			}
		}
		return "missing"
	}
	preview := func(search string, body map[string]any) run {
		t.Helper()
		var result run
		send(1, http.MethodPost, bulk+"/preview"+search, body, http.StatusOK, &result)
		if result.ID == 0 || result.Revision == "" {
			t.Fatalf("preview has no confirmation token: %+v", result)
		}
		return result
	}
	selected := func(ids []int64, kind string, target int64, value *string) run {
		t.Helper()
		return preview("", map[string]any{"ids": ids, "action": map[string]any{"kind": kind, "id": target, "value": value}})
	}

	send(0, http.MethodPut, tasks+"/settings", map[string]any{"code": "BULK"}, http.StatusOK, nil)
	first := create("Bulk filter first", "task", 0)
	conflict := create("Bulk filter conflict", "task", 0)
	forbidden := create("Bulk filter forbidden", "task", 0)
	unchanged := create("Bulk filter unchanged", "task", 0)
	excluded := create("Unrelated title", "task", 0)
	var workingID, reviewID int64
	if err := db.QueryRow(ctx, `SELECT id FROM phara_task_statuses WHERE space_id=$1 ORDER BY position OFFSET 1 LIMIT 1`, spaceID).Scan(&workingID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT id FROM phara_task_statuses WHERE space_id=$1 ORDER BY position OFFSET 2 LIMIT 1`, spaceID).Scan(&reviewID); err != nil {
		t.Fatal(err)
	}
	send(1, http.MethodPut, cardPath(forbidden.ID), map[string]any{"statusId": reviewID, "version": 1}, http.StatusOK, nil)
	send(1, http.MethodPut, cardPath(unchanged.ID), map[string]any{"statusId": workingID, "version": 1}, http.StatusOK, nil)
	send(0, http.MethodPut, tasks+"/transitions", map[string]any{"version": 1, "restricted": true,
		"transitions": []map[string]int64{{"from": first.StatusID, "to": workingID}}}, http.StatusOK, nil)

	for i := 0; i < 50; i++ {
		create(fmt.Sprintf("Bulk filter item %d", i), "task", 0)
	}
	const search = "?q=Bulk+filter&completion=open&assignee=unassigned"
	var page struct {
		Tasks []card
		Next  *int64
	}
	send(1, http.MethodGet, tasks+search, nil, http.StatusOK, &page)
	if len(page.Tasks) != 50 || page.Next == nil {
		t.Fatalf("invalid fixture page: %d rows, cursor %v", len(page.Tasks), page.Next)
	}
	action := map[string]any{"all": true, "action": map[string]any{"kind": "status", "id": workingID}}
	send(2, http.MethodPost, bulk+"/preview"+search, action, http.StatusForbidden, nil)
	send(3, http.MethodGet, bulk, nil, http.StatusNotFound, nil)
	draft := preview(search, action)
	if len(draft.Items) != 54 || outcome(draft, forbidden.ID) != "task-transition-forbidden" ||
		outcome(draft, unchanged.ID) != "unchanged" || outcome(draft, excluded.ID) != "missing" {
		t.Fatalf("preview did not cover the full filter: %+v", draft)
	}
	if current := read(first.ID); current.Version != 1 || latest(1) != nil {
		t.Fatal("preview exposed an unconfirmed run or changed a card")
	}
	send(1, http.MethodPut, cardPath(conflict.ID), map[string]any{"title": "Bulk filter revised", "version": 1}, http.StatusOK, nil)
	newMatch := create("Bulk filter later", "task", 0)
	if next := confirm(draft).Next; next == nil || *next != first.ID {
		t.Fatalf("confirmation started with wrong card: %v", next)
	}
	if got, retry := step(draft, first.ID), step(draft, first.ID); got.Outcome != "changed" || retry.Outcome != got.Outcome {
		t.Fatalf("retry changed the saved outcome: %+v %+v", got, retry)
	}
	if got := step(draft, conflict.ID).Outcome; got != "task-version-conflict" {
		t.Fatalf("stale version outcome = %s", got)
	}
	if current := read(first.ID); current.Version != 2 || len(current.History) != 2 || current.StatusID != workingID {
		t.Fatalf("status/history after retry = %+v", current)
	}
	saved := latest(1)
	if saved == nil || saved.Revision != "" || outcome(*saved, first.ID) != "changed" || latest(2) != nil {
		t.Fatalf("incorrect access to resumable run: %+v", saved)
	}
	grant := space + "/teams/1"
	send(0, http.MethodPut, grant, map[string]string{"role": "reader"}, http.StatusOK, nil)
	send(1, http.MethodPost, bulk+"/preview", map[string]any{"resume": saved.ID}, http.StatusForbidden, nil)
	if visible := latest(1); visible == nil || outcome(*visible, first.ID) != "changed" {
		t.Fatal("editor demoted to reader lost access to results")
	}
	send(0, http.MethodPut, grant, map[string]string{"role": "editor"}, http.StatusOK, nil)

	resumed := preview("", map[string]any{"resume": saved.ID})
	if len(resumed.Items) != 50 || resumed.Revision == draft.Revision {
		t.Fatalf("resume did not preview remaining cards: %+v", resumed)
	}
	send(1, http.MethodPost, runPath(draft)+"/next", map[string]any{
		"revision": draft.Revision, "taskId": resumed.Items[0].ID}, http.StatusConflict, nil)
	send(1, http.MethodPost, runPath(resumed)+"/next", map[string]any{
		"revision": resumed.Revision, "taskId": resumed.Items[0].ID}, http.StatusConflict, nil)
	finish(resumed)
	saved = latest(1)
	if len(saved.Items) != 54 || outcome(*saved, newMatch.ID) != "missing" ||
		outcome(*saved, resumed.Items[0].ID) != "changed" || read(newMatch.ID).StatusID != first.StatusID {
		t.Fatalf("resumed results do not reflect the original selection: %+v", saved)
	}

	send(0, http.MethodPut, space+"/teams/2", map[string]string{"role": "editor"}, http.StatusOK, nil)
	finish(selected([]int64{first.ID}, "assignee-add", 2, nil))
	if current := read(first.ID); current.AssigneeID == nil || *current.AssigneeID != 2 {
		t.Fatalf("assignee was not added: %+v", current)
	}
	limit := selected([]int64{first.ID}, "assignee-add", 3, nil)
	if outcome(limit, first.ID) != "task-assignee-limit" {
		t.Fatal("adding a second assignee should be skipped")
	}
	finish(limit)
	finish(selected([]int64{first.ID}, "assignee-replace", 3, nil))
	if current := read(first.ID); current.AssigneeID == nil || *current.AssigneeID != 3 {
		t.Fatalf("assignee was not replaced: %+v", current)
	}
	finish(selected([]int64{first.ID}, "assignee-remove", 3, nil))
	if current := read(first.ID); current.AssigneeID != nil {
		t.Fatalf("assignee was not removed: %+v", current)
	}

	child := create("Bulk field child", "subtask", first.ID)
	position := 0
	addField := func(name, fieldType string, required bool) int64 {
		t.Helper()
		var field struct{ ID int64 }
		position++
		send(0, http.MethodPost, space+"/task-fields", map[string]any{
			"name": name, "kind": "task", "type": fieldType, "required": required, "position": position}, http.StatusCreated, &field)
		return field.ID
	}
	textID := addField("Bulk notes", "text", false)
	dateID := addField("Bulk date", "date", false)
	text := "Massive update"
	field := selected([]int64{first.ID, child.ID}, "text", textID, &text)
	if outcome(field, child.ID) != "task-text-field" || outcome(field, first.ID) != "" {
		t.Fatalf("field preview ignored card type: %+v", field)
	}
	finish(field)
	if current := read(first.ID); len(current.TextValues) != 1 || current.TextValues[0].Value == nil || *current.TextValues[0].Value != text {
		t.Fatalf("text field was not edited: %+v", current)
	}
	badDate := "2026-02-31"
	dateDraft := selected([]int64{first.ID}, "date", dateID, &badDate)
	if outcome(dateDraft, first.ID) != "task-date-value" {
		t.Fatalf("invalid date preview: %+v", dateDraft)
	}
	finish(dateDraft)
	date := "2026-12-05"
	finish(selected([]int64{first.ID}, "date", dateID, &date))
	if current := read(first.ID); len(current.DateValues) != 1 || current.DateValues[0].Value == nil || *current.DateValues[0].Value != date {
		t.Fatalf("date field was not edited: %+v", current)
	}
	checkboxID := addField("Bulk flag", "checkbox", true)
	flag := "false"
	finish(selected([]int64{first.ID}, "checkbox", checkboxID, &flag))
	if current := read(first.ID); len(current.CheckboxValues) != 1 || current.CheckboxValues[0].Value == nil || *current.CheckboxValues[0].Value != flag {
		t.Fatalf("bulk edit did not save false in a required checkbox: %+v", current.CheckboxValues)
	}
	// Make the checkbox optional for the remaining cards in the scenario.
	send(0, http.MethodPut, fmt.Sprintf("%s/task-fields/%d", space, checkboxID), map[string]any{
		"name": "Bulk flag", "kind": "task", "type": "checkbox", "position": position, "version": 1}, http.StatusOK, nil)
	var list struct {
		ID      int64
		Options []struct{ ID int64 }
	}
	position++
	send(0, http.MethodPost, space+"/task-fields", map[string]any{
		"name": "Bulk choices", "kind": "task", "type": "list", "multiple": true, "position": position,
		"options": []map[string]string{{"name": "First"}, {"name": "Second"}}}, http.StatusCreated, &list)
	employeeID := addField("Bulk reviewer", "employee", false)
	changeChoices := func(kind string, fieldID int64, mode string, ids ...int64) {
		t.Helper()
		result := preview("", map[string]any{"ids": []int64{first.ID}, "action": map[string]any{
			"kind": kind, "id": fieldID, "mode": mode, "ids": ids}})
		finish(result)
		if got := outcome(*latest(1), first.ID); got != "changed" {
			t.Fatalf("%s %s: outcome = %s", kind, mode, got)
		}
	}
	firstOption, secondOption := list.Options[0].ID, list.Options[1].ID
	changeChoices("list", list.ID, "replace", firstOption)
	changeChoices("list", list.ID, "add", secondOption)
	if got := read(first.ID).ListValues[0].Value; !slices.Equal(got, []int64{firstOption, secondOption}) {
		t.Fatalf("bulk add changed the previous list choice: %v", got)
	}
	changeChoices("list", list.ID, "remove", firstOption)
	changeChoices("employee", employeeID, "replace", 3)
	current := read(first.ID)
	if !slices.Equal(current.ListValues[0].Value, []int64{secondOption}) || !slices.Equal(current.EmployeeValues[0].Value, []int64{3}) {
		t.Fatalf("bulk choice edits were not saved: list=%v employee=%v", current.ListValues, current.EmployeeValues)
	}
	changeChoices("employee", employeeID, "replace")
	if got := read(first.ID).EmployeeValues[0].Value; len(got) != 0 {
		t.Fatalf("bulk replacement with an empty set did not clear employee: %v", got)
	}

	replacement := "Do not persist"
	staleConfig := selected([]int64{first.ID}, "text", textID, &replacement)
	addField("Required during execution", "text", true)
	finish(staleConfig)
	if current := read(first.ID); outcome(*latest(1), first.ID) != "task-text-required" ||
		current.TextValues[0].Value == nil || *current.TextValues[0].Value != text {
		t.Fatalf("failed edit changed a field or lost the outcome: %+v", current)
	}
	finish(selected([]int64{first.ID}, "archive", 0, nil))
	if !read(first.ID).Archived || read(child.ID).Archived {
		t.Fatal("archiving should change only the selected parent")
	}
}
