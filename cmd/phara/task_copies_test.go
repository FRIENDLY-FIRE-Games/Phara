package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func verifyTaskCopies(t *testing.T, ctx context.Context, db *pgxpool.Pool,
	request func(int, string, string, string) *httptest.ResponseRecorder,
	upload func(int, string, string, []byte, bool) *httptest.ResponseRecorder) {
	newSpace := func(name string) int64 {
		t.Helper()
		var id int64
		if err := db.QueryRow(ctx, `INSERT INTO phara_spaces (name,owner_id) VALUES ($1,1) RETURNING id`, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO phara_space_domains (space_id,domain) VALUES ($1,'example.test')`, id); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(ctx, `INSERT INTO phara_space_teams (space_id,team_id,role) VALUES ($1,1,'editor')`, id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	source, target := newSpace("Private copy source"), newSpace("Public copy target")
	if _, err := db.Exec(ctx, `INSERT INTO phara_space_teams (space_id,team_id,role) VALUES ($1,2,'reader')`, target); err != nil {
		t.Fatal(err)
	}
	sourceRoute, targetRoute := fmt.Sprintf("/api/spaces/%d", source), fmt.Sprintf("/api/spaces/%d", target)
	taskPath := func(space string, id int64) string { return fmt.Sprintf("%s/tasks/%d", space, id) }
	type file struct {
		ID   int64
		Name string
	}
	type card struct {
		ID, Version, StatusID, SpaceID int64
		Title, Number, Description     string
		ParentID, AssigneeID           *int64
		Children, Documents, Blockers  []json.RawMessage
		Attachments                    []file
		TextValues                     []struct{ Value *string }
		CheckboxValues                 []struct{ Value *string }
		ListValues, EmployeeValues     []struct{ Value []int64 }
		History                        []struct {
			CopyChange *struct {
				Direction string
				Task      *struct {
					ID, SpaceID   int64
					Number, Title string
				}
			}
		}
	}

	parse := func(res *httptest.ResponseRecorder, status int, dest any) {
		t.Helper()
		if res.Code != status {
			t.Fatalf("got HTTP %d, want %d: %s", res.Code, status, res.Body)
		}
		if dest != nil {
			if err := json.Unmarshal(res.Body.Bytes(), dest); err != nil {
				t.Fatal(err)
			}
		}
	}
	send := func(actor int, method, path string, body any, status int, dest any) {
		t.Helper()
		var payload []byte
		if body != nil {
			var err error
			payload, err = json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
		}
		parse(request(actor, method, path, string(payload)), status, dest)
	}
	makeCard := func(space, title, kind string, parentID int64) card {
		t.Helper()
		var saved card
		send(1, http.MethodPost, space+"/tasks", map[string]any{"title": title, "kind": kind, "parentId": parentID}, http.StatusCreated, &saved)
		return saved
	}
	addField := func(space, name string, required bool) int64 {
		t.Helper()
		var field struct{ ID int64 }
		send(0, http.MethodPost, space+"/task-fields", map[string]any{
			"name": name, "kind": "task", "type": "text", "position": 1, "required": required}, http.StatusCreated, &field)
		return field.ID
	}
	fieldValue := func(id int64, value string) []map[string]any {
		return []map[string]any{{"id": id, "value": value}}
	}

	send(0, http.MethodPut, sourceRoute+"/tasks/settings", map[string]string{"code": "FROM"}, http.StatusOK, nil)
	send(0, http.MethodPut, targetRoute+"/tasks/settings", map[string]string{"code": "DEST"}, http.StatusOK, nil)
	sourceField := addField(sourceRoute, "Source field", false)
	targetField := addField(targetRoute, "Target field", true)
	parent := makeCard(sourceRoute, "Private task", "task", 0)
	from := taskPath(sourceRoute, parent.ID)
	subtask := makeCard(sourceRoute, "Private subtask", "subtask", parent.ID)
	var workingID, startID int64
	if err := db.QueryRow(ctx, `SELECT id FROM phara_task_statuses WHERE space_id=$1 AND position=2`, source).Scan(&workingID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `SELECT id FROM phara_task_statuses WHERE space_id=$1 AND is_start`, target).Scan(&startID); err != nil {
		t.Fatal(err)
	}
	send(1, http.MethodPut, from, map[string]any{
		"version": 1, "statusId": workingID, "textValues": fieldValue(sourceField, "Transferred value")}, http.StatusOK, nil)
	var retained, ignored, commentFile file
	parse(upload(1, from+"/attachments", "selected.bin", []byte("selected"), false), http.StatusCreated, &retained)
	parse(upload(1, from+"/attachments", "omitted.bin", []byte("omitted"), false), http.StatusCreated, &ignored)
	var comment struct{ ID int64 }
	send(1, http.MethodPost, from+"/comments", map[string]string{
		"body": "Private comment", "requestId": "source-comment"}, http.StatusOK, &comment)
	parse(upload(1, fmt.Sprintf("%s/comments/%d/attachments", from, comment.ID), "private.bin", []byte("private"), false),
		http.StatusCreated, &commentFile)

	route := from + "/copy"
	var options struct {
		Spaces []struct{ ID int64 }
		Fields []struct {
			ID       int64
			Required bool
		}
		Status string
	}
	send(1, http.MethodGet, route, nil, http.StatusOK, &options)
	var foundTarget bool
	for _, space := range options.Spaces {
		if space.ID == source {
			t.Fatal("source space appeared among destinations")
		}
		foundTarget = foundTarget || space.ID == target
	}
	if !foundTarget {
		t.Fatal("destination missing from copy form")
	}
	send(1, http.MethodGet, fmt.Sprintf("%s?target=%d", route, target), nil, http.StatusOK, &options)
	if len(options.Fields) != 1 || options.Fields[0].ID != targetField || !options.Fields[0].Required || options.Status == "" {
		t.Fatalf("destination settings missing: %+v", options)
	}
	send(2, http.MethodGet, route, nil, http.StatusNotFound, nil)

	input := map[string]any{"targetSpaceId": target, "sourceVersion": 4, "title": "Public copy",
		"description": "Checked description", "assigneeId": 2, "requestKey": "copy-test", "attachmentIds": []int64{retained.ID}}
	send(1, http.MethodPost, route, input, http.StatusBadRequest, nil)
	input["textValues"] = fieldValue(targetField, "Transferred value")
	input["attachmentIds"] = []int64{retained.ID, commentFile.ID}
	send(1, http.MethodPost, route, input, http.StatusConflict, nil)
	input["attachmentIds"] = []int64{retained.ID}
	body, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	responses := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() { responses <- request(1, http.MethodPost, route, string(body)) }()
	}
	first, second := <-responses, <-responses
	if first.Code == http.StatusOK {
		first, second = second, first
	}
	var copied, replay card
	parse(first, http.StatusCreated, &copied)
	parse(second, http.StatusOK, &replay)
	if replay.ID != copied.ID || copied.Number != "DEST-1" || copied.StatusID != startID ||
		copied.Version != 1 || copied.SpaceID != target || copied.AssigneeID == nil || *copied.AssigneeID != 2 {
		t.Fatalf("unexpected copy or replay: %+v %+v", copied, replay)
	}
	input["title"] = "Different copy"
	send(1, http.MethodPost, route, input, http.StatusConflict, nil)
	input["requestKey"] = "other-request"
	send(1, http.MethodPost, route, input, http.StatusConflict, nil)

	to := taskPath(targetRoute, copied.ID)
	var reader, editor, original card
	send(2, http.MethodGet, to, nil, http.StatusOK, &reader)
	send(1, http.MethodGet, to, nil, http.StatusOK, &editor)
	send(1, http.MethodGet, from, nil, http.StatusOK, &original)
	if len(reader.History) != 1 || reader.History[0].CopyChange == nil ||
		reader.History[0].CopyChange.Direction != "incoming" || reader.History[0].CopyChange.Task != nil ||
		editor.History[0].CopyChange.Task == nil || editor.History[0].CopyChange.Task.ID != parent.ID ||
		editor.History[0].CopyChange.Task.SpaceID != source || original.History[0].CopyChange.Task.ID != copied.ID ||
		original.History[0].CopyChange.Direction != "outgoing" || original.Version != 5 {
		t.Fatalf("incorrect copy history: reader %+v editor %+v source %+v", reader.History, editor.History, original.History)
	}
	if reader.Title != "Public copy" || reader.Description != "Checked description" || len(reader.Children)+len(reader.Documents)+len(reader.Blockers) != 0 ||
		reader.ParentID != nil || len(reader.TextValues) != 1 || reader.TextValues[0].Value == nil ||
		*reader.TextValues[0].Value != "Transferred value" || len(reader.Attachments) != 1 ||
		reader.Attachments[0].ID == retained.ID || reader.Attachments[0].Name != retained.Name {
		t.Fatalf("wrong copied content: %+v", reader)
	}
	var discussion struct{ Comments []json.RawMessage }
	send(2, http.MethodGet, to+"/comments", nil, http.StatusOK, &discussion)
	if len(discussion.Comments) != 0 {
		t.Fatal("source comment was copied")
	}
	send(2, http.MethodGet, fmt.Sprintf("%s/attachments/%d", from, retained.ID), nil, http.StatusNotFound, nil)
	send(1, http.MethodDelete, fmt.Sprintf("%s/attachments/%d", from, retained.ID), nil, http.StatusOK, nil)
	download := request(2, http.MethodGet, fmt.Sprintf("%s/attachments/%d", to, reader.Attachments[0].ID), "")
	parse(download, http.StatusOK, nil)
	if strings.TrimSpace(download.Body.String()) != "selected" {
		t.Fatalf("copied attachment lost after source removal: %q", download.Body.String())
	}

	subRoute := taskPath(sourceRoute, subtask.ID) + "/copy"
	childInput := map[string]any{
		"targetSpaceId": target, "sourceVersion": 1, "title": "Copied subtask", "requestKey": "subtask-copy", "parentId": parent.ID}
	send(1, http.MethodPost, subRoute, childInput, http.StatusBadRequest, nil)
	childInput["parentId"] = copied.ID
	if _, err := db.Exec(ctx, `UPDATE phara_space_teams SET role='reader' WHERE space_id=$1 AND team_id=1`, source); err != nil {
		t.Fatal(err)
	}
	send(1, http.MethodGet, subRoute, nil, http.StatusForbidden, nil)
	send(1, http.MethodPost, subRoute, childInput, http.StatusForbidden, nil)
	parse(request(1, http.MethodPost, route, string(body)), http.StatusOK, &replay)
	if _, err := db.Exec(ctx, `UPDATE phara_space_teams SET role='editor' WHERE space_id=$1 AND team_id=1`, source); err != nil {
		t.Fatal(err)
	}
	var child card
	send(1, http.MethodPost, subRoute, childInput, http.StatusCreated, &child)
	if child.Number != "DEST-2" || child.ParentID == nil || *child.ParentID != copied.ID {
		t.Fatalf("copy has wrong parent: %+v", child)
	}

	type field struct {
		ID      int64
		Options []struct{ ID int64 }
	}
	createField := func(space, kind string, position int) field {
		t.Helper()
		input := map[string]any{"name": kind, "kind": "task", "type": kind, "position": position}
		if kind == "list" {
			input["options"] = []map[string]string{{"name": "Review"}}
		}
		var result field
		send(0, http.MethodPost, space+"/task-fields", input, http.StatusCreated, &result)
		return result
	}
	fromList := createField(sourceRoute, "list", 2)
	toList := createField(targetRoute, "list", 2)
	toFlag := createField(targetRoute, "checkbox", 3)
	toEmployee := createField(targetRoute, "employee", 4)
	choice := func(fieldID, value int64) []map[string]any {
		return []map[string]any{{"id": fieldID, "value": []int64{value}}}
	}
	var sourceCard card
	send(1, http.MethodPost, sourceRoute+"/tasks", map[string]any{
		"title": "Task with a list", "listValues": choice(fromList.ID, fromList.Options[0].ID)}, http.StatusCreated, &sourceCard)
	copyRoute := taskPath(sourceRoute, sourceCard.ID) + "/copy"
	values := map[string]any{"targetSpaceId": target, "sourceVersion": sourceCard.Version,
		"title": "Copy with destination fields", "requestKey": "copy-choices",
		"textValues": fieldValue(targetField, "Present"), "checkboxValues": fieldValue(toFlag.ID, "false"),
		"listValues": choice(toList.ID, fromList.Options[0].ID), "employeeValues": choice(toEmployee.ID, 2)}
	send(1, http.MethodPost, copyRoute, values, http.StatusBadRequest, nil)
	values["listValues"] = choice(toList.ID, toList.Options[0].ID)
	values["employeeValues"] = choice(toEmployee.ID, 3) // Only a reader at the destination.
	send(1, http.MethodPost, copyRoute, values, http.StatusBadRequest, nil)
	values["employeeValues"] = choice(toEmployee.ID, 2)
	var created, result card
	send(1, http.MethodPost, copyRoute, values, http.StatusCreated, &created)
	send(2, http.MethodGet, taskPath(targetRoute, created.ID), nil, http.StatusOK, &result)
	if result.Number != "DEST-3" || len(result.CheckboxValues) != 1 || result.CheckboxValues[0].Value == nil || *result.CheckboxValues[0].Value != "false" ||
		len(result.ListValues) != 1 || len(result.ListValues[0].Value) != 1 || result.ListValues[0].Value[0] != toList.Options[0].ID ||
		len(result.EmployeeValues) != 1 || len(result.EmployeeValues[0].Value) != 1 || result.EmployeeValues[0].Value[0] != 2 {
		t.Fatalf("copy lost destination field values: %+v", result)
	}
}
