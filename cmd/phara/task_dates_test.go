package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func verifyTaskDateFields(t *testing.T, request func(int, string, string, string) *httptest.ResponseRecorder) {
	t.Helper()
	const space = "/api/spaces/2"
	const tasks = space + "/tasks"
	const fields = space + "/task-date-fields"
	type field struct {
		ID, Version                          int64
		Kind, Name                           string
		Position                             int
		Required, Hidden, Archived, Deadline bool
	}
	type value struct {
		ID    int64
		Name  string
		Value string
	}
	type card struct {
		ID, Version, StatusID int64
		DueDate               string
		Overdue               bool
		DateValues            []value
		Statuses              []struct {
			ID        int64
			Completed bool
		}
		History []struct {
			DateChanges []struct{ Name, From, To string }
		}
	}
	send := func(actor int, method, uri string, body any, status int, dest any) []byte {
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
		return rec.Body.Bytes()
	}
	saveField := func(input field) field {
		t.Helper()
		var saved field
		if input.ID == 0 {
			send(0, http.MethodPost, fields, input, http.StatusCreated, &saved)
		} else {
			send(0, http.MethodPut, fmt.Sprintf("%s/%d", fields, input.ID), input, http.StatusOK, &saved)
		}
		return saved
	}
	edit := func(uri string, version int64, extra map[string]any, status int) card {
		t.Helper()
		extra["version"] = version
		var result card
		send(1, http.MethodPut, uri, extra, status, &result)
		return result
	}
	read := func(uri string) card {
		t.Helper()
		var result card
		send(2, http.MethodGet, uri, nil, http.StatusOK, &result)
		return result
	}
	setZone := func(zone string) {
		t.Helper()
		send(0, http.MethodPut, space+"/time-zone", map[string]string{"timeZone": zone}, http.StatusOK, nil)
	}
	withDates := func(id int64, date any) []map[string]any {
		return []map[string]any{{"id": id, "value": date}}
	}

	var old card
	send(1, http.MethodPost, tasks, map[string]string{"title": "Older card"}, http.StatusCreated, &old)
	legacy := fmt.Sprintf("%s/%d", tasks, old.ID)
	planned := field{Kind: "task", Name: "Planned", Position: 1, Required: true, Deadline: true}
	send(1, http.MethodPost, fields, planned, http.StatusForbidden, nil)
	bad := planned
	bad.Hidden = true
	send(0, http.MethodPost, fields, bad, http.StatusBadRequest, nil)
	planned = saveField(planned)
	alternative := saveField(field{Kind: "task", Name: "Alternative", Position: 2})
	epicDate := saveField(field{Kind: "epic", Name: "Epic delivery", Position: 1, Deadline: true})
	var foreign field
	send(0, http.MethodPost, "/api/spaces/1/task-date-fields", field{Kind: "task", Name: "Foreign", Position: 1}, http.StatusCreated, &foreign)

	if older := read(legacy); older.DueDate != "" || older.Overdue || len(older.DateValues) != 2 {
		t.Fatalf("new fields must leave earlier cards readable: %+v", older)
	}
	resp := send(1, http.MethodPut, legacy, map[string]any{"title": "Still unsaved", "version": 1}, http.StatusBadRequest, nil)
	if !strings.Contains(string(resp), "task-date-required") || !strings.Contains(string(resp), "Planned") || read(legacy).Version != 1 {
		t.Fatalf("expected a named validation error and unchanged version: %s", resp)
	}
	send(1, http.MethodPost, tasks, map[string]string{"title": "Missing required date"}, http.StatusBadRequest, nil)
	for _, id := range []int64{epicDate.ID, foreign.ID} {
		edit(legacy, 1, map[string]any{"dateValues": append(withDates(planned.ID, "2026-03-01"), withDates(id, "2026-03-01")...)}, http.StatusBadRequest)
	}
	edit(legacy, 1, map[string]any{"dateValues": withDates(planned.ID, "2026-02-29")}, http.StatusBadRequest)
	if read(legacy).Version != 1 {
		t.Fatal("invalid updates changed the card version")
	}

	zone, err := time.LoadLocation("Pacific/Honolulu")
	if err != nil {
		t.Fatal(err)
	}
	date := time.Now().In(zone).Format(time.DateOnly)
	setZone("Pacific/Honolulu")
	changed := edit(legacy, 1, map[string]any{"dateValues": withDates(planned.ID, date)}, http.StatusOK)
	if changed.DueDate != date || changed.Overdue || changed.Version != 2 {
		t.Fatalf("same calendar day must not be overdue: %+v", changed)
	}
	setZone("Pacific/Kiritimati")
	if moved := read(legacy); moved.DueDate != date || !moved.Overdue {
		t.Fatalf("space time zone did not apply, or changed the date: %+v", moved)
	}
	changed = edit(legacy, 2, map[string]any{"dateValues": withDates(alternative.ID, "2099-01-03")}, http.StatusOK)
	if changed.DueDate != date {
		t.Fatal("saving a non-deadline field changed the deadline")
	}

	var epic card
	send(1, http.MethodPost, tasks, map[string]any{"title": "Dated epic", "kind": "epic", "dateValues": withDates(epicDate.ID, "2099-12-31")}, http.StatusCreated, &epic)
	if epic.DueDate != "2099-12-31" {
		t.Fatalf("epic did not use its own deadline field: %+v", epic)
	}
	planned.Name = "Original plan"
	planned = saveField(planned)
	if card := read(legacy); card.DateValues[0].Name != "Original plan" || card.DateValues[0].Value != date {
		t.Fatalf("rename lost the stored value: %+v", card)
	}
	alternative.Deadline = true
	alternative = saveField(alternative)
	send(0, http.MethodPut, fmt.Sprintf("%s/%d", fields, planned.ID), planned, http.StatusConflict, nil)
	if card := read(legacy); card.DueDate != "2099-01-03" || card.Overdue || len(card.History[0].DateChanges) != 1 ||
		card.History[0].DateChanges[0].To != "2099-01-03" {
		t.Fatalf("wrong replacement deadline or version history: %+v", card)
	}
	alternative.Archived = true
	alternative = saveField(alternative)
	if card := read(legacy); card.DueDate != "" || len(card.DateValues) != 1 {
		t.Fatalf("archived field is visible: %+v", card)
	}
	alternative.Archived = false
	alternative = saveField(alternative)
	if card := read(legacy); card.DueDate != "2099-01-03" || card.DateValues[1].Value != card.DueDate {
		t.Fatalf("restoring field lost its date: %+v", card)
	}
	dated := edit(legacy, changed.Version, map[string]any{"dateValues": withDates(alternative.ID, date)}, http.StatusOK)
	if !dated.Overdue {
		t.Fatal("older deadline did not mark the open card overdue")
	}
	var list struct {
		Tasks []struct {
			ID      int64
			DueDate string
			Overdue bool
		}
	}
	send(2, http.MethodGet, tasks, nil, http.StatusOK, &list)
	if !slices.ContainsFunc(list.Tasks, func(item struct {
		ID      int64
		DueDate string
		Overdue bool
	}) bool {
		return item.ID == old.ID && item.DueDate == date && item.Overdue
	}) {
		t.Fatal("list and detail disagree on the deadline")
	}
	started := read(legacy)
	var completedID int64
	for _, status := range started.Statuses {
		if status.Completed {
			completedID = status.ID
			break
		}
	}
	if completedID == 0 {
		t.Fatal("expected a completed status")
	}
	completed := edit(legacy, dated.Version, map[string]any{"statusId": completedID}, http.StatusOK)
	if completed.Overdue || completed.DueDate != date {
		t.Fatalf("completed card marked overdue or lost its calendar date: %+v", completed)
	}
	reopened := edit(legacy, completed.Version, map[string]any{"statusId": started.StatusID}, http.StatusOK)
	if !reopened.Overdue {
		t.Fatal("reopening the card did not restore the overdue indicator")
	}
	if archived := edit(legacy, reopened.Version, map[string]any{"archived": true}, http.StatusOK); archived.Overdue || archived.DueDate != date {
		t.Fatalf("archived card marked overdue or lost its calendar date: %+v", archived)
	}
}
