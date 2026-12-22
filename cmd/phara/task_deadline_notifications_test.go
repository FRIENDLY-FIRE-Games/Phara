package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func verifyTaskDeadlineNotifications(t *testing.T, ctx context.Context, db *pgxpool.Pool, request func(int, string, string, string) *httptest.ResponseRecorder) {
	t.Helper()
	const east = "/api/spaces/1"
	const west = "/api/spaces/2"
	const deadline = "2026-07-15"
	type card struct {
		ID, Version, StatusID int64
	}
	type note struct {
		ID, TaskID         int64
		Kind, DeadlineDate string
		CreatedAt          time.Time
		ReadAt             *time.Time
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
	createField := func(space, kind string) int64 {
		t.Helper()
		var field struct{ ID int64 }
		send(0, http.MethodPost, space+"/task-date-fields",
			fmt.Sprintf("{\"kind\":%q,\"name\":\"Scheduled deadline\",\"position\":1,\"deadline\":true}", kind), http.StatusCreated, &field)
		return field.ID
	}
	create := func(actor int, space, kind, title string, field int64) card {
		t.Helper()
		var result card
		send(actor, http.MethodPost, space+"/tasks",
			fmt.Sprintf("{\"kind\":%q,\"title\":%q,\"dateValues\":[{\"id\":%d,\"value\":%q}]}", kind, title, field, deadline), http.StatusCreated, &result)
		return result
	}
	path := func(space string, task card) string { return fmt.Sprintf("%s/tasks/%d", space, task.ID) }
	load := func(actor int) []note {
		t.Helper()
		var result struct{ Notifications []note }
		send(actor, http.MethodGet, "/api/task-notifications", "", http.StatusOK, &result)
		return slices.DeleteFunc(result.Notifications, func(n note) bool { return n.DeadlineDate == "" })
	}
	expectNotes := func(actor int, asOf time.Time, kind string, tasks ...card) {
		t.Helper()
		var found []note
		for _, n := range load(actor) {
			if n.Kind == kind {
				found = append(found, n)
			}
		}
		if len(found) != len(tasks) {
			t.Fatalf("actor %d received %v, want %d %s notifications", actor, found, len(tasks), kind)
		}
		for _, task := range tasks {
			if !slices.ContainsFunc(found, func(n note) bool {
				return n.TaskID == task.ID && n.DeadlineDate == deadline && (asOf.IsZero() || n.CreatedAt.Equal(asOf))
			}) {
				t.Fatalf("missing notification at %s for task %d: %v", asOf, task.ID, found)
			}
		}
	}
	at := func(day, hour, minute int) time.Time {
		return time.Date(2026, time.July, day, hour, minute, 0, 0, time.UTC)
	}
	const emit = "SELECT phara_emit_task_deadline_notifications($1)"
	check := func(clock time.Time) {
		t.Helper()
		if _, err := db.Exec(ctx, emit, clock); err != nil {
			t.Fatal(err)
		}
	}

	send(0, http.MethodPut, east+"/time-zone", "{\"timeZone\":\"Asia/Vladivostok\"}", http.StatusOK, nil)
	send(0, http.MethodPut, west+"/time-zone", "{\"timeZone\":\"Europe/Berlin\"}", http.StatusOK, nil)
	send(0, http.MethodPut, east+"/teams/3", "{\"role\":\"editor\"}", http.StatusOK, nil)
	send(0, http.MethodPut, east+"/teams/2", "{\"role\":\"editor\"}", http.StatusOK, nil)
	eastField := createField(east, "task")
	westField := createField(west, "epic")
	assigned := create(1, east, "task", "Assigned deadline", eastField)
	unassigned := create(1, east, "task", "Unassigned deadline", eastField)
	archived := create(1, east, "task", "Archived deadline", eastField)
	completed := create(1, west, "epic", "Completed deadline", westField)
	rescheduled := create(1, east, "task", "Rescheduled deadline", eastField)
	revoked := create(2, east, "task", "Revoked author's deadline", eastField)
	berlin := create(1, west, "epic", "Berlin deadline", westField)

	send(1, http.MethodPut, path(east, assigned), "{\"version\":1,\"assigneeId\":4}", http.StatusOK, nil)
	send(3, http.MethodPut, path(east, assigned)+"/notifications", "{\"muted\":true}", http.StatusOK, nil)
	send(1, http.MethodPut, path(east, archived), "{\"version\":1,\"archived\":true}", http.StatusOK, nil)
	send(1, http.MethodPut, path(east, rescheduled),
		fmt.Sprintf("{\"version\":1,\"dateValues\":[{\"id\":%d,\"value\":\"2026-08-10\"}]}", eastField), http.StatusOK, nil)
	send(0, http.MethodDelete, east+"/teams/2", "", http.StatusOK, nil)

	var statuses struct {
		Statuses []struct {
			ID        int64
			Completed bool
		}
	}
	send(1, http.MethodGet, path(west, completed), "", http.StatusOK, &statuses)
	done := slices.IndexFunc(statuses.Statuses, func(s struct {
		ID        int64
		Completed bool
	}) bool {
		return s.Completed
	})
	if done < 0 {
		t.Fatal("expected a reachable completed task status")
	}
	send(1, http.MethodPut, path(west, completed), fmt.Sprintf("{\"version\":1,\"statusId\":%d}", statuses.Statuses[done].ID), http.StatusOK, nil)

	check(at(13, 22, 59))
	expectNotes(1, time.Time{}, "deadline-soon")
	expectNotes(3, time.Time{}, "deadline-soon")
	clock := at(13, 23, 0)
	results := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := db.Exec(ctx, emit, clock)
			results <- err
		}()
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	expectNotes(1, clock, "deadline-soon", unassigned)
	expectNotes(3, clock, "deadline-soon", assigned)
	expectNotes(2, time.Time{}, "deadline-soon")

	check(at(14, 6, 59))
	expectNotes(1, clock, "deadline-soon", unassigned)
	lateBerlin := at(14, 13, 15)
	check(lateBerlin)
	expectNotes(1, time.Time{}, "deadline-soon", unassigned, berlin)
	for _, notification := range load(1) {
		if notification.TaskID == berlin.ID && !notification.CreatedAt.Equal(lateBerlin) {
			t.Fatal("missed reminder did not catch up that afternoon in Berlin")
		}
	}
	check(at(14, 23, 0))
	expectNotes(1, time.Time{}, "deadline-overdue")
	expectNotes(3, time.Time{}, "deadline-overdue")

	overdue := at(15, 23, 0)
	check(overdue)
	expectNotes(1, overdue, "deadline-overdue", unassigned)
	expectNotes(3, overdue, "deadline-overdue", assigned)
	send(1, http.MethodPut, path(east, assigned), "{\"version\":2,\"assigneeId\":2}", http.StatusOK, nil)
	check(at(16, 0, 0))
	expectNotes(1, overdue, "deadline-overdue", unassigned)
	expectNotes(3, overdue, "deadline-overdue", assigned)
	check(at(16, 18, 45))
	expectNotes(1, time.Time{}, "deadline-overdue", unassigned, berlin)
	expectNotes(3, overdue, "deadline-overdue", assigned)
	expectNotes(2, time.Time{}, "deadline-overdue")
	check(at(17, 18, 45))
	expectNotes(1, time.Time{}, "deadline-overdue", unassigned, berlin)

	var count int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM phara_task_notifications WHERE task_id=$1 AND deadline_date IS NOT NULL", revoked.ID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("expected no scheduled notification for revoked author, got %d (%v)", count, err)
	}

	for _, n := range load(3) {
		if n.Kind != "deadline-overdue" {
			continue
		}
		uri := fmt.Sprintf("/api/task-notifications/%d/read", n.ID)
		send(1, http.MethodPut, uri, "", http.StatusNotFound, nil)
		send(3, http.MethodPut, uri, "", http.StatusOK, nil)
		if !slices.ContainsFunc(load(3), func(note note) bool { return note.ID == n.ID && note.ReadAt != nil }) {
			t.Fatal("scheduled notification cannot be marked read")
		}
		send(0, http.MethodDelete, east+"/teams/3", "", http.StatusOK, nil)
		send(3, http.MethodPut, uri, "", http.StatusNotFound, nil)
		if slices.ContainsFunc(load(3), func(note note) bool { return note.ID == n.ID }) {
			t.Fatal("revoked task notification remained in the inbox")
		}
		return
	}
	t.Fatal("expected an overdue notification")
}
