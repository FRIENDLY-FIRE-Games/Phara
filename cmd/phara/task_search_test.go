package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
)

func verifyTaskSearch(t *testing.T, request func(int, string, string, string) *httptest.ResponseRecorder) {
	t.Helper()
	const east = "/api/spaces/1"
	const west = "/api/spaces/2"
	type card struct {
		ID, Version                int64
		Number, Title, Description string
		Archived                   bool
		History                    []struct{ DescriptionChange *struct{ From, To string } }
	}
	type hit struct {
		SpaceID, TaskID                                    int64
		Number, Title, Space, Status, Before, Match, After string
		InTitle, Archived                                  bool
	}
	send := func(actor int, method, uri, body string, status int, dest any) {
		t.Helper()
		rec := request(actor, method, uri, body)
		if rec.Code != status {
			t.Fatalf("%s %s: got HTTP %d, want %d: %s", method, uri, rec.Code, status, rec.Body)
		}
		if dest != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), dest); err != nil {
				t.Fatal(err)
			}
		}
	}
	create := func(space, title, description string) card {
		t.Helper()
		var result card
		body, err := json.Marshal(map[string]string{"kind": "epic", "title": title, "description": description})
		if err != nil {
			t.Fatal(err)
		}
		send(1, http.MethodPost, space+"/tasks", string(body), http.StatusCreated, &result)
		return result
	}
	search := func(actor int, query, extra string) []hit {
		t.Helper()
		var result struct{ Results []hit }
		send(actor, http.MethodGet, "/api/tasks/search?q="+url.QueryEscape(query)+extra, "", http.StatusOK, &result)
		return result.Results
	}
	read := func(actor int, uri string) card {
		t.Helper()
		var result card
		send(actor, http.MethodGet, uri, "", http.StatusOK, &result)
		return result
	}
	send(0, http.MethodPut, east+"/teams/2", "{\"role\":\"reader\"}", http.StatusOK, nil)
	send(0, http.MethodPut, west+"/teams/2", "{\"role\":\"reader\"}", http.StatusOK, nil)

	primary := create(east, "Execution plan", "Проверьте ночной запуск.\nКоманда test --dry-run\nДо запуска.")
	foreign := create(west, "Ночной запуск в другом пространстве", "Details for the second space.")
	decoy := create(west, "Another project", primary.Number+" was cited for reference.")
	uri := fmt.Sprintf("%s/tasks/%d", east, primary.ID)
	description := read(2, uri)
	if description.Description != "Проверьте ночной запуск.\nКоманда test --dry-run\nДо запуска." || description.History[0].DescriptionChange.To != description.Description {
		t.Fatalf("plain-text description or its initial history was lost: %+v", description)
	}
	for _, query := range []string{primary.Number, strings.ToLower(primary.Number)} {
		found := search(2, query, "")
		if len(found) != 1 || found[0].TaskID != primary.ID || found[0].TaskID == decoy.ID || found[0].Space == "" || found[0].Status == "" {
			t.Fatalf("exact card number should only find the accessible matching card: %+v", found)
		}
	}
	if found := search(1, primary.Number, "&editable=1"); len(found) != 1 || found[0].TaskID != primary.ID {
		t.Fatalf("editor could not find a task to edit: %+v", found)
	}
	if found := search(2, primary.Number, "&editable=1"); len(found) != 0 {
		t.Fatalf("reader could find a task to edit: %+v", found)
	}
	results := search(2, "НОЧНОЙ   ЗАПУСК", "")
	if len(results) != 2 || results[0].TaskID != foreign.ID || !results[0].InTitle ||
		results[1].TaskID != primary.ID || results[1].InTitle || results[1].Match != "ночной запуск" ||
		!strings.Contains(results[1].After, "test") {
		t.Fatalf("wrong ranking or Unicode snippets: %+v", results)
	}
	if hits := search(2, "test --dry-run", "&exact=1"); len(hits) != 1 || hits[0].Match != "test --dry-run" {
		t.Fatalf("wrong exact snippet: %+v", hits)
	}
	var local struct{ Tasks []card }
	send(2, http.MethodGet, east+"/tasks?q="+url.QueryEscape("ночной запуск")+"&completion=open", "", http.StatusOK, &local)
	if len(local.Tasks) != 1 || local.Tasks[0].ID != primary.ID {
		t.Fatalf("scoped search did not respect access and filters: %+v", local)
	}
	send(0, http.MethodDelete, west+"/teams/2", "", http.StatusOK, nil)
	if hits := search(2, "ночной запуск", ""); len(hits) != 1 || hits[0].TaskID != primary.ID || len(search(2, foreign.Number, "")) != 0 {
		t.Fatalf("revoked task still visible in search: %+v", hits)
	}
	send(2, http.MethodPut, uri, "{\"version\":1,\"description\":\"Reader change\"}", http.StatusForbidden, nil)
	send(1, http.MethodPut, uri, "{\"version\":1,\"description\":\"Новая инструкция\"}", http.StatusOK, nil)
	send(1, http.MethodPut, uri, "{\"version\":1,\"description\":\"Stale change\"}", http.StatusConflict, nil)
	if len(search(2, "ночной запуск", "")) != 0 {
		t.Fatal("previous description is still indexed")
	}
	if current := read(2, uri); current.History[0].DescriptionChange.From != description.Description || current.Description != "Новая инструкция" {
		t.Fatalf("edit did not retain previous description in history: %+v", current)
	}
	send(1, http.MethodPut, uri, "{\"version\":2,\"archived\":true}", http.StatusOK, nil)
	if len(search(2, primary.Number, "")) != 0 {
		t.Fatal("archived card appeared in the working search")
	}
	if hits := search(2, primary.Number, "&archive=all"); len(hits) != 1 || !hits[0].Archived {
		t.Fatalf("archived card cannot be found with the archive filter: %+v", hits)
	}
	send(2, http.MethodGet, east+"/tasks?q="+url.QueryEscape(primary.Number)+"&archive=all", "", http.StatusOK, &local)
	if !slices.ContainsFunc(local.Tasks, func(task card) bool { return task.ID == primary.ID && task.Archived }) {
		t.Fatal("space search did not include the archived card")
	}
}
