package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"phara/internal/auth"
)

func TestTaskCards(t *testing.T) {
	dsn := os.Getenv("PHARA_TEST_TASKS_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires a local PostgreSQL database named phara_tasks_fixture")
	}
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if config.ConnConfig.Host != "127.0.0.1" || config.ConnConfig.Database != "phara_tasks_fixture" {
		t.Fatal("expected a local PostgreSQL database named phara_tasks_fixture")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	adminDB, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer adminDB.Close()
	fixtureConfig := config.Copy()
	fixtureConfig.ConnConfig.RuntimeParams["timezone"] = "Asia/Yekaterinburg"
	fixtureConfig.MaxConns = 8
	db, cleanupDB := newMigrationFixtureDB(t, ctx, adminDB, fixtureConfig, "task_cards")
	defer cleanupDB()
	if err := migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO phara_accounts(email,activated_at,totp_secret)
		VALUES ('owner@example.test',now(),''),('editor@example.test',now(),''),
			('reader@example.test',now(),''),('outsider@example.test',now(),'');
		INSERT INTO phara_spaces(name,owner_id) VALUES ('Operations',1),('Other',1);
		INSERT INTO phara_teams(name) VALUES ('Editors'),('Readers');
		INSERT INTO phara_team_members(team_id,account_id) VALUES (1,2),(2,3);
		INSERT INTO phara_space_domains(space_id,domain) VALUES (1,'example.test'),(2,'example.test');
		INSERT INTO phara_space_teams(space_id,team_id,role) VALUES (1,1,'editor'),(1,2,'reader'),(2,1,'editor')`); err != nil {
		t.Fatal(err)
	}
	tokens := make([]string, 4)
	for idx := range tokens {
		token := make([]byte, 32)
		token[0] = byte(idx)
		tokens[idx] = base64.RawURLEncoding.EncodeToString(token)
		hash := sha256.Sum256([]byte(tokens[idx]))
		if _, err := db.Exec(ctx, `INSERT INTO phara_web_sessions (token_hash,account_id,expires_at,mfa_verified)
			VALUES ($1,$2,now()+interval '1 hour',$3)`, hash[:], idx+1, idx == 0); err != nil {
			t.Fatal(err)
		}
	}
	const origin = "http://127.0.0.1:8080"
	app, err := auth.New(db, origin, base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	app.Register(mux)
	verifyClientReleaseDelivery(t, ctx, app, mux, tokens[2])
	verifyNavigationPreferences(t, ctx, db, mux, tokens)
	verifyEmojiPicker(t, ctx, mux, tokens)
	verifySpaceLinks(t, ctx, mux, tokens)
	verifyProfileIdentity(t, ctx, mux, tokens)
	const attachmentLimit = 1024
	app.RegisterTaskAttachments(mux, t.TempDir(), attachmentLimit)
	upload := func(actor int, path, name string, body []byte, streamed bool) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, origin+path, bytes.NewReader(body))
		req.Header.Set("X-Phara-Filename", url.PathEscape(name))
		req.Header.Set("Origin", origin)
		req.AddCookie(&http.Cookie{Name: "phara_session", Value: tokens[actor]})
		if streamed {
			req.ContentLength = -1
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	request := func(actor int, method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(ctx, method, origin+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		req.AddCookie(&http.Cookie{Name: "phara_session", Value: tokens[actor]})
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	expect := func(rec *httptest.ResponseRecorder, status int) {
		t.Helper()
		if rec.Code != status {
			t.Fatalf("got HTTP %d, want %d: %s", rec.Code, status, rec.Body.String())
		}
	}
	type cardResult struct {
		ID            int64
		Number        string
		Title         string
		StatusID      int64
		Status        string
		Completed     bool
		Version       int
		Archived      bool
		AssigneeID    *int64
		AssigneeEmail *string
		Documents     []struct {
			DocumentID int64
			Title      string
		}
		Assignees []struct {
			ID    int64
			Email string
		}
		Statuses []struct {
			ID        int64
			Name      string
			Start     bool
			Completed bool
		}
		History []struct {
			Version        int
			Title          string
			StatusID       int64
			Status         string
			Author         string
			AssigneeEmail  *string
			ArchiveChange  *bool
			DocumentChange *struct {
				DocumentID int64
				Title      string
				Linked     bool
			}
		}
	}
	decode := func(rec *httptest.ResponseRecorder) cardResult {
		t.Helper()
		var card cardResult
		if err := json.Unmarshal(rec.Body.Bytes(), &card); err != nil {
			t.Fatal(err)
		}
		return card
	}
	const tasks = "/api/spaces/1/tasks"
	type taskList struct {
		Code      string
		Locked    bool
		CanManage bool
		Role      string
		Tasks     []cardResult
		Next      *int64
		Workflow  *struct {
			Version    int64
			Restricted bool
			Statuses   []struct {
				ID   int64
				Name string
			}
			Transitions []struct{ From, To int64 }
		}
	}
	list := func(actor int, path string) taskList {
		t.Helper()
		rec := request(actor, http.MethodGet, path, "")
		expect(rec, http.StatusOK)
		var result taskList
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	unconfigured := list(0, tasks)
	if !unconfigured.CanManage || unconfigured.Code != "" || unconfigured.Tasks == nil {
		t.Fatalf("unexpected settings view for owner: %+v", unconfigured)
	}
	expect(request(1, http.MethodPost, tasks, `{"title":"Before setup"}`), http.StatusConflict)
	expect(request(1, http.MethodPut, tasks+"/settings", `{"code":"OPS"}`), http.StatusForbidden)
	expect(request(0, http.MethodPut, tasks+"/settings", `{"code":"ops"}`), http.StatusOK)
	expect(request(0, http.MethodPut, "/api/spaces/2/tasks/settings", `{"code":"OPS"}`), http.StatusConflict)
	expect(request(0, http.MethodPut, "/api/spaces/2/tasks/settings", `{"code":"OTHER"}`), http.StatusOK)
	expect(request(2, http.MethodPost, tasks, `{"title":"Reader write"}`), http.StatusForbidden)
	created := request(1, http.MethodPost, tasks, `{"title":"Update instructions"}`)
	expect(created, http.StatusCreated)
	first := decode(created)
	if first.Number != "OPS-1" || first.Status != "К выполнению" || first.Completed || first.Version != 1 {
		t.Fatalf("unexpected first task: %+v", first)
	}
	reader := list(2, tasks)
	if reader.Role != "reader" || reader.CanManage || !reader.Locked ||
		len(reader.Tasks) != 1 || reader.Tasks[0].ID != first.ID ||
		reader.Workflow == nil || reader.Workflow.Restricted || len(reader.Workflow.Statuses) != 4 ||
		reader.Workflow.Statuses[0].ID != first.StatusID {
		t.Fatalf("unexpected list for reader: %+v", reader)
	}
	if owner := list(0, tasks); !owner.CanManage || !owner.Locked || len(owner.Tasks) != 0 || owner.Workflow != nil {
		t.Fatalf("owner without read permission received unexpected list: %+v", owner)
	}
	expect(request(3, http.MethodGet, tasks, ""), http.StatusNotFound)
	// Use the actual registered handler and live membership/query transaction,
	// not a mocked conditional endpoint. An old validator is not access proof.
	conditional := func(actor int, path, validator string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, origin+path, nil)
		req.AddCookie(&http.Cookie{Name: "phara_session", Value: tokens[actor]})
		req.Header.Set("X-Phara-Account", fmt.Sprint(actor+1))
		req.Header.Set("X-Phara-Task-Page-Cache", "1")
		if validator != "" {
			req.Header.Set("If-None-Match", validator)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	cachePath := tasks + "?board=1"
	cached := conditional(2, cachePath, "")
	expect(cached, http.StatusOK)
	validator := cached.Header().Get("ETag")
	if validator == "" || cached.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("authorized task page missing validator")
	}
	matched := conditional(2, cachePath, validator)
	expect(matched, http.StatusNotModified)
	if matched.Body.Len() != 0 || matched.Header().Get("ETag") != validator {
		t.Fatal("conditional body or validator changed")
	}
	otherActor := conditional(1, cachePath, validator)
	expect(otherActor, http.StatusOK)
	if otherActor.Header().Get("ETag") == validator {
		t.Fatal("cross-account conditional accepted")
	}
	deniedCache := conditional(3, cachePath, validator)
	expect(deniedCache, http.StatusNotFound)
	if deniedCache.Header().Get("ETag") != "" {
		t.Fatal("denied actor received validator")
	}
	path := fmt.Sprintf("%s/%d", tasks, first.ID)
	expect(request(0, http.MethodPut, tasks+"/settings", `{"code":"NEW"}`), http.StatusConflict)
	expect(request(0, http.MethodPut, tasks+"/settings", `{"code":"OPS"}`), http.StatusOK)
	expect(request(1, http.MethodGet, fmt.Sprintf("/api/spaces/2/tasks/%d", first.ID), ""), http.StatusNotFound)
	expect(request(3, http.MethodGet, path, ""), http.StatusNotFound)
	expect(request(2, http.MethodPut, path, `{"title":"Reader change","version":1}`), http.StatusForbidden)
	expect(request(1, http.MethodPut, path, `{"title":"Revised instructions","version":1}`), http.StatusOK)
	expect(request(1, http.MethodPut, path, `{"title":"Stale title","version":1}`), http.StatusConflict)
	visible := request(2, http.MethodGet, path, "")
	expect(visible, http.StatusOK)
	current := decode(visible)
	if current.Version != 2 || current.Title != "Revised instructions" || len(current.History) != 2 ||
		current.History[0].Version != 2 || current.History[1].Title != first.Title ||
		current.History[1].Status != "К выполнению" || current.History[1].Author != "editor@example.test" {
		t.Fatalf("unexpected task history: %+v", current)
	}
	if len(current.Statuses) != 4 || current.Statuses[0].ID != first.StatusID || !current.Statuses[0].Start ||
		current.Statuses[1].Name != "В работе" || current.Statuses[3].Name != "Готово" || !current.Statuses[3].Completed {
		t.Fatalf("unexpected status options: %+v", current.Statuses)
	}
	var otherStatus int64
	if err := db.QueryRow(ctx, "SELECT id FROM phara_task_statuses WHERE space_id=2 AND is_start").Scan(&otherStatus); err != nil {
		t.Fatal(err)
	}
	inProgress := fmt.Sprintf(`{"statusId":%d,"version":2}`, current.Statuses[1].ID)
	expect(request(2, http.MethodPut, path, inProgress), http.StatusForbidden)
	expect(request(1, http.MethodPut, path, fmt.Sprintf(`{"title":"Rejected change","statusId":%d,"version":2}`, otherStatus)), http.StatusBadRequest)
	changed := request(1, http.MethodPut, path, inProgress)
	expect(changed, http.StatusOK)
	started := decode(changed)
	if started.Version != 3 || started.Status != "В работе" || started.Title != current.Title {
		t.Fatalf("unexpected status change: %+v", started)
	}
	expect(request(1, http.MethodPut, path, inProgress), http.StatusConflict)
	expect(request(1, http.MethodPut, path, fmt.Sprintf(`{"title":"Updated and finished","statusId":%d,"version":3}`, current.Statuses[3].ID)), http.StatusOK)
	updated := request(2, http.MethodGet, path, "")
	expect(updated, http.StatusOK)
	finished := decode(updated)
	if finished.Version != 4 || finished.Title != "Updated and finished" || finished.Status != "Готово" ||
		len(finished.History) != 4 || finished.History[0].Status != "Готово" ||
		finished.History[1].Status != "В работе" || finished.History[2].Status != "К выполнению" {
		t.Fatalf("unexpected status history: %+v", finished)
	}
	const transitions = tasks + "/transitions"
	initialPolicy := request(0, http.MethodGet, transitions, "")
	expect(initialPolicy, http.StatusOK)
	if !strings.Contains(initialPolicy.Body.String(), `"restricted":false`) {
		t.Fatalf("expected unrestricted default: %s", initialPolicy.Body.String())
	}
	workID, reviewID, doneID := current.Statuses[1].ID, current.Statuses[2].ID, current.Statuses[3].ID
	expect(request(1, http.MethodPut, path, fmt.Sprintf(`{"statusId":%d,"version":4}`, workID)), http.StatusOK)
	rules := fmt.Sprintf(`{"version":1,"restricted":true,"transitions":[{"from":%d,"to":%d},{"from":%d,"to":%d}]}`,
		workID, reviewID, reviewID, doneID)
	expect(request(1, http.MethodGet, transitions, ""), http.StatusForbidden)
	expect(request(1, http.MethodPut, transitions, rules), http.StatusForbidden)
	expect(request(0, http.MethodPut, transitions, rules), http.StatusOK)
	reader = list(2, tasks+"?completion=open&assignee=unassigned")
	workflowForBoard := reader.Workflow
	if workflowForBoard == nil || !workflowForBoard.Restricted || workflowForBoard.Version != 2 ||
		len(workflowForBoard.Statuses) != 4 || len(workflowForBoard.Transitions) != 2 ||
		!slices.Contains(workflowForBoard.Transitions, struct{ From, To int64 }{workID, reviewID}) ||
		!slices.Contains(workflowForBoard.Transitions, struct{ From, To int64 }{reviewID, doneID}) ||
		len(reader.Tasks) != 1 || reader.Tasks[0].StatusID != workID {
		t.Fatalf("board did not receive ordered statuses, rules and the filtered cards: %+v", reader)
	}
	expect(request(0, http.MethodPut, transitions, rules), http.StatusConflict)
	expect(request(0, http.MethodPut, transitions,
		fmt.Sprintf(`{"version":2,"restricted":true,"transitions":[{"from":%d,"to":%d}]}`, workID, otherStatus)), http.StatusBadRequest)
	otherPolicy := request(0, http.MethodGet, "/api/spaces/2/tasks/transitions", "")
	expect(otherPolicy, http.StatusOK)
	if !strings.Contains(otherPolicy.Body.String(), `"restricted":false`) {
		t.Fatalf("rules leaked to another space: %s", otherPolicy.Body.String())
	}
	blocked := request(1, http.MethodPut, path, fmt.Sprintf(`{"title":"Must not save","statusId":%d,"version":5}`, doneID))
	expect(blocked, http.StatusConflict)
	if !strings.Contains(blocked.Body.String(), "task-transition-forbidden") {
		t.Fatalf("unexpected transition error: %s", blocked.Body.String())
	}
	restricted := request(2, http.MethodGet, path, "")
	expect(restricted, http.StatusOK)
	options := decode(restricted)
	if options.Version != 5 || options.Title != finished.Title || len(options.Statuses) != 2 ||
		options.Statuses[0].ID != workID || options.Statuses[1].ID != reviewID {
		t.Fatalf("unexpected task after restricted transition: %+v", options)
	}
	expect(request(1, http.MethodPut, path, fmt.Sprintf(`{"statusId":%d,"version":5}`, reviewID)), http.StatusOK)
	expect(request(1, http.MethodPut, path, fmt.Sprintf(`{"statusId":%d,"version":6}`, doneID)), http.StatusOK)
	expect(request(0, http.MethodPut, transitions, `{"version":2,"restricted":true,"transitions":[]}`), http.StatusOK)
	expect(request(1, http.MethodPut, path, fmt.Sprintf(`{"statusId":%d,"version":7}`, workID)), http.StatusConflict)
	expect(request(1, http.MethodPut, path, fmt.Sprintf(`{"title":"Renamed at the same status","statusId":%d,"version":7}`, doneID)), http.StatusOK)
	expect(request(0, http.MethodPut, transitions, `{"version":3,"restricted":false,"transitions":[]}`), http.StatusOK)
	expect(request(1, http.MethodPut, path, fmt.Sprintf(`{"statusId":%d,"version":8}`, workID)), http.StatusOK)
	policyReplies := make(chan int, 2)
	var policyWriters sync.WaitGroup
	for _, update := range []string{
		`{"version":4,"restricted":false,"transitions":[]}`,
		fmt.Sprintf(`{"version":4,"restricted":true,"transitions":[{"from":%d,"to":%d}]}`, workID, reviewID),
	} {
		policyWriters.Go(func() { policyReplies <- request(0, http.MethodPut, transitions, update).Code })
	}
	policyWriters.Wait()
	close(policyReplies)
	policyResults := make(map[int]int)
	for status := range policyReplies {
		policyResults[status]++
	}
	if policyResults[http.StatusOK] != 1 || policyResults[http.StatusConflict] != 1 {
		t.Fatalf("concurrent rules must yield one save and one conflict: %v", policyResults)
	}

	const parallel = 8
	responses := make(chan *httptest.ResponseRecorder, parallel)
	var writers sync.WaitGroup
	for range parallel {
		writers.Go(func() {
			responses <- request(1, http.MethodPost, tasks, `{"title":"Parallel task"}`)
		})
	}
	writers.Wait()
	close(responses)
	numbers := make(map[string]bool)
	for reply := range responses {
		expect(reply, http.StatusCreated)
		numbers[decode(reply).Number] = true
	}
	for n := 2; n <= parallel+1; n++ {
		if number := fmt.Sprintf("OPS-%d", n); !numbers[number] {
			t.Errorf("missing concurrently allocated number %s", number)
		}
	}
	for n := parallel + 2; n <= 51; n++ {
		expect(request(1, http.MethodPost, tasks, `{"title":"Next task"}`), http.StatusCreated)
	}
	page := list(2, tasks)
	if len(page.Tasks) != 50 || page.Tasks[0].Number != "OPS-51" || page.Next == nil || *page.Next != 2 {
		t.Fatalf("unexpected first page: %d tasks, next=%v", len(page.Tasks), page.Next)
	}
	last := list(2, fmt.Sprintf("%s?before=%d", tasks, *page.Next))
	if len(last.Tasks) != 1 || last.Tasks[0].Number != "OPS-1" || last.Next != nil {
		t.Fatalf("unexpected last page: %+v", last)
	}

	statusPolicy := request(0, http.MethodGet, transitions, "")
	expect(statusPolicy, http.StatusOK)
	var revision struct{ Version int64 }
	if err := json.Unmarshal(statusPolicy.Body.Bytes(), &revision); err != nil {
		t.Fatal(err)
	}
	settingsUpdate := func(version, startID int64, completedIDs string) string {
		return fmt.Sprintf(`{"version":%d,"restricted":false,"transitions":[],"startStatusId":%d,"completedStatusIds":%s}`,
			version, startID, completedIDs)
	}
	completedIDs := fmt.Sprintf("[%d,%d]", workID, doneID)
	validUpdate := settingsUpdate(revision.Version, reviewID, completedIDs)
	expect(request(1, http.MethodPut, transitions, validUpdate), http.StatusForbidden)
	expect(request(0, http.MethodPut, transitions, settingsUpdate(revision.Version, otherStatus, completedIDs)), http.StatusBadRequest)
	expect(request(0, http.MethodPut, transitions, settingsUpdate(revision.Version, reviewID, "[]")), http.StatusBadRequest)
	expect(request(0, http.MethodPut, transitions,
		settingsUpdate(revision.Version, reviewID, fmt.Sprintf("[%d]", otherStatus))), http.StatusBadRequest)
	expect(request(0, http.MethodPut, transitions, validUpdate), http.StatusOK)
	expect(request(0, http.MethodPut, transitions, validUpdate), http.StatusConflict)

	done := list(2, tasks+"?completion=completed")
	if len(done.Tasks) != 1 || done.Tasks[0].Number != "OPS-1" || done.Tasks[0].Status != "В работе" ||
		!done.Tasks[0].Completed || done.Next != nil {
		t.Fatalf("existing task did not follow its current status settings: %+v", done)
	}
	open := list(2, tasks+"?completion=open&before=3")
	if len(open.Tasks) != 1 || open.Tasks[0].Number != "OPS-2" || open.Tasks[0].Status != "К выполнению" {
		t.Fatalf("changing the start status moved an existing task: %+v", open)
	}
	expect(request(0, http.MethodPut, transitions, fmt.Sprintf(`{"version":%d,"restricted":false,"transitions":[]}`, revision.Version+1)), http.StatusOK)
	newTask := request(1, http.MethodPost, tasks, `{"title":"Task with a different start"}`)
	expect(newTask, http.StatusCreated)
	review := decode(newTask)
	if review.Number != "OPS-52" || review.StatusID != reviewID || review.Completed {
		t.Fatalf("new task did not use configured start status: %+v", review)
	}
	reviewPath := fmt.Sprintf("%s/%d", tasks, review.ID)
	expect(request(1, http.MethodPut, reviewPath, fmt.Sprintf(`{"statusId":%d,"version":1}`, doneID)), http.StatusOK)
	done = list(2, tasks+"?completion=completed")
	if len(done.Tasks) != 2 || done.Tasks[0].Number != "OPS-52" || done.Tasks[1].Number != "OPS-1" {
		t.Fatalf("expected tasks in both completed statuses: %+v", done)
	}
	expect(request(2, http.MethodGet, tasks+"?completion=bad", ""), http.StatusBadRequest)

	var workflow struct{ Version int64 }
	response := request(0, http.MethodGet, transitions, "")
	expect(response, http.StatusOK)
	if err := json.Unmarshal(response.Body.Bytes(), &workflow); err != nil {
		t.Fatal(err)
	}
	changeList := func(lastID int64, lastName, newName string) string {
		return fmt.Sprintf(`{"version":%d,"restricted":false,"transitions":[],"statusOrder":[
			{"id":%d,"name":"Завершено"},{"id":%d,"name":"На проверке"},
			{"id":%d,"name":"В работе"},{"id":%d,"name":%q}],"newStatus":%q}`,
			workflow.Version, doneID, reviewID, workID, lastID, lastName, newName)
	}
	expect(request(0, http.MethodPut, transitions, changeList(otherStatus, "К выполнению", "Отменено")), http.StatusBadRequest)
	expect(request(0, http.MethodPut, transitions, changeList(first.StatusID, "завершено", "Отменено")), http.StatusBadRequest)
	expect(request(0, http.MethodPut, transitions, changeList(first.StatusID, "К выполнению", "В работе")), http.StatusBadRequest)
	writeList := request(0, http.MethodPut, transitions, changeList(first.StatusID, "К выполнению", "Отменено"))
	expect(writeList, http.StatusOK)
	expect(request(0, http.MethodPut, transitions, changeList(first.StatusID, "К выполнению", "Отменено")), http.StatusConflict)

	after := request(2, http.MethodGet, reviewPath, "")
	expect(after, http.StatusOK)
	cardAfter := decode(after)
	if cardAfter.StatusID != doneID || cardAfter.Status != "Завершено" || !cardAfter.Completed ||
		cardAfter.Version != 2 || cardAfter.History[0].Status != "Готово" || cardAfter.History[0].StatusID != doneID {
		t.Fatalf("renaming a status changed the card identity or history: %+v", cardAfter)
	}
	statuses := cardAfter.Statuses
	if len(statuses) != 5 || statuses[0].ID != doneID || statuses[1].ID != reviewID ||
		!statuses[1].Start || !statuses[2].Completed || statuses[4].Name != "Отменено" {
		t.Fatalf("unexpected ordered status list: %+v", statuses)
	}
	expect(request(1, http.MethodPut, reviewPath, `{"title":"Same status after rename","version":2}`), http.StatusOK)
	after = request(2, http.MethodGet, reviewPath, "")
	expect(after, http.StatusOK)
	history := decode(after).History
	if history[0].StatusID != history[1].StatusID || history[0].Status != "Завершено" || history[1].Status != "Готово" {
		t.Fatalf("status rename must preserve the identity across history snapshots: %+v", history)
	}
	expect(request(1, http.MethodPut, reviewPath,
		fmt.Sprintf(`{"statusId":%d,"version":3}`, statuses[4].ID)), http.StatusOK)

	response = request(0, http.MethodGet, transitions, "")
	expect(response, http.StatusOK)
	if err := json.Unmarshal(response.Body.Bytes(), &workflow); err != nil {
		t.Fatal(err)
	}
	configured := fmt.Sprintf(`{"version":%d,"restricted":true,"startStatusId":%d,
		"completedStatusIds":[%d],"transitions":[{"from":%d,"to":%d},{"from":%d,"to":%d}]}`,
		workflow.Version, workID, doneID, workID, reviewID, reviewID, doneID)
	expect(request(0, http.MethodPut, transitions, configured), http.StatusOK)
	workflow.Version++
	const archive = transitions + "/archive"
	archiveInput := func(source, replacement, count int64) string {
		return fmt.Sprintf(`{"version":%d,"statusId":%d,"replacementId":%d,"expectedCount":%d}`,
			workflow.Version, source, replacement, count)
	}
	expect(request(1, http.MethodPost, archive, archiveInput(workID, reviewID, 1)), http.StatusForbidden)
	expect(request(0, http.MethodPost, archive, archiveInput(workID, otherStatus, 1)), http.StatusBadRequest)
	expect(request(0, http.MethodPost, archive, archiveInput(doneID, reviewID, 0)), http.StatusBadRequest)
	expect(request(0, http.MethodPost, archive, archiveInput(workID, reviewID, 0)), http.StatusConflict)
	active := request(2, http.MethodGet, path, "")
	expect(active, http.StatusOK)
	beforeMove := decode(active)
	if beforeMove.StatusID != workID {
		t.Fatalf("rejected archive moved the card: %+v", beforeMove)
	}
	assignedBeforeMove := request(1, http.MethodPut, path,
		fmt.Sprintf(`{"assigneeId":2,"version":%d}`, beforeMove.Version))
	expect(assignedBeforeMove, http.StatusOK)
	beforeMove = decode(assignedBeforeMove)
	archived := request(0, http.MethodPost, archive, archiveInput(workID, reviewID, 1))
	expect(archived, http.StatusOK)
	expect(request(0, http.MethodPost, archive, archiveInput(workID, reviewID, 1)), http.StatusConflict)
	active = request(2, http.MethodGet, path, "")
	expect(active, http.StatusOK)
	moved := decode(active)
	if moved.StatusID != reviewID || moved.Version != beforeMove.Version+1 ||
		moved.History[0].Author != "owner@example.test" || moved.History[1].StatusID != workID ||
		moved.History[0].AssigneeEmail == nil || *moved.History[0].AssigneeEmail != "editor@example.test" ||
		moved.AssigneeID == nil || *moved.AssigneeID != 2 || len(moved.Assignees) != 0 ||
		len(moved.Statuses) != 2 || moved.Statuses[0].ID != doneID || moved.Statuses[1].ID != reviewID {
		t.Fatalf("invalid archived status transfer or surviving rules: %+v", moved)
	}
	reader = list(2, tasks+"?before=2")
	workflowForBoard = reader.Workflow
	if workflowForBoard == nil || workflowForBoard.Version != workflow.Version+1 ||
		len(workflowForBoard.Statuses) != 4 || workflowForBoard.Statuses[0].ID != doneID ||
		workflowForBoard.Statuses[1].ID != reviewID ||
		slices.ContainsFunc(workflowForBoard.Statuses, func(status struct {
			ID   int64
			Name string
		}) bool {
			return status.ID == workID
		}) ||
		len(reader.Tasks) != 1 || reader.Tasks[0].StatusID != reviewID {
		t.Fatalf("board still shows the archived status or a stale card: %+v", reader)
	}
	expect(request(1, http.MethodPut, path,
		fmt.Sprintf(`{"statusId":%d,"version":%d}`, workID, moved.Version)), http.StatusBadRequest)
	newTask = request(1, http.MethodPost, tasks, `{"title":"Task after replacing the start status"}`)
	expect(newTask, http.StatusCreated)
	if next := decode(newTask); next.StatusID != reviewID {
		t.Fatalf("replacement did not inherit starting status: %+v", next)
	}
	expect(request(0, http.MethodPut, transitions,
		fmt.Sprintf(`{"version":%d,"restricted":false,"transitions":[],"newStatus":"В работе"}`, workflow.Version+1)), http.StatusOK)
	active = request(2, http.MethodGet, path, "")
	expect(active, http.StatusOK)
	reused := decode(active).Statuses
	if last := reused[len(reused)-1]; last.Name != "В работе" || last.ID == workID {
		t.Fatalf("a reused status name must receive a new identity: %+v", reused)
	}

	{
		const otherTasks = "/api/spaces/2/tasks"
		if _, err := db.Exec(ctx, `INSERT INTO phara_teams(name) VALUES ('Operations A'),('Operations B'),('Other editors');
			INSERT INTO phara_team_members(team_id,account_id,is_leader) VALUES
				(3,1,true),(4,1,true),(5,4,false);
			INSERT INTO phara_space_teams(space_id,team_id,role) VALUES (2,5,'editor')`); err != nil {
			t.Fatal(err)
		}
		save := func(route string, version, assignee int) *httptest.ResponseRecorder {
			return request(1, http.MethodPut, route, fmt.Sprintf(`{"assigneeId":%d,"version":%d}`, assignee, version))
		}
		for _, invalid := range []int{3, 4, -1} {
			rejected := save(path, moved.Version, invalid)
			expect(rejected, http.StatusBadRequest)
			if !strings.Contains(rejected.Body.String(), "task-assignee") {
				t.Fatalf("unexpected assignment error for account %d: %s", invalid, rejected.Body)
			}
		}
		expect(request(2, http.MethodPut, path, fmt.Sprintf(`{"assigneeId":2,"version":%d}`, moved.Version)), http.StatusForbidden)
		otherCreated := request(1, http.MethodPost, otherTasks, `{"title":"Task in another space"}`)
		expect(otherCreated, http.StatusCreated)
		otherPath := fmt.Sprintf("%s/%d", otherTasks, decode(otherCreated).ID)
		expect(save(otherPath, 1, 4), http.StatusOK)

		addToOperations := func(team int) {
			t.Helper()
			expect(request(0, http.MethodPut, fmt.Sprintf("/api/auth/teams/%d/members", team),
				`{"email":"outsider@example.test"}`), http.StatusOK)
			expect(request(0, http.MethodPut, fmt.Sprintf("/api/spaces/1/teams/%d", team), `{"role":"editor"}`), http.StatusOK)
		}
		addToOperations(3)
		addToOperations(4)
		editorView := request(1, http.MethodGet, path, "")
		expect(editorView, http.StatusOK)
		choices := decode(editorView).Assignees
		if len(choices) != 3 || choices[1].ID != 4 || choices[1].Email != "outsider@example.test" {
			t.Fatalf("unexpected eligible assignees: %+v", choices)
		}
		assigned := save(path, moved.Version, 4)
		expect(assigned, http.StatusOK)
		current := decode(assigned)
		if current.AssigneeID == nil || *current.AssigneeID != 4 || current.AssigneeEmail == nil ||
			*current.AssigneeEmail != "outsider@example.test" {
			t.Fatalf("unexpected assignment: %+v", current)
		}
		containsUnassigned := func() bool {
			return slices.ContainsFunc(list(2, tasks+"?assignee=unassigned&before=2").Tasks, func(card cardResult) bool {
				return card.ID == first.ID
			})
		}
		if containsUnassigned() {
			t.Fatal("assigned task appeared in the unassigned list")
		}
		const removeA = "/api/auth/teams/3/members/4"
		const removeB = "/api/auth/teams/4/members/4"
		expect(request(0, http.MethodDelete, removeA, ""), http.StatusOK)
		stillAssigned := request(2, http.MethodGet, path, "")
		expect(stillAssigned, http.StatusOK)
		if still := decode(stillAssigned); still.AssigneeID == nil || *still.AssigneeID != 4 || still.Version != current.Version {
			t.Fatalf("assignment changed while a second grant remained: %+v", still)
		}
		expect(request(0, http.MethodDelete, removeB, ""), http.StatusOK)

		checkCleared := func(version int) cardResult {
			t.Helper()
			cleared := request(2, http.MethodGet, path, "")
			expect(cleared, http.StatusOK)
			card := decode(cleared)
			if card.AssigneeID != nil || card.AssigneeEmail != nil || card.Version != version+1 ||
				card.History[0].Author != "owner@example.test" || card.History[0].AssigneeEmail != nil ||
				card.History[1].AssigneeEmail == nil || *card.History[1].AssigneeEmail != "outsider@example.test" ||
				!containsUnassigned() {
				t.Fatalf("assignment removal was not reflected in the card, history and list: %+v", card)
			}
			return card
		}
		cleared := checkCleared(current.Version)
		expect(save(path, current.Version, 2), http.StatusConflict)
		expect(save(path, cleared.Version, 4), http.StatusBadRequest)
		otherCard := request(1, http.MethodGet, otherPath, "")
		expect(otherCard, http.StatusOK)
		if other := decode(otherCard); other.AssigneeID == nil || *other.AssigneeID != 4 || other.Version != 2 {
			t.Fatalf("assignment in another space was changed: %+v", other)
		}

		addToOperations(3)
		addToOperations(4)
		assigned = save(path, cleared.Version, 4)
		expect(assigned, http.StatusOK)
		current = decode(assigned)
		removed := make(chan *httptest.ResponseRecorder, 2)
		for _, route := range []string{removeA, removeB} {
			go func() { removed <- request(0, http.MethodDelete, route, "") }()
		}
		expect(<-removed, http.StatusOK)
		expect(<-removed, http.StatusOK)
		cleared = checkCleared(current.Version)

		addToOperations(3)
		assigned = save(path, cleared.Version, 4)
		expect(assigned, http.StatusOK)
		expect(request(0, http.MethodPut, "/api/spaces/1/teams/3", `{"role":"reader"}`), http.StatusOK)
		cleared = checkCleared(decode(assigned).Version)

		addToOperations(3)
		assigned = save(path, cleared.Version, 4)
		expect(assigned, http.StatusOK)
		expect(request(0, http.MethodPut, "/api/spaces/1/domains", `{"domains":[]}`), http.StatusOK)
		expect(request(0, http.MethodPut, "/api/spaces/1/domains", `{"domains":["example.test"]}`), http.StatusOK)
		cleared = checkCleared(decode(assigned).Version)

		expect(save(path, cleared.Version, 2), http.StatusOK)
		expect(save(path, cleared.Version+1, 0), http.StatusOK)
		if !containsUnassigned() {
			t.Fatal("manually unassigned task did not reappear in the unassigned list")
		}
	}

	const documents = "/api/spaces/1/documents"
	const otherDocuments = "/api/spaces/2/documents"
	createDocument := func(route, title string, publish bool) (int64, string) {
		t.Helper()
		created := request(1, http.MethodPost, route, fmt.Sprintf(`{"title":%q,"mode":"manual"}`, title))
		expect(created, http.StatusCreated)
		var doc struct{ ID int64 }
		if err := json.Unmarshal(created.Body.Bytes(), &doc); err != nil {
			t.Fatal(err)
		}
		path := fmt.Sprintf("%s/%d", route, doc.ID)
		if publish {
			expect(request(1, http.MethodPost, path+"/publish", `{"revision":1,"baseVersion":0,"generation":1}`), http.StatusOK)
		}
		return doc.ID, path
	}
	docID, docPath := createDocument(documents, "Runbook local", true)
	draftID, draftPath := createDocument(documents, "Runbook draft", false)
	otherDocID, _ := createDocument(otherDocuments, "Runbook other", true)
	targets := request(1, http.MethodGet, "/api/document-link-targets?space=1&q=Runbook", "")
	expect(targets, http.StatusOK)
	var candidates []struct{ DocumentID int64 }
	if err := json.Unmarshal(targets.Body.Bytes(), &candidates); err != nil || len(candidates) != 1 || candidates[0].DocumentID != docID {
		t.Fatalf("unexpected scoped link candidates: %s (%v)", targets.Body, err)
	}
	for _, query := range []string{"Runbook local", fmt.Sprint(docID), fmt.Sprintf("№ %d", docID)} {
		path := "/api/document-link-targets?editable=1&q=" + url.QueryEscape(query)
		for _, actor := range []int{1, 2} {
			targets := request(actor, http.MethodGet, path, "")
			expect(targets, http.StatusOK)
			if err := json.Unmarshal(targets.Body.Bytes(), &candidates); err != nil {
				t.Fatal(err)
			}
			if actor == 1 && (len(candidates) == 0 || candidates[0].DocumentID != docID) || actor == 2 && len(candidates) != 0 {
				t.Fatalf("unexpected editable documents for actor %d, query %q: %s", actor, query, targets.Body)
			}
		}
	}

	createdLinkTask := request(1, http.MethodPost, tasks, `{"title":"Update runbook"}`)
	expect(createdLinkTask, http.StatusCreated)
	linkTask := decode(createdLinkTask)
	linkPath := fmt.Sprintf("%s/%d", tasks, linkTask.ID)
	linkInput := func(document int64, version int, linked bool) string {
		return fmt.Sprintf(`{"version":%d,"documentLink":{"documentId":%d,"linked":%t}}`, version, document, linked)
	}
	expect(request(2, http.MethodPut, linkPath, linkInput(docID, 1, true)), http.StatusForbidden)
	expect(request(1, http.MethodPut, linkPath, linkInput(otherDocID, 1, true)), http.StatusBadRequest)
	expect(request(1, http.MethodPut, linkPath, linkInput(draftID, 1, true)), http.StatusBadRequest)
	expect(request(1, http.MethodGet, draftPath+"/tasks", ""), http.StatusNotFound)
	expect(request(0, http.MethodDelete, "/api/spaces/1/teams/3", ""), http.StatusOK)
	expect(request(3, http.MethodGet, docPath+"/tasks", ""), http.StatusNotFound)
	expect(request(2, http.MethodGet, fmt.Sprintf("%s/%d/tasks", documents, otherDocID), ""), http.StatusNotFound)

	expect(request(1, http.MethodPut, linkPath, linkInput(docID, 1, true)), http.StatusOK)
	expect(request(1, http.MethodPut, linkPath, linkInput(docID, 1, false)), http.StatusConflict)
	same := request(1, http.MethodPut, linkPath, linkInput(docID, 2, true))
	expect(same, http.StatusOK)
	if decode(same).Version != 2 {
		t.Fatal("linking the same document twice created an extra version")
	}
	readLinked := request(2, http.MethodGet, linkPath, "")
	expect(readLinked, http.StatusOK)
	linked := decode(readLinked)
	added := linked.History[0].DocumentChange
	if len(linked.Documents) != 1 || linked.Documents[0].DocumentID != docID ||
		added == nil || added.DocumentID != docID || added.Title != "Runbook local" || !added.Linked ||
		linked.History[0].Author != "editor@example.test" || len(linked.History) != 2 {
		t.Fatalf("unexpected document links or history: %+v", linked)
	}
	assertBacklinks := func(status string, archived bool) {
		t.Helper()
		rec := request(2, http.MethodGet, docPath+"/tasks", "")
		expect(rec, http.StatusOK)
		var found []struct {
			ID       int64
			Status   string
			Archived bool
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &found); err != nil || found == nil {
			t.Fatalf("could not read linked tasks: %s (%v)", rec.Body, err)
		}
		if status == "" && len(found) != 0 ||
			status != "" && (len(found) != 1 || found[0].ID != linkTask.ID || found[0].Status != status || found[0].Archived != archived) {
			t.Fatalf("linked tasks for status %q: %+v", status, found)
		}
	}
	assertBacklinks(linked.Status, false)
	expect(request(1, http.MethodPut, linkPath, fmt.Sprintf(`{"version":2,"statusId":%d}`, doneID)), http.StatusOK)
	assertBacklinks("Завершено", false)

	expect(request(1, http.MethodPut, docPath+"/draft",
		`{"title":"Runbook renamed","body":{"type":"doc","content":[{"type":"paragraph"}]},"baseVersion":1,"revision":0,"generation":1}`), http.StatusOK)
	expect(request(1, http.MethodPost, docPath+"/publish", `{"revision":1,"baseVersion":1,"generation":1}`), http.StatusOK)
	readLinked = request(2, http.MethodGet, linkPath, "")
	expect(readLinked, http.StatusOK)
	renamed := decode(readLinked)
	if len(renamed.Documents) != 1 || renamed.Documents[0].Title != "Runbook renamed" ||
		renamed.History[1].DocumentChange == nil || renamed.History[1].DocumentChange.Title != "Runbook local" {
		t.Fatalf("renaming a document changed its link or historical title: %+v", renamed)
	}
	const editorGrant = "/api/spaces/1/teams/3"
	expect(request(0, http.MethodPut, editorGrant, `{"role":"editor"}`), http.StatusOK)
	archiveStatus := reused[len(reused)-1]
	prepared := request(1, http.MethodPut, linkPath,
		fmt.Sprintf(`{"version":%d,"statusId":%d,"assigneeId":4}`, renamed.Version, archiveStatus.ID))
	expect(prepared, http.StatusOK)
	beforeArchive := decode(prepared)
	setArchive := func(actor, version int, archived bool) *httptest.ResponseRecorder {
		return request(actor, http.MethodPut, linkPath, fmt.Sprintf(`{"version":%d,"archived":%t}`, version, archived))
	}
	expect(setArchive(2, beforeArchive.Version, true), http.StatusForbidden)
	expect(request(1, http.MethodPut, linkPath,
		fmt.Sprintf(`{"version":%d,"archived":true,"title":"Combined edit"}`, beforeArchive.Version)), http.StatusBadRequest)
	expect(setArchive(1, beforeArchive.Version, true), http.StatusOK)
	expect(setArchive(1, beforeArchive.Version, false), http.StatusConflict)

	readArchived := request(2, http.MethodGet, linkPath, "")
	expect(readArchived, http.StatusOK)
	archivedCard := decode(readArchived)
	if !archivedCard.Archived || archivedCard.Version != beforeArchive.Version+1 ||
		archivedCard.Number != beforeArchive.Number || archivedCard.StatusID != beforeArchive.StatusID ||
		len(archivedCard.Documents) != 1 || archivedCard.Documents[0].DocumentID != docID ||
		archivedCard.AssigneeID == nil || *archivedCard.AssigneeID != 4 ||
		archivedCard.History[0].Author != "editor@example.test" ||
		archivedCard.History[0].ArchiveChange == nil || !*archivedCard.History[0].ArchiveChange {
		t.Fatalf("archived card lost its data or history: %+v", archivedCard)
	}
	repeatedArchive := setArchive(1, archivedCard.Version, true)
	expect(repeatedArchive, http.StatusOK)
	if decode(repeatedArchive).Version != archivedCard.Version {
		t.Fatalf("archiving twice added a revision: %s", repeatedArchive.Body)
	}
	expect(setArchive(2, archivedCard.Version, false), http.StatusForbidden)
	for _, body := range []string{
		fmt.Sprintf(`{"version":%d,"statusId":%d}`, archivedCard.Version, doneID),
		linkInput(docID, archivedCard.Version, false),
	} {
		rejected := request(1, http.MethodPut, linkPath, body)
		expect(rejected, http.StatusConflict)
		if !strings.Contains(rejected.Body.String(), "task-archived") {
			t.Fatalf("unexpected archived card error: %s", rejected.Body)
		}
	}
	containsTask := func(path string) bool {
		t.Helper()
		return slices.ContainsFunc(list(2, path).Tasks, func(card cardResult) bool { return card.ID == linkTask.ID })
	}
	if containsTask(tasks) || !containsTask(tasks+"?archive=archived&completion=open") ||
		containsTask(tasks+"?archive=archived&completion=completed") {
		t.Fatal("archive and completion filters do not reflect the archived card")
	}
	expect(request(2, http.MethodGet, tasks+"?archive=invalid", ""), http.StatusBadRequest)
	assertBacklinks(archiveStatus.Name, true)

	expect(request(0, http.MethodPut, editorGrant, `{"role":"reader"}`), http.StatusOK)
	response = request(0, http.MethodGet, transitions, "")
	expect(response, http.StatusOK)
	if err := json.Unmarshal(response.Body.Bytes(), &workflow); err != nil {
		t.Fatal(err)
	}
	expect(request(0, http.MethodPost, archive, archiveInput(archiveStatus.ID, doneID, 1)), http.StatusOK)
	assertBacklinks("Завершено", true)
	readArchived = request(2, http.MethodGet, linkPath, "")
	expect(readArchived, http.StatusOK)
	updatedArchived := decode(readArchived)
	if !updatedArchived.Archived || updatedArchived.AssigneeID != nil || updatedArchived.StatusID != doneID ||
		updatedArchived.Version != archivedCard.Version+2 || updatedArchived.History[0].ArchiveChange != nil ||
		updatedArchived.History[1].ArchiveChange != nil {
		t.Fatalf("space policy failed to update the archived card: %+v", updatedArchived)
	}

	expect(setArchive(1, updatedArchived.Version, false), http.StatusOK)
	assertBacklinks("Завершено", false)
	if !containsTask(tasks+"?archive=active&completion=completed") || containsTask(tasks+"?archive=archived") {
		t.Fatal("restored card is missing from the working list or remains in the archive")
	}
	restoredResponse := request(2, http.MethodGet, linkPath, "")
	expect(restoredResponse, http.StatusOK)
	restored := decode(restoredResponse)
	if restored.Archived || restored.ID != archivedCard.ID || restored.Version != updatedArchived.Version+1 ||
		restored.History[0].ArchiveChange == nil || *restored.History[0].ArchiveChange {
		t.Fatalf("restoration did not preserve the card and record its event: %+v", restored)
	}
	expect(request(1, http.MethodPut, linkPath, linkInput(docID, restored.Version, false)), http.StatusOK)
	assertBacklinks("", false)
	readLinked = request(2, http.MethodGet, linkPath, "")
	expect(readLinked, http.StatusOK)
	unlinked := decode(readLinked)
	removed := unlinked.History[0].DocumentChange
	if removed == nil || removed.Linked || removed.Title != "Runbook renamed" || len(unlinked.Documents) != 0 {
		t.Fatalf("unexpected history after removing a document link: %+v", unlinked)
	}

	verifyTaskHierarchy(t, request, doneID)
	verifyTaskDependencies(t, request, reviewID, doneID, first.StatusID)
	verifyTaskViews(t, request)
	verifyTaskPersonalFilters(t, request)
	verifyTaskComments(t, request)
	verifyTaskNotifications(t, request)
	verifyTaskCommentMentions(t, request)
	verifyInlineCommentIdentity(t, request)
	verifySpaceTimeZone(t, request)
	verifyTaskDateFields(t, request)
	verifyTaskDeadlineNotifications(t, ctx, db, request)
	verifyTaskSearch(t, request)
	verifyTaskTextFields(t, request)
	verifyTaskCLIReads(t, ctx, db, mux, request)
	verifyTaskCLIWrites(t, ctx, db, mux, request)
	t.Run("bulk actions", func(t *testing.T) { verifyTaskBulk(t, ctx, db, request) })
	t.Run("attachments", func(t *testing.T) { verifyTaskAttachments(t, ctx, db, request, upload, attachmentLimit) })
	t.Run("copy tasks", func(t *testing.T) { verifyTaskCopies(t, ctx, db, request, upload) })
	t.Run("custom field filters", func(t *testing.T) { verifyTaskFieldFilters(t, ctx, db, request) })
	t.Run("task timeline", func(t *testing.T) { verifyTaskTimeline(t, ctx, db, request) })
	t.Run("task board fields", func(t *testing.T) { verifyTaskBoardFields(t, ctx, db, request) })
	t.Run("task description mentions", func(t *testing.T) { verifyTaskDescriptionMentions(t, ctx, db, mux, request) })
	t.Run("auth recovery revocation", func(t *testing.T) { verifyAccountRecoverySecurity(t, ctx, db, app, mux) })
}

func verifySpaceTimeZone(t *testing.T, request func(int, string, string, string) *httptest.ResponseRecorder) {
	t.Helper()
	const space = "/api/spaces/1"
	const change = space + "/time-zone"
	const value = `{"timeZone":"Asia/Vladivostok"}`
	send := func(actor int, method, path, body string, status int) string {
		t.Helper()
		rec := request(actor, method, path, body)
		if rec.Code != status {
			t.Fatalf("%s %s: got HTTP %d, want %d: %s", method, path, rec.Code, status, rec.Body)
		}
		return rec.Body.String()
	}
	read := func(actor int, path, expected string) {
		t.Helper()
		body := send(actor, http.MethodGet, path, "", http.StatusOK)
		var result struct{ TimeZone string }
		if err := json.Unmarshal([]byte(body), &result); err != nil || result.TimeZone != expected {
			t.Fatalf("time zone = %q, want %q (%v)", result.TimeZone, expected, err)
		}
	}
	read(2, space, "Asia/Yekaterinburg")
	send(1, http.MethodPut, change, value, http.StatusNotFound)
	send(2, http.MethodPut, change, value, http.StatusNotFound)
	for _, invalid := range []string{`{}`, `{"timeZone":"Invalid/City"}`, `{"timeZone":"UTC+99"}`, `{"timeZone":"localtime"}`} {
		body := send(0, http.MethodPut, change, invalid, http.StatusBadRequest)
		if !strings.Contains(body, `"error":"space-time-zone"`) {
			t.Fatalf("wrong validation response: %s", body)
		}
	}
	read(2, space, "Asia/Yekaterinburg")
	send(0, http.MethodPut, change, value, http.StatusOK)
	send(0, http.MethodPut, change, value, http.StatusOK)
	read(2, space, "Asia/Vladivostok")
	read(1, "/api/spaces/2", "Asia/Yekaterinburg")
	audit := send(0, http.MethodGet, space+"/audit", "", http.StatusOK)
	if strings.Count(audit, `"action":"space.time-zone"`) != 1 {
		t.Fatalf("expected one audit event for the actual change: %s", audit)
	}
}

func verifyTaskCommentMentions(t *testing.T, request func(int, string, string, string) *httptest.ResponseRecorder) {
	t.Helper()
	const tasks = "/api/spaces/2/tasks"
	const inbox = "/api/task-notifications"
	const grant = "/api/spaces/2/teams/2"
	type person struct {
		ID    int64
		Email string
	}
	type comment struct {
		ID, Version int64
		Body        *string
		Mentions    []person
	}
	type note struct {
		ID, TaskID, CommentID int64
		Kind                  string
		ReadAt                *time.Time
	}
	send := func(actor int, method, path, body string, status int, dest any) {
		t.Helper()
		rec := request(actor, method, path, body)
		if rec.Code != status {
			t.Fatalf("%s %s: got HTTP %d, want %d: %s", method, path, rec.Code, status, rec.Body)
		}
		if dest != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), dest); err != nil {
				t.Fatal(err)
			}
		}
	}
	var card struct{ ID int64 }
	send(1, http.MethodPost, tasks, `{"title":"Addressed notes"}`, http.StatusCreated, &card)
	task := fmt.Sprintf("%s/%d", tasks, card.ID)
	comments := task + "/comments"
	commentPath := func(id int64) string { return fmt.Sprintf("%s/%d", comments, id) }
	activeNotes := func() []note {
		t.Helper()
		var result struct{ Notifications []note }
		send(2, http.MethodGet, inbox, "", http.StatusOK, &result)
		return slices.DeleteFunc(result.Notifications, func(n note) bool { return n.TaskID != card.ID })
	}
	var recipients []person
	send(2, http.MethodGet, comments+"/mention-targets", "", http.StatusForbidden, nil)
	send(1, http.MethodGet, comments+"/mention-targets?q=READER", "", http.StatusOK, &recipients)
	if !slices.Equal(recipients, []person{{3, "reader@example.test"}}) {
		t.Fatalf("unexpected mention targets: %+v", recipients)
	}
	send(2, http.MethodPut, task+"/watch", `{"watching":true}`, http.StatusOK, nil)
	send(2, http.MethodPut, task+"/notifications", `{"muted":true}`, http.StatusOK, nil)
	send(1, http.MethodPost, comments, `{"requestId":"first","body":"Invalid recipient","mentionIds":[99999]}`, http.StatusBadRequest, nil)
	var first, retried comment
	const addressed = `{"requestId":"first","body":"Please review","mentionIds":[3,3]}`
	send(1, http.MethodPost, comments, addressed, http.StatusOK, &first)
	send(1, http.MethodPost, comments, addressed, http.StatusOK, &retried)
	notes := activeNotes()
	if first.ID != retried.ID || !slices.Equal(first.Mentions, recipients) || len(notes) != 1 || notes[0].Kind != "mention" || notes[0].CommentID != first.ID {
		t.Fatalf("muted watcher should receive one direct mention: %+v %+v", first, notes)
	}
	read := fmt.Sprintf("%s/%d/read", inbox, notes[0].ID)
	send(2, http.MethodPut, read, "", http.StatusOK, nil)
	send(1, http.MethodPut, commentPath(first.ID), `{"version":1,"body":"Please review the new plan"}`, http.StatusOK, &retried)
	if notes = activeNotes(); len(notes) != 1 || notes[0].ReadAt == nil || !slices.Equal(retried.Mentions, recipients) {
		t.Fatalf("a text-only edit resent the mention: %+v %+v", retried, notes)
	}
	var cleared comment
	send(1, http.MethodPut, commentPath(first.ID), `{"version":2,"body":"Please review the new plan","mentionIds":[]}`, http.StatusOK, &cleared)
	if len(cleared.Mentions) != 0 || cleared.Version != 3 || len(activeNotes()) != 0 {
		t.Fatalf("removing a mention left the mention-only notification visible: %+v", cleared)
	}
	send(2, http.MethodPut, task+"/notifications", `{"muted":false}`, http.StatusOK, nil)
	var ordinary, anchor comment
	send(1, http.MethodPost, comments, `{"requestId":"anchor","body":"Addressed while watching"}`, http.StatusOK, &ordinary)
	notes = activeNotes()
	if len(notes) != 1 || notes[0].Kind != "comment" || notes[0].CommentID != ordinary.ID {
		t.Fatalf("expected the original comment notification: %+v", notes)
	}
	send(2, http.MethodPut, fmt.Sprintf("%s/%d/read", inbox, notes[0].ID), "", http.StatusOK, nil)
	send(1, http.MethodPut, commentPath(ordinary.ID), `{"version":1,"body":"Addressed while watching","mentionIds":[3]}`, http.StatusOK, &anchor)
	if notes = activeNotes(); len(notes) != 1 || notes[0].Kind != "mention" || notes[0].CommentID != anchor.ID {
		t.Fatalf("an unmuted watcher received both notification kinds: %+v", notes)
	}
	if notes[0].ReadAt != nil || anchor.Version != 2 {
		t.Fatalf("a new address on a read comment should notify again: %+v %+v", notes[0], anchor)
	}
	anchorNote := notes[0].ID
	send(2, http.MethodPut, task+"/notifications", `{"muted":true}`, http.StatusOK, nil)
	for i := range 31 {
		send(1, http.MethodPost, comments, fmt.Sprintf(`{"requestId":"mention-page-%d","body":"A later comment"}`, i), http.StatusOK, nil)
	}
	var page struct{ Comments []comment }
	send(2, http.MethodGet, comments, "", http.StatusOK, &page)
	contains := func(rows []comment, id int64) bool {
		return slices.ContainsFunc(rows, func(c comment) bool { return c.ID == id })
	}
	if len(page.Comments) != 30 || contains(page.Comments, anchor.ID) {
		t.Fatal("target must be older than the newest page")
	}
	anchored := fmt.Sprintf("%s?at=%d", comments, anchor.ID)
	send(2, http.MethodGet, anchored, "", http.StatusOK, &page)
	if len(page.Comments) == 0 || page.Comments[len(page.Comments)-1].ID != anchor.ID {
		t.Fatalf("did not load the older anchored comment: %+v", page)
	}
	send(0, http.MethodDelete, grant, "", http.StatusOK, nil)
	send(2, http.MethodGet, anchored, "", http.StatusNotFound, nil)
	send(1, http.MethodGet, comments+"/mention-targets?q=reader", "", http.StatusOK, &recipients)
	if len(recipients) != 0 || len(activeNotes()) != 0 {
		t.Fatal("revoked account remained discoverable or received an inbox item")
	}
	send(1, http.MethodPost, comments, `{"requestId":"no-access","body":"Should fail","mentionIds":[3]}`, http.StatusBadRequest, nil)
	send(0, http.MethodPut, grant, `{"role":"reader"}`, http.StatusOK, nil)
	var hidden comment
	send(0, http.MethodPost, commentPath(anchor.ID)+"/hide", `{"version":2}`, http.StatusOK, &hidden)
	send(2, http.MethodGet, anchored, "", http.StatusNotFound, nil)
	send(2, http.MethodPut, fmt.Sprintf("%s/%d/read", inbox, anchorNote), "", http.StatusNotFound, nil)
	if len(hidden.Mentions) != 0 || hidden.Body != nil || len(activeNotes()) != 0 {
		t.Fatalf("moderation exposed a hidden mention: %+v", hidden)
	}
}

func verifyTaskNotifications(t *testing.T, request func(int, string, string, string) *httptest.ResponseRecorder) {
	t.Helper()
	const tasks = "/api/spaces/2/tasks"
	const inbox = "/api/task-notifications"
	const readerGrant = "/api/spaces/2/teams/2"
	type notification struct {
		ID, SpaceID, TaskID int64
		Title, Kind         string
		ReadAt              *time.Time
	}
	type page struct {
		Unread        int
		Notifications []notification
		Next          *int64
	}
	send := func(actor int, method, path, body string, status int, dest any) {
		t.Helper()
		rec := request(actor, method, path, body)
		if rec.Code != status {
			t.Fatalf("%s %s: got HTTP %d, want %d: %s", method, path, rec.Code, status, rec.Body)
		}
		if dest != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), dest); err != nil {
				t.Fatal(err)
			}
		}
	}
	load := func(actor int, query string) page {
		t.Helper()
		var result page
		send(actor, http.MethodGet, inbox+query, "", http.StatusOK, &result)
		return result
	}
	readPath := func(id int64) string { return fmt.Sprintf("%s/%d/read", inbox, id) }
	send(0, http.MethodPut, readerGrant, `{"role":"reader"}`, http.StatusOK, nil)
	send(0, http.MethodPut, "/api/spaces/2/teams/3", `{"role":"editor"}`, http.StatusOK, nil)
	baseline := load(2, "?summary=1").Unread
	var created struct{ ID, StatusID int64 }
	send(1, http.MethodPost, tasks, `{"title":"Notification delivery"}`, http.StatusCreated, &created)
	task := fmt.Sprintf("%s/%d", tasks, created.ID)
	var detail struct{ Statuses []struct{ ID int64 } }
	send(1, http.MethodGet, task, "", http.StatusOK, &detail)
	nextStatus := slices.IndexFunc(detail.Statuses, func(status struct{ ID int64 }) bool { return status.ID != created.StatusID })
	if nextStatus < 0 {
		t.Fatal("space needs a second task status")
	}
	for _, actor := range []int{1, 2, 3} {
		send(actor, http.MethodPut, task+"/watch", `{"watching":true}`, http.StatusOK, nil)
	}
	update := fmt.Sprintf(`{"version":1,"assigneeId":4,"statusId":%d}`, detail.Statuses[nextStatus].ID)
	send(1, http.MethodPut, task, update, http.StatusOK, nil)
	send(1, http.MethodPut, task, update, http.StatusConflict, nil)
	send(1, http.MethodPut, task, fmt.Sprintf(`{"version":2,"assigneeId":4,"statusId":%d}`, detail.Statuses[nextStatus].ID), http.StatusOK, nil)
	const comment = `{"requestId":"notification","body":"New rollout details"}`
	var posted struct{ ID int64 }
	send(1, http.MethodPost, task+"/comments", comment, http.StatusOK, &posted)
	send(1, http.MethodPost, task+"/comments", comment, http.StatusOK, nil)
	var readerComment, readerStatus notification
	for actor, expected := range [][]string{nil, {"comment", "status"}, {"comment", "status"}, {"comment", "status", "assigned"}} {
		var kinds []string
		for _, n := range load(actor, "").Notifications {
			if n.TaskID == created.ID {
				if n.Title != "Notification delivery" || n.SpaceID != 2 || n.ReadAt != nil {
					t.Fatalf("incorrect notification for actor %d: %+v", actor, n)
				}
				kinds = append(kinds, n.Kind)
				if actor == 2 && n.Kind == "comment" {
					readerComment = n
				} else if actor == 2 && n.Kind == "status" {
					readerStatus = n
				}
			}
		}
		if !slices.Equal(kinds, expected) {
			t.Fatalf("actor %d received %v, want %v", actor, kinds, expected)
		}
	}
	send(3, http.MethodPut, readPath(readerStatus.ID), "", http.StatusNotFound, nil)
	send(2, http.MethodPut, readPath(readerStatus.ID), "", http.StatusOK, nil)
	send(2, http.MethodPut, readPath(readerStatus.ID), "", http.StatusOK, nil)
	reader := load(2, "")
	if reader.Unread != baseline+1 || reader.Notifications[1].ID != readerStatus.ID || reader.Notifications[1].ReadAt == nil {
		t.Fatalf("notification was not marked read: %+v", reader)
	}
	send(1, http.MethodDelete, fmt.Sprintf("%s/comments/%d", task, posted.ID), `{"version":1}`, http.StatusOK, nil)
	send(2, http.MethodPut, readPath(readerComment.ID), "", http.StatusNotFound, nil)
	if summary := load(2, "?summary=1"); summary.Unread != baseline || len(summary.Notifications) != 0 {
		t.Fatalf("removed comment remained in the unread count: %+v", summary)
	}
	send(0, http.MethodDelete, readerGrant, "", http.StatusOK, nil)
	send(2, http.MethodPut, readPath(readerStatus.ID), "", http.StatusNotFound, nil)
	send(2, http.MethodPut, task+"/notifications", `{"muted":true}`, http.StatusNotFound, nil)
	send(1, http.MethodPost, task+"/comments", `{"requestId":"no-access","body":"Only current readers"}`, http.StatusOK, nil)
	if result := load(2, ""); slices.ContainsFunc(result.Notifications, func(n notification) bool { return n.TaskID == created.ID }) {
		t.Fatalf("access revocation left task notifications visible: %+v", result)
	}
	send(0, http.MethodPut, readerGrant, `{"role":"reader"}`, http.StatusOK, nil)
	if summary := load(2, "?summary=1"); summary.Unread != baseline {
		t.Fatalf("recorded an event for an account without access: %+v", summary)
	}
	for i := range 30 {
		send(1, http.MethodPost, task+"/comments", fmt.Sprintf(`{"requestId":"notification-%d","body":"Later update"}`, i), http.StatusOK, nil)
	}
	latest := load(2, "")
	if len(latest.Notifications) != 30 || latest.Next == nil || *latest.Next != latest.Notifications[29].ID || latest.Unread != baseline+30 {
		t.Fatalf("incorrect notification pagination: %+v", latest)
	}
	previous := load(2, fmt.Sprintf("?before=%d", *latest.Next))
	if len(previous.Notifications) == 0 || previous.Notifications[0].ID != readerStatus.ID || previous.Notifications[0].ReadAt == nil {
		t.Fatalf("wrong notification or read marker on the older page: %+v", previous)
	}

	unreadPage := load(2, "?unread=1")
	if len(unreadPage.Notifications) != 30 || unreadPage.Unread != latest.Unread || slices.ContainsFunc(unreadPage.Notifications, func(n notification) bool { return n.ReadAt != nil }) {
		t.Fatalf("unread filter returned incorrect results: %+v", unreadPage)
	}
	if unreadPage.Next != nil {
		unreadPrevious := load(2, fmt.Sprintf("?unread=1&before=%d", *unreadPage.Next))
		if slices.ContainsFunc(unreadPrevious.Notifications, func(n notification) bool { return n.ReadAt != nil }) {
			t.Fatalf("unread filter lost on older page: %+v", unreadPrevious)
		}
	}

	type preferenceCard struct {
		Version            int
		Watching           bool
		NotificationsMuted bool
	}
	preference := task + "/notifications"
	send(2, http.MethodPut, fmt.Sprintf("/api/spaces/1/tasks/%d/notifications", created.ID), `{"muted":true}`, http.StatusNotFound, nil)
	send(2, http.MethodPut, preference, `{}`, http.StatusBadRequest, nil)
	var before, readerCard, authorCard preferenceCard
	send(2, http.MethodGet, task, "", http.StatusOK, &before)
	send(2, http.MethodPut, preference, `{"muted":true}`, http.StatusOK, nil)
	send(2, http.MethodPut, preference, `{"muted":true}`, http.StatusOK, nil)
	send(2, http.MethodGet, task, "", http.StatusOK, &readerCard)
	send(1, http.MethodGet, task, "", http.StatusOK, &authorCard)
	if before.NotificationsMuted || !readerCard.NotificationsMuted || authorCard.NotificationsMuted ||
		!readerCard.Watching || readerCard.Version != before.Version || load(2, "?summary=1").Unread != latest.Unread {
		t.Fatalf("muting was not personal or changed observation, history or old notifications: %+v %+v %+v", before, readerCard, authorCard)
	}
	var watched struct{ Tasks []struct{ ID int64 } }
	send(2, http.MethodGet, tasks+"?mine=watching", "", http.StatusOK, &watched)
	if !slices.ContainsFunc(watched.Tasks, func(card struct{ ID int64 }) bool { return card.ID == created.ID }) {
		t.Fatal("muting removed the task from the reader's watched tasks")
	}
	assigneeUnread := load(3, "?summary=1").Unread
	send(1, http.MethodPost, task+"/comments", `{"requestId":"during-mute","body":"For active recipients"}`, http.StatusOK, nil)
	if load(2, "?summary=1").Unread != latest.Unread || load(3, "?summary=1").Unread != assigneeUnread+1 {
		t.Fatal("muting did not suppress the reader's comment notification or affected the assignee")
	}
	send(3, http.MethodPut, preference, `{"muted":true}`, http.StatusOK, nil)
	send(1, http.MethodPut, task, fmt.Sprintf(`{"version":%d,"assigneeId":0}`, before.Version), http.StatusOK, nil)
	send(1, http.MethodPut, task, fmt.Sprintf(`{"version":%d,"assigneeId":4,"statusId":%d}`, before.Version+1, created.StatusID), http.StatusOK, nil)
	assignee := load(3, "")
	if load(2, "?summary=1").Unread != latest.Unread || assignee.Unread != assigneeUnread+2 || assignee.Notifications[0].Kind != "assigned" {
		t.Fatal("muting did not suppress status notifications or blocked the new assignment")
	}
	send(2, http.MethodPut, task+"/watch", `{"watching":false}`, http.StatusOK, nil)
	send(2, http.MethodPut, task+"/watch", `{"watching":true}`, http.StatusOK, nil)
	send(2, http.MethodGet, task, "", http.StatusOK, &readerCard)
	if !readerCard.NotificationsMuted || !readerCard.Watching {
		t.Fatal("changing watch preference cleared the notification mute")
	}
	send(2, http.MethodPut, preference, `{"muted":false}`, http.StatusOK, nil)
	send(2, http.MethodPut, preference, `{"muted":false}`, http.StatusOK, nil)
	send(1, http.MethodPost, task+"/comments", `{"requestId":"after-mute","body":"For the reader again"}`, http.StatusOK, nil)
	send(1, http.MethodPut, task, fmt.Sprintf(`{"version":%d,"statusId":%d}`, readerCard.Version, detail.Statuses[nextStatus].ID), http.StatusOK, nil)
	if resumed := load(2, ""); resumed.Unread != latest.Unread+2 || resumed.Notifications[0].Kind != "status" || resumed.Notifications[1].Kind != "comment" {
		t.Fatalf("unmuting did not resume future events or backfilled an older event: %+v", resumed)
	}
	// Mark all is personal and covers every unread page, but cannot alter records
	// hidden by revoked space access. Restoring access reveals the same unread rows.
	readerBeforeBulk := load(2, "?summary=1").Unread
	otherBeforeBulk := load(3, "?summary=1").Unread
	send(0, http.MethodDelete, readerGrant, "", http.StatusOK, nil)
	visibleBeforeBulk := load(2, "?summary=1").Unread
	var bulk struct{ Read int }
	send(2, http.MethodPut, inbox+"/read-all", "", http.StatusOK, &bulk)
	if bulk.Read != visibleBeforeBulk || load(2, "?summary=1").Unread != 0 || load(3, "?summary=1").Unread != otherBeforeBulk {
		t.Fatalf("bulk marking affected a hidden or other account's notification: %+v", bulk)
	}
	send(0, http.MethodPut, readerGrant, `{"role":"reader"}`, http.StatusOK, nil)
	hiddenBeforeBulk := readerBeforeBulk - visibleBeforeBulk
	if hiddenBeforeBulk <= 30 || load(2, "?summary=1").Unread != hiddenBeforeBulk {
		t.Fatalf("hidden notifications were marked without access: %d", hiddenBeforeBulk)
	}
	send(2, http.MethodPut, inbox+"/read-all", "", http.StatusOK, &bulk)
	if bulk.Read != hiddenBeforeBulk || load(2, "?summary=1").Unread != 0 || load(3, "?summary=1").Unread != otherBeforeBulk {
		t.Fatalf("bulk marking failed to cover all pages or changed another user: %+v", bulk)
	}
	if remaining := load(2, "?unread=1"); len(remaining.Notifications) != 0 || remaining.Next != nil || remaining.Unread != 0 {
		t.Fatalf("unread filter remained populated after bulk marking: %+v", remaining)
	}
	if all := load(2, ""); len(all.Notifications) == 0 || slices.ContainsFunc(all.Notifications, func(n notification) bool { return n.ReadAt == nil }) {
		t.Fatalf("read notifications must remain visible in the unfiltered list: %+v", all)
	}
	send(2, http.MethodPut, inbox+"/read-all", "", http.StatusOK, &bulk)
	if bulk.Read != 0 {
		t.Fatalf("repeated mark-all was not idempotent: %+v", bulk)
	}

}

func verifyTaskComments(t *testing.T, request func(int, string, string, string) *httptest.ResponseRecorder) {
	t.Helper()
	const tasks = "/api/spaces/1/tasks"
	const grant = "/api/spaces/1/teams/3"
	type comment struct {
		ID       int64
		Version  int64
		Author   string
		State    string
		Body     *string
		EditedAt *time.Time
		CanEdit  bool
		CanHide  bool
	}
	type page struct {
		Comments []comment
		Previous *int64
		CanWrite bool
	}
	send := func(actor int, method, path, body string, status int, code string) *httptest.ResponseRecorder {
		t.Helper()
		result := request(actor, method, path, body)
		if result.Code != status || code != "" && !strings.Contains(result.Body.String(), code) {
			t.Fatalf("%s %s: got HTTP %d, want %d %q: %s", method, path, result.Code, status, code, result.Body)
		}
		return result
	}
	decode := func(response *httptest.ResponseRecorder, result any) {
		t.Helper()
		if err := json.Unmarshal(response.Body.Bytes(), result); err != nil {
			t.Fatal(err)
		}
	}
	createTask := func(route string) int64 {
		t.Helper()
		var task struct{ ID int64 }
		decode(send(1, http.MethodPost, route, `{"title":"Discuss rollout"}`, http.StatusCreated, ""), &task)
		return task.ID
	}
	task := fmt.Sprintf("%s/%d", tasks, createTask(tasks))
	route := task + "/comments"
	other := fmt.Sprintf("%s/%d/comments", tasks, createTask(tasks))
	foreign := fmt.Sprintf("/api/spaces/2/tasks/%d/comments", createTask("/api/spaces/2/tasks"))
	load := func(actor int, uri string) page {
		t.Helper()
		var result page
		decode(send(actor, http.MethodGet, uri, "", http.StatusOK, ""), &result)
		return result
	}
	post := func(actor int, key, text string) comment {
		t.Helper()
		var result comment
		decode(send(actor, http.MethodPost, route, fmt.Sprintf(`{"requestId":%q,"body":%q}`, key, text), http.StatusOK, ""), &result)
		return result
	}
	commentPath := func(id int64) string { return fmt.Sprintf("%s/%d", route, id) }

	send(0, http.MethodPut, grant, `{"role":"reader"}`, http.StatusOK, "")
	send(0, http.MethodPut, "/api/spaces/1/teams/4", `{"role":"reader"}`, http.StatusOK, "")
	if initial := load(2, route); initial.CanWrite || initial.Comments == nil || len(initial.Comments) != 0 {
		t.Fatalf("unexpected empty discussion for reader: %+v", initial)
	}
	send(2, http.MethodPost, route, `{"requestId":"reader","body":"Forbidden"}`, http.StatusForbidden, "")
	send(2, http.MethodGet, foreign, "", http.StatusNotFound, "")
	send(1, http.MethodPost, route, `{"body":"Missing request ID"}`, http.StatusBadRequest, "task-comment")
	send(1, http.MethodPost, route, `{"requestId":"empty","body":"  \n "}`, http.StatusBadRequest, "task-comment")
	send(1, http.MethodPost, route, fmt.Sprintf(`{"requestId":"too-long","body":%q}`, strings.Repeat("x", 4001)),
		http.StatusBadRequest, "task-comment")
	if privileged := load(0, route); privileged.CanWrite {
		t.Fatal("ownership alone allowed comment publication")
	}
	send(2, http.MethodPut, task+"/watch", `{"watching":true}`, http.StatusOK, "")

	first := post(1, "initial", "Release note with <literal> markup")
	if first.Body == nil || *first.Body != "Release note with <literal> markup" || !first.CanEdit || first.CanHide ||
		first.Author != "editor@example.test" || first.Version != 1 {
		t.Fatalf("unexpected comment: %+v", first)
	}
	if repeat := post(1, "initial", "Release note with <literal> markup"); repeat.ID != first.ID || repeat.Version != 1 {
		t.Fatalf("retry duplicated the comment: %+v", repeat)
	}
	if visible := load(2, route); len(visible.Comments) != 1 || visible.Comments[0].Body == nil ||
		visible.Comments[0].CanEdit || visible.Comments[0].CanHide {
		t.Fatalf("wrong reader discussion: %+v", visible)
	}
	send(1, http.MethodPut, fmt.Sprintf("%s/%d", other, first.ID), `{"version":1,"body":"Wrong task"}`, http.StatusNotFound, "")
	var edited comment
	decode(send(1, http.MethodPut, commentPath(first.ID), `{"version":1,"body":"Revised plan"}`, http.StatusOK, ""), &edited)
	if edited.Body == nil || *edited.Body != "Revised plan" || edited.Version != 2 || edited.EditedAt == nil {
		t.Fatalf("comment edit not recorded: %+v", edited)
	}
	send(1, http.MethodPut, commentPath(first.ID), `{"version":1,"body":"Stale edit"}`, http.StatusConflict, "task-comment-conflict")
	send(1, http.MethodPost, commentPath(first.ID)+"/hide", `{"version":2}`, http.StatusForbidden, "")
	send(0, http.MethodPut, commentPath(first.ID), `{"version":2,"body":"Owner rewrite"}`, http.StatusForbidden, "")

	owner := load(0, route)
	if owner.CanWrite || len(owner.Comments) != 1 || !owner.Comments[0].CanHide {
		t.Fatalf("owner with reader access lacks moderation: %+v", owner)
	}
	send(0, http.MethodPost, commentPath(first.ID)+"/hide", `{"version":2}`, http.StatusOK, "")
	if hidden := load(2, route).Comments[0]; hidden.State != "hidden" || hidden.Body != nil || hidden.CanEdit || hidden.CanHide {
		t.Fatalf("hidden content or controls remained in the discussion: %+v", hidden)
	}
	if inbox := send(2, http.MethodGet, "/api/task-notifications", "", http.StatusOK, ""); strings.Contains(inbox.Body.String(), `"title":"Discuss rollout"`) {
		t.Fatalf("moderated comment remained in the notification inbox: %s", inbox.Body)
	}
	send(2, http.MethodPut, task+"/watch", `{"watching":false}`, http.StatusOK, "")
	send(1, http.MethodPut, commentPath(first.ID), `{"version":3,"body":"Restore from edit"}`, http.StatusConflict, "task-comment-unavailable")
	audit := send(0, http.MethodGet, "/api/spaces/1/audit", "", http.StatusOK, "")
	if !strings.Contains(audit.Body.String(), `"action":"task.comment.hide"`) ||
		strings.Contains(audit.Body.String(), "Revised plan") {
		t.Fatalf("moderation audit is missing or exposes the body: %s", audit.Body)
	}

	second := post(1, "second", "Remove my own comment")
	send(1, http.MethodDelete, commentPath(second.ID), `{"version":1}`, http.StatusOK, "")
	if removed := post(1, "second", "Remove my own comment"); removed.State != "removed" || removed.Body != nil || removed.ID != second.ID {
		t.Fatalf("retry republished a removed comment: %+v", removed)
	}
	send(0, http.MethodPut, grant, `{"role":"editor"}`, http.StatusOK, "")
	var third comment
	decode(send(3, http.MethodPost, route, `{"requestId":"third","body":"Third editor's comment"}`, http.StatusOK, ""), &third)
	send(1, http.MethodDelete, commentPath(third.ID), `{"version":1}`, http.StatusForbidden, "")
	send(0, http.MethodPut, grant, `{"role":"reader"}`, http.StatusOK, "")
	send(3, http.MethodPut, commentPath(third.ID), `{"version":1,"body":"Lost edit access"}`, http.StatusForbidden, "")
	send(1, http.MethodPut, task, `{"version":1,"archived":true}`, http.StatusOK, "")
	send(1, http.MethodPost, route, `{"requestId":"archived","body":"Archived"}`, http.StatusConflict, "task-archived")
	send(0, http.MethodPost, commentPath(third.ID)+"/hide", `{"version":1}`, http.StatusConflict, "task-archived")
	if archived := load(2, route); len(archived.Comments) != 3 || archived.Comments[2].Body == nil {
		t.Fatalf("archive lost discussion: %+v", archived)
	}
	send(1, http.MethodPut, task, `{"version":2,"archived":false}`, http.StatusOK, "")

	posted := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() { posted <- request(1, http.MethodPost, route, `{"requestId":"parallel","body":"Same request"}`) }()
	}
	var same [2]comment
	for i := range same {
		response := <-posted
		if response.Code != http.StatusOK {
			t.Fatalf("concurrent retry failed: %s", response.Body)
		}
		decode(response, &same[i])
	}
	if same[0].ID != same[1].ID || same[0].ID <= third.ID {
		t.Fatalf("concurrent retry duplicated a comment: %+v", same)
	}
	for i := range 30 {
		post(1, fmt.Sprintf("page-%d", i), "Later comment")
	}
	latest := load(2, route)
	if len(latest.Comments) != 30 || latest.Previous == nil || *latest.Previous != latest.Comments[0].ID {
		t.Fatalf("wrong newest comment page: %+v", latest)
	}
	earlier := load(2, fmt.Sprintf("%s?before=%d", route, *latest.Previous))
	if len(earlier.Comments) != 4 || earlier.Previous != nil || earlier.Comments[0].ID != first.ID ||
		earlier.Comments[3].ID != same[0].ID || earlier.Comments[0].Body != nil || earlier.Comments[1].Body != nil {
		t.Fatalf("earlier page lost chronology or exposed removed text: %+v", earlier)
	}
}

func verifyTaskPersonalFilters(t *testing.T, request func(int, string, string, string) *httptest.ResponseRecorder) {
	t.Helper()
	const tasks = "/api/spaces/1/tasks"
	const otherTasks = "/api/spaces/2/tasks"
	const teamGrant = "/api/spaces/1/teams/3"
	type card struct {
		ID           int64
		Version      int64
		AssignedToMe bool
		CreatedByMe  bool
		Watching     bool
	}
	send := func(actor int, method, path, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		result := request(actor, method, path, body)
		if result.Code != status {
			t.Fatalf("%s %s: got HTTP %d, want %d: %s", method, path, result.Code, status, result.Body)
		}
		return result
	}
	parseCard := func(response *httptest.ResponseRecorder) card {
		t.Helper()
		var result card
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	path := func(base string, id int64) string { return fmt.Sprintf("%s/%d", base, id) }
	create := func(actor int, base, title string) card {
		t.Helper()
		return parseCard(send(actor, http.MethodPost, base, fmt.Sprintf(`{"title":%q}`, title), http.StatusCreated))
	}
	list := func(actor int, filter string) []card {
		t.Helper()
		response := send(actor, http.MethodGet, tasks+"?mine="+filter, "", http.StatusOK)
		var result struct{ Tasks []card }
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result.Tasks
	}
	contains := func(rows []card, id int64) bool {
		return slices.ContainsFunc(rows, func(task card) bool { return task.ID == id })
	}

	send(0, http.MethodPut, teamGrant, `{"role":"editor"}`, http.StatusOK)
	a := create(1, tasks, "Created by the first editor")
	b := create(3, tasks, "Created by the second editor")
	foreign := create(1, otherTasks, "Task in another space")
	if !a.CreatedByMe || !b.CreatedByMe || a.AssignedToMe || b.Watching {
		t.Fatalf("new tasks returned wrong personal flags: %+v %+v", a, b)
	}
	send(1, http.MethodPut, path(tasks, a.ID), `{"version":1,"assigneeId":4}`, http.StatusOK)
	send(3, http.MethodPut, path(tasks, b.ID), `{"version":1,"assigneeId":2}`, http.StatusOK)
	for _, scenario := range []struct {
		actor int
		mine  string
		want  int64
		other int64
	}{
		{1, "created", a.ID, b.ID}, {3, "created", b.ID, a.ID},
		{1, "assigned", b.ID, a.ID}, {3, "assigned", a.ID, b.ID},
	} {
		cards := list(scenario.actor, scenario.mine)
		if !contains(cards, scenario.want) || contains(cards, scenario.other) || contains(cards, foreign.ID) {
			t.Fatalf("wrong personal filter %s for actor %d: %+v", scenario.mine, scenario.actor, cards)
		}
	}
	send(2, http.MethodGet, tasks+"?mine=invalid", "", http.StatusBadRequest)
	send(1, http.MethodPut, path(tasks, foreign.ID)+"/watch", `{"watching":true}`, http.StatusNotFound)
	send(2, http.MethodPut, path(otherTasks, foreign.ID)+"/watch", `{"watching":true}`, http.StatusNotFound)

	watch := func(actor int, id int64, enabled bool, status int) {
		t.Helper()
		response := send(actor, http.MethodPut, path(tasks, id)+"/watch", fmt.Sprintf(`{"watching":%t}`, enabled), status)
		if status == http.StatusOK && parseCard(response).Watching != enabled {
			t.Fatalf("wrong watch response: %s", response.Body)
		}
	}
	watch(2, a.ID, true, http.StatusOK)
	watch(2, a.ID, true, http.StatusOK)
	watch(1, b.ID, true, http.StatusOK)
	if rows := list(2, "watching"); len(rows) != 1 || rows[0].ID != a.ID || !rows[0].Watching || rows[0].Version != 2 {
		t.Fatalf("reader observation was not idempotent and personal: %+v", rows)
	}
	if rows := list(1, "watching"); len(rows) != 1 || rows[0].ID != b.ID || !rows[0].AssignedToMe || rows[0].CreatedByMe {
		t.Fatalf("editor matched another participant's observation or creator flag: %+v", rows)
	}
	if displayed := parseCard(send(3, http.MethodGet, path(tasks, a.ID), "", http.StatusOK)); displayed.Watching || !displayed.AssignedToMe {
		t.Fatalf("detail exposed another participant's observation: %+v", displayed)
	}
	if rows := list(2, "watching&assignee=unassigned"); len(rows) != 0 {
		t.Fatalf("personal and existing filters did not intersect: %+v", rows)
	}

	const views = "/api/spaces/1/task-views"
	shared := send(0, http.MethodPost, views,
		`{"name":"Watched work","shared":true,"settings":{"layout":"board","mine":"watching"}}`, http.StatusOK)
	var catalog struct{ SelectedID int64 }
	if err := json.Unmarshal(shared.Body.Bytes(), &catalog); err != nil || catalog.SelectedID < 1 {
		t.Fatalf("could not save the watcher filter: %s (%v)", shared.Body, err)
	}
	for _, actor := range []int{1, 2} {
		response := send(actor, http.MethodPut, views+"/current", fmt.Sprintf(`{"id":%d}`, catalog.SelectedID), http.StatusOK)
		if !strings.Contains(response.Body.String(), `"mine":"watching"`) {
			t.Fatalf("shared view did not preserve the personal filter: %s", response.Body)
		}
	}
	send(1, http.MethodPost, views,
		`{"name":"Invalid filter","settings":{"layout":"table","mine":"assigned","unassigned":true}}`, http.StatusBadRequest)

	send(1, http.MethodPut, path(tasks, a.ID), `{"version":2,"assigneeId":0}`, http.StatusOK)
	if contains(list(3, "assigned"), a.ID) || !contains(list(2, "watching&assignee=unassigned"), a.ID) {
		t.Fatal("removing the assignment changed observation or left a stale assigned filter")
	}
	send(1, http.MethodPut, path(tasks, a.ID), `{"version":3,"archived":true}`, http.StatusOK)
	if contains(list(2, "watching"), a.ID) || !contains(list(2, "watching&archive=archived"), a.ID) {
		t.Fatal("archiving did not move the observed task between filtered lists")
	}
	watch(2, a.ID, false, http.StatusOK)
	watch(2, a.ID, false, http.StatusOK)
	if contains(list(2, "watching&archive=archived"), a.ID) {
		t.Fatal("an unwatched card still appears in the personal archive filter")
	}
	watch(3, b.ID, true, http.StatusOK)
	send(0, http.MethodDelete, teamGrant, "", http.StatusOK)
	watch(3, b.ID, false, http.StatusNotFound)
	send(3, http.MethodGet, tasks+"?mine=watching", "", http.StatusNotFound)
	if !contains(list(1, "watching"), b.ID) {
		t.Fatal("another participant's access change removed this participant's observation")
	}
}

func verifyTaskViews(t *testing.T, request func(int, string, string, string) *httptest.ResponseRecorder) {
	t.Helper()
	const route = "/api/spaces/1/task-views"
	const other = "/api/spaces/2/task-views"
	const board = `{"layout":"board","completion":"open","unassigned":true,"hiddenColumns":["assignee"]}`
	const table = `{"layout":"table","completion":"completed","hiddenColumns":["status"]}`
	type view struct {
		ID       int64
		Version  int64
		Name     string
		Shared   bool
		Settings struct {
			Layout        string
			Completion    string
			Unassigned    bool
			HiddenColumns []string
		}
	}
	type catalog struct {
		Views      []view
		SelectedID int64
		DefaultID  int64
		CanManage  bool
		CanRead    bool
	}
	send := func(actor int, method, path, body string, status int, code string) catalog {
		t.Helper()
		result := request(actor, method, path, body)
		if result.Code != status || code != "" && !strings.Contains(result.Body.String(), code) {
			t.Fatalf("%s %s: got HTTP %d, want %d %q: %s", method, path, result.Code, status, code, result.Body)
		}
		var current catalog
		if status == http.StatusOK {
			if err := json.Unmarshal(result.Body.Bytes(), &current); err != nil {
				t.Fatal(err)
			}
		}
		return current
	}
	create := func(actor int, base, title string, shared bool, settings string) catalog {
		t.Helper()
		return send(actor, http.MethodPost, base, fmt.Sprintf(`{"name":%q,"shared":%t,"settings":%s}`, title, shared, settings), http.StatusOK, "")
	}
	pick := func(actor int, target string, id int64, status int) catalog {
		t.Helper()
		return send(actor, http.MethodPut, target, fmt.Sprintf(`{"id":%d}`, id), status, "")
	}
	lookup := func(current catalog, name string) view {
		t.Helper()
		for _, item := range current.Views {
			if item.Name == name {
				return item
			}
		}
		t.Fatalf("view %q missing: %+v", name, current)
		return view{}
	}

	reader := send(2, http.MethodGet, route, "", http.StatusOK, "")
	if reader.SelectedID != 0 || reader.DefaultID != 0 || reader.Views == nil || !reader.CanRead || reader.CanManage {
		t.Fatalf("wrong initial catalog: %+v", reader)
	}
	send(2, http.MethodPost, route, `{"name":"Shared","shared":true,"settings":`+board+`}`, http.StatusForbidden, "")
	send(2, http.MethodPost, route, `{"name":"Invalid view","settings":{"layout":"board","hiddenColumns":["title"]}}`,
		http.StatusBadRequest, "task-view-settings")
	send(2, http.MethodPost, route, `{"name":"Invalid view","settings":{"layout":"board","archived":true}}`,
		http.StatusBadRequest, "task-view-settings")
	shared := lookup(create(0, route, "Shared board", true, board), "Shared board")
	alternate := lookup(create(0, route, "Shared table", true, table), "Shared table")
	if !shared.Shared || shared.Settings.Layout != "board" || shared.Settings.Completion != "open" ||
		!shared.Settings.Unassigned || !slices.Equal(shared.Settings.HiddenColumns, []string{"assignee"}) {
		t.Fatalf("shared settings were not persisted: %+v", shared)
	}
	send(0, http.MethodPost, route, `{"name":"shared board","shared":true,"settings":`+table+`}`, http.StatusConflict, "task-view-name-exists")
	pick(2, route+"/default", shared.ID, http.StatusForbidden)
	pick(0, route+"/default", shared.ID, http.StatusOK)
	reader = send(2, http.MethodGet, route, "", http.StatusOK, "")
	if reader.DefaultID != shared.ID || reader.SelectedID != shared.ID || len(reader.Views) != 2 {
		t.Fatalf("new reader did not inherit shared default: %+v", reader)
	}
	send(2, http.MethodPut, fmt.Sprintf("%s/%d", route, shared.ID), `{"name":"Unauthorized","version":1,"settings":`+table+`}`,
		http.StatusForbidden, "")
	send(0, http.MethodDelete, fmt.Sprintf("%s/%d", route, shared.ID), `{"version":1}`, http.StatusConflict, "task-view-default")

	personal := create(2, route, "Personal", false, table)
	saved := lookup(personal, "Personal")
	if saved.Shared || personal.SelectedID != saved.ID || !slices.Equal(saved.Settings.HiddenColumns, []string{"status"}) {
		t.Fatalf("personal view did not become selected: %+v", personal)
	}
	if editor := send(1, http.MethodGet, route, "", http.StatusOK, ""); len(editor.Views) != 2 || editor.SelectedID != shared.ID {
		t.Fatalf("personal view visible to another participant: %+v", editor)
	}
	pick(1, route+"/current", saved.ID, http.StatusNotFound)
	pick(0, route+"/default", saved.ID, http.StatusNotFound)
	pick(1, other+"/current", shared.ID, http.StatusNotFound)
	otherOwner := create(0, other, "Managed view without reader role", true, board)
	if !otherOwner.CanManage || otherOwner.CanRead || len(otherOwner.Views) != 1 {
		t.Fatalf("owner cannot manage another space without task read access: %+v", otherOwner)
	}

	pick(1, route+"/current", 0, http.StatusOK)
	pick(0, route+"/default", alternate.ID, http.StatusOK)
	if editor := send(1, http.MethodGet, route, "", http.StatusOK, ""); editor.SelectedID != 0 || editor.DefaultID != alternate.ID {
		t.Fatalf("explicit standard view was not remembered: %+v", editor)
	}
	if reader := send(2, http.MethodGet, route, "", http.StatusOK, ""); reader.SelectedID != saved.ID {
		t.Fatalf("default change displaced last personal view: %+v", reader)
	}
	editPath := fmt.Sprintf("%s/%d", route, saved.ID)
	update := `{"name":"Renamed","version":1,"settings":` + board + `}`
	edited := lookup(send(2, http.MethodPut, editPath, update, http.StatusOK, ""), "Renamed")
	if edited.ID != saved.ID || edited.Version != 2 || edited.Settings.Layout != "board" {
		t.Fatalf("view update lost identity or settings: %+v", edited)
	}
	send(2, http.MethodPut, editPath, update, http.StatusConflict, "task-view-conflict")
	fallback := send(2, http.MethodDelete, editPath, `{"version":2}`, http.StatusOK, "")
	if fallback.SelectedID != alternate.ID || len(fallback.Views) != 2 {
		t.Fatalf("deleting last selected view did not restore shared default: %+v", fallback)
	}
	pick(0, route+"/default", 0, http.StatusOK)
	if reader := send(2, http.MethodGet, route, "", http.StatusOK, ""); reader.SelectedID != 0 || reader.DefaultID != 0 {
		t.Fatalf("built-in default was not restored: %+v", reader)
	}
}

func verifyTaskDependencies(t *testing.T, request func(int, string, string, string) *httptest.ResponseRecorder, openID, doneID, deniedID int64) {
	t.Helper()
	const tasks = "/api/spaces/1/tasks"
	const transitions = tasks + "/transitions"
	type related struct {
		ID        int64
		Number    string
		Archived  bool
		Completed bool
	}
	type result struct {
		related
		Version    int
		Blockers   []related
		Dependents []related
		History    []struct {
			DependencyChange *struct {
				ID        int64
				Direction string
				Linked    bool
			}
		}
	}
	expect := func(rec *httptest.ResponseRecorder, status int, code string) {
		t.Helper()
		if rec.Code != status || code != "" && !strings.Contains(rec.Body.String(), code) {
			t.Fatalf("got HTTP %d, want %d %q: %s", rec.Code, status, code, rec.Body)
		}
	}
	decode := func(rec *httptest.ResponseRecorder) result {
		t.Helper()
		var card result
		if err := json.Unmarshal(rec.Body.Bytes(), &card); err != nil {
			t.Fatal(err)
		}
		return card
	}
	create := func(path, title string) result {
		t.Helper()
		rec := request(1, http.MethodPost, path, fmt.Sprintf(`{"title":%q}`, title))
		expect(rec, http.StatusCreated, "")
		return decode(rec)
	}
	path := func(id int64) string { return fmt.Sprintf("%s/%d", tasks, id) }
	read := func(id int64) result {
		t.Helper()
		rec := request(2, http.MethodGet, path(id), "")
		expect(rec, http.StatusOK, "")
		return decode(rec)
	}
	set := func(actor int, card, other result, direction string, linked bool) *httptest.ResponseRecorder {
		return request(actor, http.MethodPut, path(card.ID)+"/dependencies",
			fmt.Sprintf(`{"version":%d,"taskId":%d,"direction":%q,"linked":%t}`, card.Version, other.ID, direction, linked))
	}

	a := create(tasks, "Prepare checklist")
	b := create(tasks, "Run deployment")
	c := create(tasks, "Verify rollout")
	foreign := create("/api/spaces/2/tasks", "Foreign dependency")
	expect(set(2, b, a, "blockedBy", true), http.StatusForbidden, "")
	expect(set(1, b, foreign, "blockedBy", true), http.StatusBadRequest, "task-dependency")
	expect(set(1, b, b, "blocks", true), http.StatusBadRequest, "task-dependency")
	expect(set(1, b, a, "parent", true), http.StatusBadRequest, "task-dependency")
	targets := func(exclude result, query string, status int) *httptest.ResponseRecorder {
		t.Helper()
		rec := request(1, http.MethodGet, fmt.Sprintf("%s/dependency-targets?exclude=%d&q=%s", tasks, exclude.ID, query), "")
		expect(rec, status, "")
		return rec
	}
	found := targets(b, a.Number, http.StatusOK)
	var matches []related
	if err := json.Unmarshal(found.Body.Bytes(), &matches); err != nil || len(matches) != 1 || matches[0].ID != a.ID {
		t.Fatalf("wrong dependency targets: %s (%v)", found.Body, err)
	}
	if rec := targets(b, b.Number, http.StatusOK); strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("current card found as its own target: %s", rec.Body)
	}

	expect(set(1, b, a, "blockedBy", true), http.StatusOK, "")
	expect(set(1, b, a, "blockedBy", false), http.StatusConflict, "task-version-conflict")
	b, a = read(b.ID), read(a.ID)
	repeat := set(1, b, a, "blockedBy", true)
	expect(repeat, http.StatusOK, "")
	added, reverse := b.History[0].DependencyChange, a.History[0].DependencyChange
	if len(b.Blockers) != 1 || b.Blockers[0].ID != a.ID || b.Blockers[0].Completed ||
		len(a.Dependents) != 1 || a.Dependents[0].ID != b.ID ||
		added == nil || added.ID != a.ID || !added.Linked || added.Direction != "blockedBy" ||
		reverse == nil || reverse.ID != b.ID || !reverse.Linked || reverse.Direction != "blocks" ||
		b.Version != 2 || a.Version != 2 || decode(repeat).Version != b.Version {
		t.Fatalf("dependency, revision or mirrored history is wrong: %+v %+v", b, a)
	}
	expect(set(1, b, c, "blocks", true), http.StatusOK, "")
	b, c = read(b.ID), read(c.ID)
	expect(set(1, c, a, "blocks", true), http.StatusConflict, "task-dependency-cycle")

	policy := request(0, http.MethodGet, transitions, "")
	expect(policy, http.StatusOK, "")
	var workflow struct{ Version int64 }
	if err := json.Unmarshal(policy.Body.Bytes(), &workflow); err != nil {
		t.Fatal(err)
	}
	settings := fmt.Sprintf(`{"version":%d,"restricted":true,"transitions":[{"from":%d,"to":%d},{"from":%d,"to":%d}]}`,
		workflow.Version, openID, doneID, doneID, openID)
	expect(request(0, http.MethodPut, transitions, settings), http.StatusOK, "")
	setStatus := func(card result, id int64) *httptest.ResponseRecorder {
		return request(1, http.MethodPut, path(card.ID), fmt.Sprintf(`{"version":%d,"statusId":%d}`, card.Version, id))
	}
	expect(setStatus(b, deniedID), http.StatusConflict, "task-transition-forbidden")
	expect(setStatus(b, doneID), http.StatusOK, "")
	b = read(b.ID)
	if !b.Completed || b.Blockers[0].Completed || b.Version != 4 {
		t.Fatalf("an unfinished blocker affected an allowed status change: %+v", b)
	}
	expect(setStatus(a, doneID), http.StatusOK, "")
	a = read(a.ID)
	if fresh := read(b.ID); !fresh.Blockers[0].Completed || fresh.Version != b.Version {
		t.Fatalf("completed blocker did not update on the dependent: %+v", fresh)
	}
	expect(setStatus(a, openID), http.StatusOK, "")
	a = read(a.ID)
	if fresh := read(b.ID); fresh.Blockers[0].Completed {
		t.Fatalf("reopened blocker still appears complete: %+v", fresh)
	}
	expect(request(1, http.MethodPut, path(a.ID), fmt.Sprintf(`{"version":%d,"archived":true}`, a.Version)), http.StatusOK, "")
	a = read(a.ID)
	if fresh := read(b.ID); len(fresh.Blockers) != 1 || !fresh.Blockers[0].Archived {
		t.Fatalf("archive removed the dependency: %+v", fresh)
	}
	expect(set(1, c, a, "blockedBy", true), http.StatusBadRequest, "task-dependency")
	expect(set(1, a, b, "blocks", false), http.StatusConflict, "task-archived")
	expect(set(1, b, a, "blockedBy", false), http.StatusOK, "")
	b, a = read(b.ID), read(a.ID)
	if len(b.Blockers) != 0 || len(a.Dependents) != 0 || !a.Archived ||
		a.History[0].DependencyChange == nil || a.History[0].DependencyChange.Linked {
		t.Fatalf("removing a retained dependency left stale links: %+v %+v", b, a)
	}

	p, q, r, s := create(tasks, "Cycle P"), create(tasks, "Cycle Q"), create(tasks, "Cycle R"), create(tasks, "Cycle S")
	expect(set(1, p, q, "blocks", true), http.StatusOK, "")
	expect(set(1, r, s, "blocks", true), http.StatusOK, "")
	p, q, r, s = read(p.ID), read(q.ID), read(r.ID), read(s.ID)
	results := make(chan *httptest.ResponseRecorder, 2)
	go func() { results <- set(1, q, r, "blocks", true) }()
	go func() { results <- set(1, s, p, "blocks", true) }()
	first, second := <-results, <-results
	if first.Code != http.StatusOK {
		first, second = second, first
	}
	expect(first, http.StatusOK, "")
	expect(second, http.StatusConflict, "task-dependency-cycle")
}

func verifyTaskHierarchy(t *testing.T, request func(int, string, string, string) *httptest.ResponseRecorder, doneID int64) {
	t.Helper()
	const tasks = "/api/spaces/1/tasks"
	const otherTasks = "/api/spaces/2/tasks"
	type related struct {
		ID        int64
		Number    string
		Title     string
		Archived  bool
		Completed bool
	}
	type result struct {
		related
		Kind     string
		Version  int
		ParentID *int64
		Parent   *related
		Children []related
		History  []struct {
			ParentChange *struct{ From, To *related }
		}
	}
	send := func(actor int, method, route, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		rec := request(actor, method, route, body)
		if rec.Code != status {
			t.Fatalf("%s %s got HTTP %d, want %d: %s", method, route, rec.Code, status, rec.Body.String())
		}
		return rec
	}
	parseCard := func(rec *httptest.ResponseRecorder) result {
		t.Helper()
		var card result
		if err := json.Unmarshal(rec.Body.Bytes(), &card); err != nil {
			t.Fatal(err)
		}
		return card
	}
	path := func(id int64) string { return fmt.Sprintf("%s/%d", tasks, id) }
	create := func(route, title, kind string, parentID int64) result {
		t.Helper()
		return parseCard(send(1, http.MethodPost, route,
			fmt.Sprintf(`{"title":%q,"kind":%q,"parentId":%d}`, title, kind, parentID), http.StatusCreated))
	}
	read := func(id int64) result {
		t.Helper()
		return parseCard(send(2, http.MethodGet, path(id), "", http.StatusOK))
	}

	epic := create(tasks, "Release guide", "epic", 0)
	alternate := create(tasks, "Second epic", "epic", 0)
	foreign := create(otherTasks, "Other space epic", "epic", 0)
	for _, invalid := range []string{
		`{"title":"Unsupported","kind":"milestone"}`,
		`{"title":"No parent","kind":"subtask"}`,
		fmt.Sprintf(`{"title":"Epic with parent","kind":"epic","parentId":%d}`, epic.ID),
		fmt.Sprintf(`{"title":"Wrong parent type","kind":"subtask","parentId":%d}`, epic.ID),
		fmt.Sprintf(`{"title":"Wrong space","parentId":%d}`, foreign.ID),
	} {
		send(1, http.MethodPost, tasks, invalid, http.StatusBadRequest)
	}
	task := create(tasks, "Review steps", "", epic.ID)
	subtask := create(tasks, "Check rollback", "subtask", task.ID)
	sequence := func(number string) int64 {
		t.Helper()
		var sequence int64
		if _, err := fmt.Sscanf(number, "OPS-%d", &sequence); err != nil {
			t.Fatalf("invalid task number %q: %v", number, err)
		}
		return sequence
	}
	if epic.Kind != "epic" || task.Kind != "task" || subtask.Kind != "subtask" ||
		task.ParentID == nil || *task.ParentID != epic.ID || subtask.ParentID == nil || *subtask.ParentID != task.ID ||
		sequence(task.Number) != sequence(epic.Number)+2 || sequence(subtask.Number) != sequence(task.Number)+1 {
		t.Fatalf("wrong kinds, parents or numbering: %+v %+v %+v", epic, task, subtask)
	}

	parentsRoute := tasks + "/parents?kind=task&q=" + epic.Number
	send(2, http.MethodGet, parentsRoute, "", http.StatusForbidden)
	parents := send(1, http.MethodGet, parentsRoute, "", http.StatusOK)
	var matches []related
	if err := json.Unmarshal(parents.Body.Bytes(), &matches); err != nil || len(matches) != 1 || matches[0].ID != epic.ID {
		t.Fatalf("search did not return the eligible epic: %s (%v)", parents.Body, err)
	}
	send(1, http.MethodPut, path(task.ID), fmt.Sprintf(`{"version":1,"parentId":%d}`, task.ID), http.StatusBadRequest)
	send(1, http.MethodPut, path(subtask.ID), `{"version":1,"parentId":0}`, http.StatusBadRequest)
	send(2, http.MethodPut, path(task.ID), `{"version":1,"parentId":0}`, http.StatusForbidden)

	send(1, http.MethodPut, path(subtask.ID), fmt.Sprintf(`{"version":1,"statusId":%d}`, doneID), http.StatusOK)
	parentTask := read(task.ID)
	rootEpic := read(epic.ID)
	if parentTask.Parent == nil || parentTask.Parent.ID != epic.ID || parentTask.Version != 1 ||
		len(parentTask.Children) != 1 || parentTask.Children[0].ID != subtask.ID || !parentTask.Children[0].Completed ||
		len(rootEpic.Children) != 1 || rootEpic.Children[0].ID != task.ID || rootEpic.Children[0].Completed ||
		parentTask.Completed || rootEpic.Completed {
		t.Fatalf("direct progress or relationship is wrong: %+v %+v", parentTask, rootEpic)
	}
	initial := parentTask.History[0].ParentChange
	if initial == nil || initial.From != nil || initial.To == nil || initial.To.ID != epic.ID {
		t.Fatalf("initial parent is missing from history: %+v", parentTask.History)
	}

	moveTask := fmt.Sprintf(`{"version":1,"parentId":%d}`, alternate.ID)
	send(1, http.MethodPut, path(task.ID), moveTask, http.StatusOK)
	send(1, http.MethodPut, path(task.ID), moveTask, http.StatusConflict)
	moved := read(task.ID)
	change := moved.History[0].ParentChange
	if moved.Parent == nil || moved.Parent.ID != alternate.ID || change == nil || change.From == nil ||
		change.From.ID != epic.ID || change.To == nil || change.To.ID != alternate.ID ||
		len(read(epic.ID).Children) != 0 || len(read(alternate.ID).Children) != 1 {
		t.Fatalf("moving the task did not update both sides and history: %+v", moved)
	}
	send(1, http.MethodPut, path(task.ID), `{"version":2,"parentId":0}`, http.StatusOK)
	detached := read(task.ID)
	if detached.Parent != nil || detached.ParentID != nil || len(read(alternate.ID).Children) != 0 {
		t.Fatalf("task was not detached: %+v", detached)
	}
	send(1, http.MethodPut, path(task.ID), fmt.Sprintf(`{"version":3,"parentId":%d}`, epic.ID), http.StatusOK)
	send(1, http.MethodPut, path(epic.ID), `{"version":1,"archived":true}`, http.StatusOK)
	child := read(task.ID)
	archivedEpic := read(epic.ID)
	if child.Archived || child.Completed || child.Version != 4 || child.Parent == nil || !child.Parent.Archived ||
		!archivedEpic.Archived || len(archivedEpic.Children) != 1 || archivedEpic.Children[0].ID != child.ID ||
		archivedEpic.Children[0].Archived || len(child.Children) != 1 || !child.Children[0].Completed {
		t.Fatalf("archiving the parent changed a descendant: %+v %+v", child, archivedEpic)
	}
	send(1, http.MethodPost, tasks, fmt.Sprintf(`{"title":"Under archived epic","parentId":%d}`, epic.ID), http.StatusBadRequest)
	parents = send(1, http.MethodGet, parentsRoute, "", http.StatusOK)
	if err := json.Unmarshal(parents.Body.Bytes(), &matches); err != nil || len(matches) != 0 {
		t.Fatalf("archived epic appeared in parent search: %s (%v)", parents.Body, err)
	}
	send(1, http.MethodPut, path(epic.ID), `{"version":2,"archived":false}`, http.StatusOK)
	if restored := read(task.ID); restored.Parent == nil || restored.Parent.Archived || restored.Parent.ID != epic.ID {
		t.Fatalf("restoring epic lost its task: %+v", restored)
	}
}
