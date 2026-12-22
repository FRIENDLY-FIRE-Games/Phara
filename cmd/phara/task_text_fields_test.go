package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func verifyTaskTextFields(t *testing.T, request func(int, string, string, string) *httptest.ResponseRecorder) {
	t.Helper()
	const space = "/api/spaces/1"
	const fields = space + "/task-fields"
	const tasks = space + "/tasks"
	type field struct {
		ID, Version                          int64
		Kind, Name, Type                     string
		Position                             int
		Archived, Hidden, Required, Deadline bool
	}
	type card struct {
		ID, Version int64
		TextValues  []struct {
			Name  string
			Value *string
		}
		History []struct {
			TextChanges []struct {
				Name     string
				From, To *string
			}
		}
	}
	type hit struct {
		TaskID           int64
		FieldName, Match string
	}
	send := func(actor int, method, uri string, body any, status int, dest any) string {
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
		return rec.Body.String()
	}
	createField := func(path string, input field) field {
		t.Helper()
		var saved field
		send(0, http.MethodPost, path, input, http.StatusCreated, &saved)
		return saved
	}
	saveField := func(input field) field {
		t.Helper()
		var saved field
		send(0, http.MethodPut, fmt.Sprintf("%s/%d", fields, input.ID), input, http.StatusOK, &saved)
		return saved
	}
	createTask := func(title string, input any, status int) card {
		t.Helper()
		var saved card
		body := map[string]any{"kind": "epic", "title": title}
		if input != nil {
			body["textValues"] = input
		}
		send(1, http.MethodPost, tasks, body, status, &saved)
		return saved
	}
	entry := func(id int64, value any) []map[string]any {
		return []map[string]any{{"id": id, "value": value}}
	}
	search := func(query string, expected *hit) {
		t.Helper()
		var global struct{ Results []hit }
		var local struct{ Tasks []card }
		param := "?q=" + url.QueryEscape(query)
		send(2, http.MethodGet, "/api/tasks/search"+param, nil, http.StatusOK, &global)
		send(2, http.MethodGet, tasks+param, nil, http.StatusOK, &local)
		if expected == nil {
			if len(global.Results) != 0 || len(local.Tasks) != 0 {
				t.Fatalf("unexpected match for %q: %+v %+v", query, global, local)
			}
			return
		}
		if len(global.Results) != 1 || global.Results[0] != *expected || len(local.Tasks) != 1 || local.Tasks[0].ID != expected.TaskID {
			t.Fatalf("missing or incorrect field match for %q: %+v %+v", query, global, local)
		}
	}

	settings := field{Kind: "epic", Type: "text", Name: "Release notes", Position: 2, Required: true}
	old := createTask("Card before required field", nil, http.StatusCreated)
	send(2, http.MethodPost, fields, settings, http.StatusForbidden, nil)
	bad := settings
	bad.Deadline = true
	send(0, http.MethodPost, fields, bad, http.StatusBadRequest, nil)
	bad = settings
	bad.Hidden = true
	send(0, http.MethodPost, fields, bad, http.StatusBadRequest, nil)
	text := createField(fields, settings)
	otherKind := createField(fields, field{Kind: "task", Type: "text", Name: "Other type", Position: 1})
	otherSpace := createField("/api/spaces/2/task-fields", field{Kind: "epic", Type: "text", Name: "Another space", Position: 1})
	date := createField(fields, field{Kind: "epic", Type: "date", Name: "Calendar date", Position: 1, Deadline: true})
	oldPath := fmt.Sprintf("%s/%d", tasks, old.ID)
	send(2, http.MethodGet, oldPath, nil, http.StatusOK, &old)
	if len(old.TextValues) != 1 || old.TextValues[0].Value != nil {
		t.Fatalf("existing card lost readability: %+v", old)
	}
	if message := send(1, http.MethodPut, oldPath, map[string]any{"version": old.Version, "title": "Still missing"}, http.StatusBadRequest, nil); !strings.Contains(message, "task-text-required") || !strings.Contains(message, text.Name) {
		t.Fatalf("expected a named required-field error: %s", message)
	}
	createTask("Empty", entry(text.ID, " \n "), http.StatusBadRequest)
	createTask("Too long", entry(text.ID, strings.Repeat("ж", 10001)), http.StatusBadRequest)
	for _, id := range []int64{otherKind.ID, otherSpace.ID, date.ID} {
		createTask("Incorrect field", append(entry(text.ID, "Valid text"), entry(id, "Wrong field")...), http.StatusBadRequest)
	}
	bad = text
	bad.Type = "date"
	send(0, http.MethodPut, fmt.Sprintf("%s/%d", fields, text.ID), bad, http.StatusBadRequest, nil)
	const value = "Внутренний ориентир\nСтрока для проверки"
	saved := createTask("Release acceptance", entry(text.ID, value), http.StatusCreated)
	uri := fmt.Sprintf("%s/%d", tasks, saved.ID)
	expected := hit{TaskID: saved.ID, FieldName: text.Name, Match: "Внутренний ориентир"}
	search("внутренний ориентир", &expected)
	send(1, http.MethodPut, uri, map[string]any{"version": saved.Version, "dateValues": entry(text.ID, "2026-01-01")}, http.StatusBadRequest, nil)
	send(1, http.MethodPut, uri, map[string]any{"version": saved.Version, "textValues": entry(text.ID, "Обновлённый ориентир")}, http.StatusOK, nil)
	search("внутренний ориентир", nil)
	expected.Match = "Обновлённый ориентир"
	search("обновлённый ориентир", &expected)
	var current card
	send(2, http.MethodGet, uri, nil, http.StatusOK, &current)
	if current.History[0].TextChanges[0].From == nil || *current.History[0].TextChanges[0].From != value {
		t.Fatalf("version did not retain the old multiline text: %+v", current)
	}
	text.Name = "Decision notes"
	text = saveField(text)
	expected.FieldName = text.Name
	search("обновлённый ориентир", &expected)

	text.Archived = true
	text = saveField(text)
	search("обновлённый ориентир", nil)
	send(2, http.MethodGet, uri, nil, http.StatusOK, &current)
	if len(current.TextValues) != 0 {
		t.Fatal("archived text is still visible on the card")
	}
	send(1, http.MethodPut, oldPath, map[string]any{"version": old.Version, "title": "Saved with archived field"}, http.StatusOK, nil)
	text.Archived = false
	text = saveField(text)
	search("обновлённый ориентир", &expected)

	text.Required = false
	text.Hidden = true
	text = saveField(text)
	search("обновлённый ориентир", nil)
	send(2, http.MethodGet, uri, nil, http.StatusOK, &current)
	if len(current.TextValues) != 0 {
		t.Fatal("hidden text is still visible on the card")
	}
	text.Hidden = false
	text = saveField(text)
	search("обновлённый ориентир", &expected)
	send(1, http.MethodPut, uri, map[string]any{"version": current.Version, "textValues": entry(text.ID, nil)}, http.StatusOK, nil)
	search("обновлённый ориентир", nil)
}
