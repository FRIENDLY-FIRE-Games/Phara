package auth

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestOpenAIPolicyFixture(t *testing.T) {
	if os.Getenv("PHARA_TEST_OPENAI_FIXTURE") != "1" || os.Getenv("PGDATABASE") != "phara_openai_fixture" {
		t.Skip("requires isolated migrated database")
	}
	ctx, stop := context.WithTimeout(t.Context(), 40*time.Second)
	defer stop()
	db, err := pgxpool.New(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	query := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	query(`INSERT INTO phara_accounts(email,is_first_admin,activated_at,totp_secret) VALUES
		('admin@example.test',true,now(),''),('owner-a@example.test',false,now(),''),
		('owner-b@example.test',false,now(),''),('editor@example.test',false,now(),'');
		INSERT INTO phara_teams(name) VALUES ('Editors');
		INSERT INTO phara_team_members(team_id,account_id) VALUES (1,4);
		INSERT INTO phara_spaces(name,owner_id) VALUES ('First',2),('Second',3),('Blocked',2);
		INSERT INTO phara_space_domains(space_id,domain) VALUES (1,'example.test'),(2,'example.test'),(3,'example.test');
		INSERT INTO phara_space_teams(space_id,team_id,role) VALUES (1,1,'editor'),(2,1,'editor'),(3,1,'reader');
		INSERT INTO phara_documents(space_id,version) VALUES (1,1),(2,1),(3,1),(2,1);
		INSERT INTO phara_document_versions(document_id,version,title,body,author_id)
		SELECT id,1,'Doc ' || id,'{"type":"doc","content":[{"type":"paragraph"}]}',4 FROM phara_documents;
		UPDATE phara_document_versions SET body='{"type":"doc","content":[
			{"type":"paragraph","content":[{"type":"text","text":"Visible"}]},
			{"type":"paragraph","content":[{"type":"text","text":"HIDE-LINK","marks":[{"type":"link","attrs":{"href":"/?space=3&document=3"}}]}]}]}'
			WHERE document_id=1;
		UPDATE phara_document_versions SET title='HIDE-SOURCE' WHERE document_id=3;
		UPDATE phara_document_versions SET title='AUTO-LINKED-SOURCE' WHERE document_id=4;
		INSERT INTO phara_document_mentions(source_id,source_version,position,target_id,quote)
			VALUES (4,1,1,1,'Public context');`)
	dir := t.TempDir()
	for _, file := range []struct {
		doc   int64
		space int64
		id    string
		body  string
	}{
		{1, 1, strings.Repeat("x", 43), "target-image"},
		{4, 2, strings.Repeat("y", 43), "source-image"},
	} {
		if err := os.WriteFile(filepath.Join(dir, file.id), []byte(file.body), 0o600); err != nil {
			t.Fatal(err)
		}
		query("INSERT INTO phara_document_images(id,document_id,uploader_id,content_type,size) VALUES($1,$2,4,'image/png',$3)", file.id, file.doc, len(file.body))
		query("INSERT INTO phara_document_version_images(document_id,version,image_id) VALUES($1,1,$2)", file.doc, file.id)
		img := fmt.Sprintf(`{"type":"image","attrs":{"src":"/api/spaces/%d/documents/%d/images/%s"}}`, file.space, file.doc, file.id)
		query("UPDATE phara_document_versions SET body=jsonb_insert(body,'{content,-1}',$2::jsonb,true) WHERE document_id=$1", file.doc, img)
	}
	largeID := strings.Repeat("z", 43)
	query("INSERT INTO phara_document_images(id,document_id,uploader_id,content_type,size) VALUES($1,1,4,'image/png',$2)", largeID, openAIPayloadMax)
	query("INSERT INTO phara_document_version_images(document_id,version,image_id) VALUES(1,1,$1)", largeID)
	query("UPDATE phara_document_versions SET body=jsonb_insert(body,'{content,-1}',$1::jsonb,true) WHERE document_id=1",
		fmt.Sprintf(`{"type":"image","attrs":{"src":"/api/spaces/1/documents/1/images/%s"}}`, largeID))
	cookies := make([]string, 5)
	for id := 1; id <= 4; id++ {
		token, digest := newToken()
		cookies[id] = token
		query("INSERT INTO phara_web_sessions (token_hash,account_id,expires_at,mfa_verified) VALUES ($1,$2,now()+interval '1 hour',$3)",
			digest, id, id != 4)
	}
	app, err := New(db, "http://127.0.0.1:18080", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	type outgoing struct {
		Model string
		Input []struct {
			Content []struct {
				Type, Text string
				ImageURL   string `json:"image_url"`
				FileData   string `json:"file_data"`
				Filename   string `json:"filename"`
			}
		}
	}
	dispatched := make(chan outgoing, 10)
	replies := make(chan struct{})
	imageReplies := make(chan struct{})
	taskReplies := make(chan struct{})
	cancelTaskReply := make(chan struct{})
	revokeTaskReply := make(chan struct{})
	orderReply := make(chan struct{})
	creationContextReply := make(chan struct{})
	attachmentReply := make(chan struct{})
	mock := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload outgoing
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
			http.Error(w, "bad fixture request", 400)
			return
		}
		dispatched <- payload
		input := payload.Input[0].Content[0].Text
		select {
		case <-replies:
		case <-ctx.Done():
			return
		}
		output := `{"edits":[{"start":0,"end":1,"markdown":"Mock change"}],"images":[]}`
		if strings.Contains(input, "Image test") || strings.Contains(input, "Text model") {
			if strings.Contains(input, `"final":false`) {
				select {
				case <-imageReplies:
				case <-ctx.Done():
					return
				}
				output = `{"edits":[],"images":[1,2,3]}`
			} else {
				output = `{"edits":[{"start":0,"end":1,"markdown":"Image-aware change"}],"images":[]}`
			}
		}
		if strings.Contains(input, `"task":`) {
			gate := taskReplies
			output = `{"title":"Title set by agent","description":null,"statusId":null,"assigneeId":null,
				"dateValues":[],"textValues":[{"id":1,"value":"Checked by agent"}],"numberValues":[],
				"checkboxValues":[{"id":2,"value":"false"}],"listValues":[{"id":3,"value":[1]}],"employeeValues":[{"id":4,"value":[4]}],
				"copyAttachmentIds":[],"removeAttachmentIds":[]}`
			switch {
			case strings.Contains(input, "Invalid task edit"):
				output = `{"taskId":99,"title":"Do not change"}`
			case strings.Contains(input, "Field value omitted"):
				output = `{"textValues":[{"id":1}]}`
			case strings.Contains(input, "Cancel task edit"):
				gate = cancelTaskReply
			case strings.Contains(input, "Revoke task edit"):
				gate = revokeTaskReply
			}
			select {
			case <-gate:
			case <-r.Context().Done():
				return
			case <-ctx.Done():
				return
			}
		}
		switch {
		case strings.Contains(input, "Ordered edit"):
			if strings.Contains(input, `"task":`) {
				output = `{"title":"Dependent card saved"}`
			} else {
				if strings.Contains(input, `"title":"Doc 2"`) {
					select {
					case <-orderReply:
					case <-r.Context().Done():
						return
					case <-ctx.Done():
						return
					}
				}
				output = `{"edits":[{"start":0,"end":1,"markdown":"Ordered prerequisites change"}],"images":[]}`
			}
		case strings.Contains(input, "Create release cards") && strings.Contains(input, `"pending":`):
			var material struct {
				Pending []agentCreationProposal
				Fields  []taskField
			}
			if err := json.Unmarshal([]byte(input), &material); err != nil {
				t.Error(err)
				return
			}
			if len(material.Pending) == 0 {
				output = `{"items":[{"id":"sub","title":"Verify delivery","kind":"subtask","parent":"child"},
					{"id":"child","title":"Deliver release","kind":"task","parent":"epic"},
					{"id":"epic","title":"Release","kind":"epic"},
					{"id":"solo","title":"Independent work","kind":"task","checkboxValues":[{"id":2,"value":"false"}],
						"listValues":[{"id":3,"value":[1]}],"employeeValues":[{"id":4,"value":[4]}]},
					{"id":"duplicate","title":"Existing work","kind":"task"}]}`
			} else {
				for i := range material.Pending {
					if material.Pending[i].Kind == taskKindEpic {
						for _, field := range material.Fields {
							if field.Name == "Deadline" {
								material.Pending[i].DateValues = []agentTaskFieldEdit{{ID: field.ID, Value: json.RawMessage(`"2027-01-02"`)}}
							}
						}
					}
				}
				data, _ := json.Marshal(map[string]any{"items": material.Pending})
				output = string(data)
			}
		case strings.Contains(input, "Create release cards"):
			output = `{"edits":[{"start":0,"end":1,"markdown":"Record created cards"}],"images":[]}`
		case strings.Contains(input, "Review outdated positions") && strings.Contains(input, `"pending":`):
			var material struct{ Pending []agentCreationProposal }
			if err := json.Unmarshal([]byte(input), &material); err != nil {
				t.Error(err)
				return
			}
			if len(material.Pending) == 0 {
				output = `{"items":[{"id":"child","kind":"task","title":"Child to reparent","parent":"parent"},
					{"id":"parent","kind":"epic","title":"Original parent"},{"id":"obsolete","kind":"epic","title":"Obsolete item"},
					{"id":"keep","kind":"epic","title":"Decide later"}]}`
			} else {
				for i := range material.Pending {
					if material.Pending[i].Kind == taskKindEpic {
						material.Pending[i].SkipReason = "Removed from the current source"
					}
				}
				data, _ := json.Marshal(map[string]any{"items": material.Pending})
				output = string(data)
			}
		case strings.Contains(input, "Review outdated positions"):
			output = `{"edits":[{"start":0,"end":1,"markdown":"Record accepted skip decisions"}],"images":[]}`
		case strings.Contains(input, "No changes prerequisite"):
			output = `{"edits":[],"images":[]}`
		case strings.Contains(input, "Rollout gate check"):
			if strings.Contains(input, `"task":`) {
				output = `{"description":"Saved after reopening the module"}`
			} else {
				output = `{"edits":[{"start":0,"end":1,"markdown":"Saved after reopening the module"}],"images":[]}`
			}
		case strings.Contains(input, "Analyze attachments"):
			output = `{"description":"Analysis from selected attachments"}`
		case strings.Contains(input, "Change attachments"):
			var material struct{ Instruction string }
			var copyID, removeID int64
			if err := json.Unmarshal([]byte(input), &material); err != nil {
				t.Error(err)
				return
			}
			if _, err := fmt.Sscanf(material.Instruction, "Change attachments %d %d", &copyID, &removeID); err != nil {
				t.Error(err)
				return
			}
			if strings.HasSuffix(material.Instruction, " wait") {
				select {
				case <-attachmentReply:
				case <-r.Context().Done():
					return
				case <-ctx.Done():
					return
				}
			}
			var remove []int64
			if removeID != 0 {
				remove = append(remove, removeID)
			}
			data, _ := json.Marshal(agentTaskEdit{CopyAttachmentIDs: []int64{copyID}, RemoveAttachmentIDs: remove})
			output = string(data)
		case strings.Contains(input, "Check result context"):
			switch {
			case strings.Contains(input, `"pending":`):
				output = `{"items":[{"id":"context","title":"Result context sentinel","kind":"task"}]}`
			case strings.Contains(input, `"task":`):
				output = `{"description":"Updated from result context"}`
			case strings.Contains(input, `"title":"Doc 2"`):
				select {
				case <-creationContextReply:
				case <-r.Context().Done():
					return
				case <-ctx.Done():
					return
				}
				output = `{"edits":[{"start":0,"end":1,"markdown":"Gate for result context"}],"images":[]}`
			}
		}
		_, _ = fmt.Fprintf(w, `{"status":"completed","output":[{"type":"message","role":"assistant","status":"completed",
			"content":[{"type":"output_text","text":%q}]}]}`, output)
	}))
	mock.EnableHTTP2 = true
	mock.StartTLS()
	defer mock.Close()
	q := &agentQueue{Service: app, openAI: &openAIClient{endpoint: mock.URL, apiKey: "synthetic", http: mock.Client()}, images: dir}
	mux := http.NewServeMux()
	app.Register(mux)
	app.RegisterTaskAttachments(mux, dir, 128<<10)
	q.register(mux)
	api := func(actor int, method, path, body string, status int) []byte {
		t.Helper()
		request := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Origin", app.origin)
		request.AddCookie(&http.Cookie{Name: "phara_session", Value: cookies[actor]})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, request)
		if w.Code != status {
			t.Fatalf("%s %s returned %d (want %d): %s", method, path, w.Code, status, w.Body.Bytes())
		}
		return w.Body.Bytes()
	}
	const adminRoute = "/api/agent/openai"
	spaceRoute := func(id int) string { return fmt.Sprintf("/api/spaces/%d/agent/openai", id) }
	create := func(body string, status int) string {
		t.Helper()
		var job agentJob
		result := api(4, "POST", "/api/agent/jobs", body, status)
		if status == 202 {
			if err := json.Unmarshal(result, &job); err != nil || job.ID < 1 {
				t.Fatalf("invalid create response %s", result)
			}
		}
		return fmt.Sprintf("/api/agent/jobs/%d", job.ID)
	}
	wait := func(path string) agentJob {
		t.Helper()
		for ctx.Err() == nil {
			var job agentJob
			if err := json.Unmarshal(api(4, "GET", path, "", 200), &job); err != nil {
				t.Fatal(err)
			}
			if job.CompletedAt != nil {
				return job
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatalf("job did not finish: %s", path)
		return agentJob{}
	}
	const firstPolicy = `{"enabled":true,"models":["a-model","b-model"],"imageModels":["a-model"]}`
	const request = `{"documents":[1,2],"sources":[3,99],"instruction":"Update test pages"}`
	create(request, 409)
	api(4, "PUT", adminRoute, firstPolicy, 403)
	api(1, "PUT", adminRoute, firstPolicy, 200)
	api(1, "PUT", spaceRoute(1), `{"model":"a-model"}`, 404)
	api(2, "PUT", spaceRoute(2), `{"model":"a-model"}`, 404)
	api(2, "PUT", spaceRoute(1), `{"model":"outside-list"}`, 409)
	api(2, "PUT", spaceRoute(1), `{"model":"a-model"}`, 200)
	create(request, 409)
	api(3, "PUT", spaceRoute(2), `{"model":"b-model"}`, 200)
	path := create(request, 202)
	workerCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); q.run(workerCtx) }()
	defer func() { cancel(); <-done }()
	seen := map[string]string{}
	nextRequest := func() outgoing {
		t.Helper()
		select {
		case request := <-dispatched:
			return request
		case <-ctx.Done():
			t.Fatal("provider did not receive queued request")
		}
		return outgoing{}
	}
	for range 2 {
		request := nextRequest()
		seen[request.Model] = request.Input[0].Content[0].Text
	}
	if !strings.Contains(seen["a-model"], "AUTO-LINKED-SOURCE") || seen["b-model"] == "" {
		t.Fatalf("model routing or linked source missing: %+v", seen)
	}
	for _, payload := range seen {
		if strings.Contains(payload, "HIDE-") || strings.Contains(payload, "document=3") {
			t.Fatalf("provider saw blocked context %s", payload)
		}
	}
	// The provider holds the response while the owner revokes transfer.
	api(2, "PUT", spaceRoute(1), `{"model":""}`, 200)
	close(replies)
	result := wait(path)
	for _, page := range result.Pages {
		if page.Status != "saved" || !bytes.Contains(page.Skipped, []byte("source-transfer")) ||
			!bytes.Contains(page.Skipped, []byte("source-unavailable")) {
			t.Fatalf("late response or excluded sources handled incorrectly: %+v", page)
		}
	}
	create(request, 409)
	api(2, "PUT", spaceRoute(1), `{"model":"a-model"}`, 200)
	cancel()
	<-done
	path = create(request, 202)
	api(1, "PUT", adminRoute, `{"enabled":true,"models":["b-model"]}`, 200)
	ctx2, cancel2 := context.WithCancel(ctx)
	done2 := make(chan struct{})
	go func() { defer close(done2); q.run(ctx2) }()
	defer func() { cancel2(); <-done2 }()
	result = wait(path)
	page := result.Pages[0]
	if page.Status != "failed" || page.Reason == nil || *page.Reason != "model-unavailable" ||
		result.Pages[1].Status != "unchanged" || len(dispatched) != 1 {
		t.Fatalf("allowlist update did not gate the queued page: %+v", result.Pages)
	}
	nextRequest()
	api(1, "PUT", adminRoute, firstPolicy, 200)
	path = create(`{"documents":[1],"sources":[4],"instruction":"Image test"}`, 202)
	plan := nextRequest().Input[0].Content
	if len(plan) != 1 || !strings.Contains(plan[0].Text, "\"number\":3") || strings.Contains(plan[0].Text, strings.Repeat("y", 43)) {
		t.Fatalf("wrong image offers: %+v", plan)
	}
	api(3, "PUT", spaceRoute(2), `{"model":""}`, 200)
	close(imageReplies)
	send := nextRequest().Input[0].Content
	if len(send) != 3 || send[2].ImageURL != "data:image/png;base64,dGFyZ2V0LWltYWdl" || strings.Contains(send[0].Text, "AUTO-LINKED-SOURCE") {
		t.Fatalf("second request forwarded unauthorized or invalid image context: %+v", send)
	}
	page = wait(path).Pages[0]
	if page.Status != "saved" || !bytes.Contains(page.Skipped, []byte(`"imageNumber":3`)) ||
		!bytes.Contains(page.Skipped, []byte("image-unavailable")) || !bytes.Contains(page.Skipped, []byte("image-limit")) {
		t.Fatalf("image result: %+v", page)
	}
	api(2, "PUT", spaceRoute(1), `{"model":"b-model"}`, 200)
	path = create(`{"documents":[1],"instruction":"Text model"}`, 202)
	nextRequest()
	send = nextRequest().Input[0].Content
	if len(send) != 1 {
		t.Fatalf("text model got image bytes: %+v", send)
	}
	page = wait(path).Pages[0]
	if page.Status != "unchanged" || !bytes.Contains(page.Skipped, []byte("image-format")) {
		t.Fatalf("text result: %+v", page)
	}

	api(3, "PUT", spaceRoute(2), `{"model":"b-model"}`, 200)
	api(2, "PUT", "/api/spaces/1/tasks/settings", `{"code":"AGENT"}`, 200)
	api(2, "POST", "/api/spaces/1/task-fields", `{"type":"text","name":"Check","kind":"task","position":1}`, 201)
	api(2, "POST", "/api/spaces/1/task-fields", `{"type":"checkbox","name":"Release flag","kind":"task","position":2}`, 201)
	api(2, "POST", "/api/spaces/1/task-fields", `{"type":"list","name":"Release lane","kind":"task","position":3,"options":[{"name":"Review"}]}`, 201)
	api(2, "POST", "/api/spaces/1/task-fields", `{"type":"employee","name":"Release reviewer","kind":"task","position":4}`, 201)
	verifyChoiceValues := func(card taskDetail) {
		t.Helper()
		if len(card.CheckboxValues) != 1 || card.CheckboxValues[0].Value == nil || *card.CheckboxValues[0].Value != "false" ||
			len(card.ListValues) != 1 || len(card.ListValues[0].Value) != 1 || card.ListValues[0].Value[0] != 1 ||
			len(card.EmployeeValues) != 1 || len(card.EmployeeValues[0].Value) != 1 || card.EmployeeValues[0].Value[0] != 4 {
			t.Fatalf("agent did not save new field values: checkbox=%v list=%v employee=%v", card.CheckboxValues, card.ListValues, card.EmployeeValues)
		}
	}
	var task taskCard
	if err := json.Unmarshal(api(4, "POST", "/api/spaces/1/tasks", `{"title":"Selected task","description":"Initial description"}`, 201), &task); err != nil {
		t.Fatal(err)
	}
	if task.ID != 1 {
		t.Fatal("fixture must exercise identical task and document IDs")
	}
	create(`{"tasks":[99],"instruction":"Unavailable card"}`, 403)
	const taskPath = "/api/spaces/1/tasks/1"
	path = create(`{"documents":[1],"tasks":[1],"sources":[3,4],"instruction":"Mixed edit"}`, 202)
	var taskPayload string
	for range 2 {
		payload := nextRequest()
		text := payload.Input[0].Content[0].Text
		if strings.Contains(text, `"task":`) {
			taskPayload = text
		}
	}
	if !strings.Contains(taskPayload, "Selected task") || !strings.Contains(taskPayload, "AUTO-LINKED-SOURCE") ||
		strings.Contains(taskPayload, "HIDE-SOURCE") || strings.Contains(taskPayload, "data:image") {
		t.Fatalf("mixed job provided incorrect context: %s", taskPayload)
	}
	api(4, "PUT", taskPath, `{"description":"Concurrent human edit","version":1}`, 200)
	close(taskReplies)
	result = wait(path)
	if len(result.Pages) != 2 || result.Pages[0].TaskID != task.ID || result.Pages[0].Status != "conflict" ||
		result.Pages[0].Reason == nil || *result.Pages[0].Reason != "task-version" ||
		result.Pages[1].DocumentID != 1 || result.Pages[1].Status != "saved" {
		t.Fatalf("mixed job result: %+v", result.Pages)
	}

	api(4, "POST", path+"/tasks/1/retry", "{}", 200)
	retried := nextRequest().Input[0].Content[0].Text
	if !strings.Contains(retried, "Concurrent human edit") {
		t.Fatalf("retry sent stale context: %s", retried)
	}
	result = wait(path)
	if result.Pages[0].Status != "saved" || result.Pages[0].Attempt != 2 ||
		result.Pages[0].Version == nil || *result.Pages[0].Version != 3 || result.Pages[1].Attempt != 1 {
		t.Fatalf("retry changed other targets or lost the result: %+v", result.Pages)
	}
	var saved taskDetail
	if err := json.Unmarshal(api(4, "GET", taskPath, "", 200), &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Title != "Title set by agent" || saved.Description != "Concurrent human edit" ||
		len(saved.TextValues) != 1 || saved.TextValues[0].Value == nil || *saved.TextValues[0].Value != "Checked by agent" ||
		len(saved.History) != 3 || !saved.History[0].Agent || saved.History[0].Author != "editor@example.test" || saved.History[1].Agent {
		t.Fatalf("missing agent history or changed human edit: %+v", saved)
	}
	verifyChoiceValues(saved)

	path = create(`{"tasks":[1],"instruction":"Invalid task edit"}`, 202)
	nextRequest()
	page = wait(path).Pages[0]
	if page.Status != "failed" || page.Reason == nil || *page.Reason != "invalid-task-edit" {
		t.Fatalf("unexpected result for invalid task edit: %+v", page)
	}

	path = create(`{"tasks":[1],"instruction":"Field value omitted"}`, 202)
	nextRequest()
	page = wait(path).Pages[0]
	if page.Status != "failed" || page.Reason == nil || *page.Reason != "invalid-task-edit" {
		t.Fatalf("omitted field value was accepted: %+v", page)
	}

	path = create(`{"tasks":[1],"instruction":"Cancel task edit"}`, 202)
	nextRequest()
	api(4, "POST", path+"/cancel", "{}", 200)
	close(cancelTaskReply)
	if page := wait(path).Pages[0]; page.Status != "canceled" {
		t.Fatalf("canceled task was stored: %+v", page)
	}

	path = create(`{"tasks":[1],"instruction":"Revoke task edit"}`, 202)
	nextRequest()
	query("UPDATE phara_space_teams SET role='reader' WHERE space_id=1 AND team_id=1")
	close(revokeTaskReply)
	page = wait(path).Pages[0]
	if page.Status != "failed" || page.Reason == nil || *page.Reason != "write-access" {
		t.Fatalf("task saved after rights were revoked: %+v", page)
	}
	if err := json.Unmarshal(api(4, "GET", taskPath, "", 200), &saved); err != nil || saved.Version != 3 {
		t.Fatalf("canceled or unauthorized task changed: %+v (%v)", saved, err)
	}

	// Both documents must save before the card is eligible for a worker.
	query("UPDATE phara_space_teams SET role='editor' WHERE space_id=1 AND team_id=1")
	create(`{"documents":[1,2],"tasks":[1],"after":["task:1=doc:1","doc:1=task:1"],"instruction":"Cycle"}`, 400)
	create(`{"documents":[1],"tasks":[1],"after":["task:1=doc:2"],"instruction":"Unselected prerequisite"}`, 400)
	create(`{"documents":[1,2],"tasks":[1],"after":["task:1=doc:1","task:1=doc:1"],"instruction":"Duplicate condition"}`, 400)
	const orderedBody = `{"documents":[1,2],"tasks":[1],"after":["task:1=doc:2","task:1=doc:1"],"requestKey":"order-fixture","instruction":"Ordered edit"}`
	path = create(orderedBody, 202)
	samePath := create(strings.Replace(orderedBody, `"task:1=doc:2","task:1=doc:1"`, `"task:1=doc:1","task:1=doc:2"`, 1), 202)
	if samePath != path {
		t.Fatal("conditions in another order did not reuse the existing job")
	}
	for range 2 {
		payload := nextRequest()
		if strings.Contains(payload.Input[0].Content[0].Text, `"task":`) {
			t.Fatal("card was sent before the prerequisites saved")
		}
	}
	query(`WITH next AS (UPDATE phara_documents SET version=version+1 WHERE id=2 RETURNING id,version)
		INSERT INTO phara_document_versions(document_id,version,title,body,author_id)
		SELECT n.id,n.version,v.title,v.body,4 FROM next n
		JOIN phara_document_versions v ON v.document_id=n.id AND v.version=n.version-1`)
	close(orderReply)
	result = wait(path)
	if len(result.Pages) != 3 || result.Pages[0].Status != "waiting" || result.Pages[1].Status != "saved" ||
		result.Pages[2].Status != "conflict" || !result.CanCancel || !result.Pages[2].CanRetry ||
		!bytes.Contains(result.Pages[0].WaitingFor, []byte(`"documentId":2`)) ||
		bytes.Contains(result.Pages[0].WaitingFor, []byte(`"documentId":1`)) {
		t.Fatalf("incorrect waiting result after a prerequisite conflict: %+v", result.Pages)
	}

	var limited agentJob
	if err := json.Unmarshal(api(2, "GET", path, "", 200), &limited); err != nil {
		t.Fatal(err)
	}
	if len(limited.Pages) != 2 || string(limited.Pages[0].WaitingFor) != "[{}]" || limited.CanCancel {
		t.Fatalf("owner saw details about the other space: %+v", limited)
	}
	api(4, "POST", path+"/tasks/1/retry", "{}", 409)
	api(4, "PUT", taskPath, `{"description":"Edited while waiting","version":3}`, 200)
	api(4, "POST", path+"/pages/2/retry", "{}", 200)
	if text := nextRequest().Input[0].Content[0].Text; strings.Contains(text, `"task":`) {
		t.Fatal("the card was dispatched during the prerequisite retry")
	}
	if text := nextRequest().Input[0].Content[0].Text; !strings.Contains(text, "Edited while waiting") {
		t.Fatalf("the dependent request used stale task content: %s", text)
	}
	result = wait(path)
	if result.CanCancel || result.Pages[0].Status != "saved" || result.Pages[0].Attempt != 1 ||
		result.Pages[0].Version == nil || *result.Pages[0].Version != 5 || result.Pages[1].Attempt != 1 ||
		result.Pages[2].Status != "saved" || result.Pages[2].Attempt != 2 {
		t.Fatalf("the retry did not release exactly the pending card: %+v", result.Pages)
	}

	path = create(`{"documents":[1],"tasks":[1],"after":["task:1=doc:1"],"instruction":"No changes prerequisite"}`, 202)
	nextRequest()
	result = wait(path)
	if !result.CanCancel || result.Pages[0].Status != "waiting" || result.Pages[1].Status != "unchanged" || !result.Pages[1].CanRetry {
		t.Fatalf("a prerequisite without a saved revision released the card or lost recovery: %+v", result.Pages)
	}
	api(4, "POST", path+"/cancel", "{}", 200)
	result = wait(path)
	if result.CanceledAt == nil || result.CanCancel || result.Pages[0].Status != "canceled" || result.Pages[1].Status != "unchanged" {
		t.Fatalf("cancel did not stop the waiting target: %+v", result.Pages)
	}

	api(2, "POST", "/api/spaces/1/task-fields", `{"type":"date","name":"Deadline","kind":"epic","position":1,"required":true}`, 201)
	var similar taskCard
	if err := json.Unmarshal(api(4, "POST", "/api/spaces/1/tasks", `{"title":"Existing work"}`, 201), &similar); err != nil {
		t.Fatal(err)
	}
	create(`{"createTasksIn":3,"instruction":"Wrong space"}`, 403)
	create(`{"createTasksIn":1,"sourceDoc":3,"instruction":"Unapproved source"}`, 403)
	path = create(`{"documents":[1],"createTasksIn":1,"sourceDoc":2,"after":["doc:1=create:all"],"instruction":"Create release cards"}`, 202)
	if sent := nextRequest().Input[0].Content[0].Text; !strings.Contains(sent, "Doc 2") || !strings.Contains(sent, "Deadline") {
		t.Fatalf("missing source document or field policy: %s", sent)
	}
	result = wait(path)
	creation := result.Pages[0]
	if !creation.Creation || creation.Status != "waiting" || len(creation.Items) != 5 || result.Pages[1].Status != "waiting" ||
		!bytes.Contains(result.Pages[1].WaitingFor, []byte(`"creation":true`)) {
		t.Fatalf("wrong partial plan: %+v", result.Pages)
	}
	itemByID := func(page agentPage, id string) agentCreationResult {
		t.Helper()
		for _, item := range page.Items {
			if item.ID == id {
				return item
			}
		}
		t.Fatalf("missing position %s", id)
		return agentCreationResult{}
	}
	solo := itemByID(creation, "solo")
	epic := itemByID(creation, "epic")
	duplicate := itemByID(creation, "duplicate")
	if solo.Status != "created" || solo.Task == nil || epic.Status != "attention" || epic.Problem == nil ||
		epic.Problem.Code != "task-date-required" || itemByID(creation, "child").Status != "waiting" ||
		duplicate.Candidate == nil || duplicate.Candidate.ID != similar.ID || !duplicate.CanResolve {
		t.Fatalf("wrong position states: %+v", creation.Items)
	}
	var createdWithChoices taskDetail
	if err := json.Unmarshal(api(4, "GET", fmt.Sprintf("/api/spaces/1/tasks/%d", solo.Task.ID), "", 200), &createdWithChoices); err != nil {
		t.Fatal(err)
	}
	verifyChoiceValues(createdWithChoices)
	if len(dispatched) != 0 {
		t.Fatal("edit dispatched before creation completed")
	}
	use := fmt.Sprintf(`{"useTaskId":%d}`, similar.ID)
	api(4, "POST", path+"/creation/items/duplicate", use, 200)
	api(4, "POST", path+"/creation/items/duplicate", use, 200)
	var none int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM phara_task_versions WHERE task_id=$1", similar.ID).Scan(&none); err != nil || none != 1 {
		t.Fatalf("existing task was modified: count=%d, error=%v", none, err)
	}
	api(4, "PUT", fmt.Sprintf("/api/spaces/1/tasks/%d", similar.ID), `{"title":"Renamed existing work","version":1}`, 200)
	query(`WITH next AS (UPDATE phara_documents SET version=version+1 WHERE id=2 RETURNING id,version)
		INSERT INTO phara_document_versions(document_id,version,title,body,author_id)
		SELECT n.id,n.version,v.title,v.body,4 FROM next n
		JOIN phara_document_versions v ON v.document_id=n.id AND v.version=n.version-1`)
	fill := fmt.Sprintf(`{"dateValues":[{"id":%d,"value":"2027-01-02"}]}`, epic.Problem.FieldID)
	api(4, "POST", path+"/creation/items/epic", fill, 200)
	result = wait(path)
	if result.Pages[0].Status != "conflict" || result.Pages[0].Reason == nil || *result.Pages[0].Reason != "source-version" ||
		itemByID(result.Pages[0], "solo").Task.ID != solo.Task.ID || result.Pages[1].Status != "waiting" {
		t.Fatalf("late document update was not fenced: %+v", result.Pages)
	}
	api(4, "POST", path+"/creation/retry", "{}", 200)
	if sent := nextRequest().Input[0].Content[0].Text; !strings.Contains(sent, `"finished":["duplicate","solo"]`) ||
		!strings.Contains(sent, `"pending":[`) || !strings.Contains(sent, `"finishedCards":[`) ||
		!strings.Contains(sent, `"title":"Renamed existing work"`) || !strings.Contains(sent, `"title":"Independent work"`) {
		t.Fatalf("retry omitted previously saved positions: %s", sent)
	}
	if sent := nextRequest().Input[0].Content[0].Text; !strings.Contains(sent, `"target":`) ||
		!strings.Contains(sent, `"createdCards":[`) || !strings.Contains(sent, `"title":"Renamed existing work"`) ||
		!strings.Contains(sent, `"title":"Verify delivery"`) {
		t.Fatalf("dependent document missed completed positions: %s", sent)
	}
	result = wait(path)
	creation = result.Pages[0]
	if creation.Status != "saved" || creation.Attempt != 2 || result.Pages[1].Status != "saved" ||
		itemByID(creation, "solo").Task.ID != solo.Task.ID ||
		itemByID(creation, "duplicate").Task.ID != similar.ID ||
		itemByID(creation, "child").Status != "created" || itemByID(creation, "sub").Status != "created" {
		t.Fatalf("creation did not resume correctly: %+v", result.Pages)
	}
	var parentID int64
	if err := db.QueryRow(ctx, "SELECT parent_id FROM phara_tasks WHERE id=$1", itemByID(creation, "sub").Task.ID).Scan(&parentID); err != nil ||
		parentID != itemByID(creation, "child").Task.ID {
		t.Fatalf("expected child as parent: %d (%v)", parentID, err)
	}

	formerEpic := itemByID(creation, "epic").Task.ID
	path = create(`{"documents":[1],"createTasksIn":1,"sourceDoc":2,"after":["doc:1=create:all"],"instruction":"Review outdated positions"}`, 202)
	nextRequest()
	result = wait(path)
	if result.Pages[0].Status != "waiting" || result.Pages[1].Status != "waiting" {
		t.Fatalf("new plan did not wait for missing data: %+v", result.Pages)
	}
	due := itemByID(result.Pages[0], "parent").Problem.FieldID
	fix := fmt.Sprintf(`{"dateValues":[{"id":%d,"value":"2027-01-03"}]}`, due)
	parentPath := path + "/creation/items/parent"
	leafPath := path + "/creation/items/obsolete"
	keepPath := path + "/creation/items/keep"
	api(4, "POST", parentPath, `{"skipDecision":"confirm","attempt":1}`, 409)
	query(`WITH next AS (UPDATE phara_documents SET version=version+1 WHERE id=2 RETURNING id,version)
		INSERT INTO phara_document_versions(document_id,version,title,body,author_id)
		SELECT n.id,n.version,v.title,v.body,4 FROM next n
		JOIN phara_document_versions v ON v.document_id=n.id AND v.version=n.version-1`)
	api(4, "POST", parentPath, fix, 200)
	if got := wait(path).Pages[0]; got.Status != "conflict" {
		t.Fatalf("source change did not stop creation: %+v", got)
	}
	api(4, "POST", path+"/creation/retry", "{}", 200)
	nextRequest()
	result = wait(path)
	parent := itemByID(result.Pages[0], "parent")
	if parent.Status != "skip-proposed" || parent.SkipReason != "Removed from the current source" || parent.Task != nil ||
		result.Pages[1].Status != "waiting" || len(dispatched) != 0 {
		t.Fatalf("agent proposal applied without consent: %+v", result.Pages)
	}
	api(2, "POST", parentPath, `{"skipDecision":"confirm","attempt":2}`, 404)
	api(4, "POST", parentPath, `{"skipDecision":"confirm","attempt":1}`, 409)
	api(4, "POST", parentPath, `{"skipDecision":"confirm","attempt":2}`, 200)
	api(4, "POST", parentPath, `{"skipDecision":"confirm","attempt":2}`, 200)
	api(4, "POST", leafPath, `{"skipDecision":"confirm","attempt":2}`, 200)
	api(4, "POST", keepPath, `{"skipDecision":"keep","attempt":2}`, 200)
	result = wait(path)
	if itemByID(result.Pages[0], "child").Status != "parent-required" ||
		itemByID(result.Pages[0], "keep").Status != "attention" || result.Pages[1].Status != "waiting" || len(dispatched) != 0 {
		t.Fatalf("skip lost descendant or released dependent edit early: %+v", result.Pages)
	}
	api(4, "POST", path+"/creation/items/child", fmt.Sprintf(`{"parentTaskId":%d}`, similar.ID), 403)
	api(4, "POST", path+"/creation/items/child", fmt.Sprintf(`{"parentTaskId":%d}`, formerEpic), 200)
	api(4, "POST", keepPath, fix, 200)
	if sent := nextRequest().Input[0].Content[0].Text; !strings.Contains(sent, `"title":"Child to reparent"`) ||
		strings.Contains(sent, `"title":"Original parent"`) || strings.Contains(sent, `"title":"Obsolete item"`) {
		t.Fatalf("wrong card context after confirmed skips: %s", sent)
	}
	result = wait(path)
	creation = result.Pages[0]
	if creation.Status != "saved" || result.Pages[1].Status != "saved" ||
		itemByID(creation, "parent").Status != "skipped" || itemByID(creation, "obsolete").Status != "skipped" ||
		itemByID(creation, "keep").Task == nil || itemByID(creation, "child").Task == nil {
		t.Fatalf("wrong result after skip and reparenting: %+v", result.Pages)
	}
	if err := db.QueryRow(ctx, "SELECT parent_id FROM phara_tasks WHERE id=$1", itemByID(creation, "child").Task.ID).Scan(&parentID); err != nil || parentID != formerEpic {
		t.Fatalf("incorrect parent after confirmed skip: %d (%v)", parentID, err)
	}
	var skipEvents int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM phara_audit_events WHERE action='agent.creation.skip' AND object_id=$1", result.ID).Scan(&skipEvents); err != nil || skipEvents != 2 {
		t.Fatalf("replayed skip created another audit event: %d (%v)", skipEvents, err)
	}

	api(3, "PUT", "/api/spaces/2/tasks/settings", `{"code":"GATE"}`, 200)
	var gatedTask taskCard
	if err := json.Unmarshal(api(4, "POST", "/api/spaces/2/tasks", `{"title":"Gated context target"}`, 201), &gatedTask); err != nil {
		t.Fatal(err)
	}
	path = create(fmt.Sprintf(`{"documents":[2,4],"tasks":[1,%[1]d],"createTasksIn":1,
		"after":["doc:2=create:all","task:1=create:all","task:%[1]d=create:all","task:%[1]d=doc:2"],
		"instruction":"Check result context"}`, gatedTask.ID), 202)
	for range 4 {
		sent := nextRequest().Input[0].Content[0].Text
		switch {
		case strings.Contains(sent, `"pending":`):
		case strings.Contains(sent, `"target":{"title":"AUTO-LINKED-SOURCE"`):
			if strings.Contains(sent, `"createdCards"`) {
				t.Fatalf("independent document received creation context: %s", sent)
			}
		default:
			if !strings.Contains(sent, `"title":"Result context sentinel"`) || strings.Contains(sent, "Gated context target") {
				t.Fatalf("wrong creation context before the gate: %s", sent)
			}
		}
	}
	api(2, "PUT", spaceRoute(1), `{"model":""}`, 200)
	close(creationContextReply)
	if sent := nextRequest().Input[0].Content[0].Text; !strings.Contains(sent, `"title":"Gated context target"`) ||
		strings.Contains(sent, `"createdCards"`) || strings.Contains(sent, "Result context sentinel") {
		t.Fatalf("gated task received card data after transfer revocation: %s", sent)
	}
	page = wait(path).Pages[0]
	if page.Status != "saved" || !bytes.Contains(page.Skipped, []byte("creation-context-transfer")) {
		t.Fatalf("gated task did not report omitted creation context: %+v", page)
	}

	// Copy a visible comment file and remove a direct attachment in the same revision sequence.
	var note struct{ ID int64 }
	commentsPath := taskPath + "/comments"
	if err := json.Unmarshal(api(4, "POST", commentsPath, `{"requestId":"agent-attachment-fixture","body":"Source file"}`, 200), &note); err != nil {
		t.Fatal(err)
	}
	upload := func(route, name, content string) taskAttachment {
		t.Helper()
		r := httptest.NewRequestWithContext(ctx, http.MethodPost, route+"/attachments", strings.NewReader(content))
		r.Header.Set("Origin", app.origin)
		r.Header.Set("X-Phara-Filename", name)
		r.AddCookie(&http.Cookie{Name: "phara_session", Value: cookies[4]})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		var file taskAttachment
		if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &file) != nil {
			t.Fatalf("upload returned %d: %s", w.Code, w.Body.Bytes())
		}
		return file
	}
	const fileContents = "ATTACHMENT CONTENT FIXTURE"
	sourceFile := upload(fmt.Sprintf("%s/%d", commentsPath, note.ID), "selected-source.txt", fileContents)
	otherSource := upload(taskPath, "unselected-source.txt", fileContents)
	var hiddenNote struct{ ID int64 }
	if err := json.Unmarshal(api(4, "POST", commentsPath, `{"requestId":"agent-hidden-fixture","body":"Hidden file"}`, 200), &hiddenNote); err != nil {
		t.Fatal(err)
	}
	hiddenPath := fmt.Sprintf("%s/%d", commentsPath, hiddenNote.ID)
	hiddenFile := upload(hiddenPath, "private-comment.txt", fileContents)
	api(4, "DELETE", hiddenPath, `{"version":1}`, 200)
	const pdfContents = "%PDF-1.4\n% synthetic transport fixture"
	pdfFile := upload(taskPath, "analysis.pdf", pdfContents)
	var imageContents bytes.Buffer
	if err := png.Encode(&imageContents, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	imageFile := upload(taskPath, "analysis.png", imageContents.String())
	invalidFile := upload(taskPath, "invalid.txt", "invalid\x00text")
	largeFile := upload(taskPath, "large-analysis.txt", strings.Repeat("x", agentAttachmentTextLimit+1))
	targetPath := fmt.Sprintf("/api/spaces/2/tasks/%d", gatedTask.ID)
	oldFile := upload(targetPath, "old-target.txt", "old")
	readTarget := func() []taskAttachment {
		t.Helper()
		var detail struct{ Attachments []taskAttachment }
		if err := json.Unmarshal(api(4, "GET", targetPath, "", 200), &detail); err != nil {
			t.Fatal(err)
		}
		return detail.Attachments
	}
	editAttachments := func(target, copyID, removeID int64, hold bool, chosen ...int64) string {
		t.Helper()
		instruction := fmt.Sprintf("Change attachments %d %d", copyID, removeID)
		if hold {
			instruction += " wait"
		}
		body, err := json.Marshal(agentInput{Tasks: []int64{target}, AttachmentSources: chosen, Instruction: instruction})
		if err != nil {
			t.Fatal(err)
		}
		return create(string(body), 202)
	}
	path = editAttachments(gatedTask.ID, sourceFile.ID, oldFile.ID, false, sourceFile.ID)
	if sent := nextRequest().Input[0].Content[0].Text; strings.Contains(sent, sourceFile.Name) || strings.Contains(sent, fileContents) {
		t.Fatalf("provider received attachment from transfer-disabled space: %s", sent)
	}
	page = wait(path).Pages[0]
	files := readTarget()
	if page.Status != "failed" || !bytes.Contains(page.Skipped, []byte("attachment-source-transfer")) || len(files) != 1 || files[0].ID != oldFile.ID {
		t.Fatalf("unapproved copy changed target or hid the skip: %+v, %+v", page, files)
	}

	api(2, "PUT", spaceRoute(1), `{"model":"b-model"}`, 200)
	path = editAttachments(gatedTask.ID, sourceFile.ID, oldFile.ID, false, sourceFile.ID, hiddenFile.ID)
	if sent := nextRequest().Input[0].Content[0].Text; !strings.Contains(sent, sourceFile.Name) || !strings.Contains(sent, oldFile.Name) ||
		strings.Contains(sent, hiddenFile.Name) || strings.Contains(sent, otherSource.Name) || strings.Contains(sent, fileContents) {
		t.Fatalf("incorrect metadata in attachment edit: %s", sent)
	}
	result = wait(path)
	page = result.Pages[0]
	files = readTarget()
	if page.Status != "saved" || !bytes.Contains(page.Skipped, []byte("attachment-source-unavailable")) ||
		len(files) != 1 || files[0].Name != sourceFile.Name || files[0].ID == sourceFile.ID {
		t.Fatalf("incorrect copied file or removal: %+v, %+v", page, files)
	}
	copiedID := files[0].ID
	if body := api(4, "GET", fmt.Sprintf("%s/attachments/%d", targetPath, copiedID), "", 200); string(body) != fileContents {
		t.Fatalf("copied attachment returned %q", body)
	}
	var history []string
	if err := db.QueryRow(ctx, `SELECT array_agg(attachment_change->>'name' ORDER BY version) FROM phara_task_versions
		WHERE task_id=$1 AND agent_job_id=$2 AND author_id=4`, gatedTask.ID, result.ID).Scan(&history); err != nil ||
		len(history) != 2 || history[0] != oldFile.Name || history[1] != sourceFile.Name {
		t.Fatalf("attachment history lost agent or initiator: %v (%v)", history, err)
	}
	path = editAttachments(gatedTask.ID, sourceFile.ID, 0, false, sourceFile.ID)
	nextRequest()
	page = wait(path).Pages[0]
	files = readTarget()
	if page.Status != "unchanged" || len(files) != 1 || files[0].ID != copiedID {
		t.Fatalf("copy repeated an existing attachment: %+v, %+v", page, files)
	}
	path = editAttachments(gatedTask.ID, otherSource.ID, sourceFile.ID, false)
	nextRequest()
	page = wait(path).Pages[0]
	files = readTarget()
	if page.Reason == nil || *page.Reason != "invalid-task-attachment-edit" || len(files) != 1 || files[0].ID != copiedID {
		t.Fatalf("model could copy an unselected file or remove from an unselected card: %+v, %+v", page, files)
	}
	path = editAttachments(gatedTask.ID, otherSource.ID, copiedID, true, otherSource.ID)
	if sent := nextRequest().Input[0].Content[0].Text; !strings.Contains(sent, otherSource.Name) {
		t.Fatalf("role revocation fixture did not offer the source: %s", sent)
	}
	query("UPDATE phara_space_teams SET role='reader' WHERE space_id=1 AND team_id=1")
	close(attachmentReply)
	page = wait(path).Pages[0]
	files = readTarget()
	if page.Reason == nil || *page.Reason != "task-attachment-unavailable" || len(files) != 1 || files[0].ID != copiedID {
		t.Fatalf("source access revocation did not roll back removal and copy: %+v, %+v", page, files)
	}

	analyze := func(ids ...int64) string {
		t.Helper()
		body, err := json.Marshal(agentInput{Tasks: []int64{gatedTask.ID}, AttachmentInputs: ids, Instruction: "Analyze attachments"})
		if err != nil {
			t.Fatal(err)
		}
		return create(string(body), 202)
	}
	api(3, "PUT", spaceRoute(2), `{"model":"a-model"}`, 200)
	path = analyze(sourceFile.ID, pdfFile.ID, imageFile.ID, hiddenFile.ID, invalidFile.ID, largeFile.ID)
	parts := nextRequest().Input[0].Content
	if len(parts) != 5 || !strings.Contains(parts[0].Text, fileContents) || strings.Contains(parts[0].Text, `"copyAttachments"`) ||
		strings.Contains(parts[0].Text, otherSource.Name) || strings.Contains(parts[0].Text, hiddenFile.Name) ||
		parts[2].Type != "input_file" || parts[2].Filename != fmt.Sprintf("attachment-%d.pdf", pdfFile.ID) ||
		parts[2].FileData != "data:application/pdf;base64,"+base64.StdEncoding.EncodeToString([]byte(pdfContents)) ||
		parts[4].Type != "input_image" || parts[4].ImageURL != "data:image/png;base64,"+base64.StdEncoding.EncodeToString(imageContents.Bytes()) {
		t.Fatalf("attachment analysis sent incorrect content: %+v", parts)
	}
	page = wait(path).Pages[0]
	if page.Status != "saved" || !bytes.Contains(page.Skipped, []byte("attachment-input-unavailable")) ||
		!bytes.Contains(page.Skipped, []byte("attachment-input-format")) || !bytes.Contains(page.Skipped, []byte("attachment-input-limit")) {
		t.Fatalf("analysis did not save or report omitted inputs: %+v", page)
	}

	api(3, "PUT", spaceRoute(2), `{"model":"b-model"}`, 200)
	path = analyze(sourceFile.ID, pdfFile.ID, imageFile.ID)
	parts = nextRequest().Input[0].Content
	if len(parts) != 1 || !strings.Contains(parts[0].Text, fileContents) || strings.Contains(parts[0].Text, pdfFile.Name) {
		t.Fatalf("text-only model received binary content: %+v", parts)
	}
	if page = wait(path).Pages[0]; !bytes.Contains(page.Skipped, []byte("attachment-input-model")) {
		t.Fatalf("model-related skip was omitted: %+v", page)
	}

	api(2, "PUT", spaceRoute(1), `{"model":""}`, 200)
	path = analyze(sourceFile.ID, pdfFile.ID)
	parts = nextRequest().Input[0].Content
	if len(parts) != 1 || strings.Contains(parts[0].Text, `"attachmentInputs"`) {
		t.Fatalf("transfer-disabled source sent attachment data: %+v", parts)
	}
	if page = wait(path).Pages[0]; !bytes.Contains(page.Skipped, []byte("attachment-input-transfer")) {
		t.Fatalf("transfer-related skip was omitted: %+v", page)
	}

	cancel2()
	<-done2
	mixedPath := create(fmt.Sprintf(`{"documents":[2],"tasks":[%d],"instruction":"Rollout gate check"}`, gatedTask.ID), 202)
	enabledMux := mux
	closedService, err := New(db, app.origin, base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	closedService.DisableTasks()
	closedQueue := &agentQueue{Service: closedService, openAI: q.openAI, images: dir}
	mux = http.NewServeMux()
	closedService.Register(mux)
	closedService.RegisterTaskAttachments(mux, dir, 1024)
	closedQueue.register(mux)
	if session := api(4, "GET", "/api/auth/session", "", 200); !bytes.Contains(session, []byte(`"tasksEnabled":false`)) {
		t.Fatalf("browser did not receive closed task state: %s", session)
	}
	for _, route := range []string{targetPath, targetPath + "/attachments/1", "/api/tasks/search?q=card",
		"/api/task-notifications", "/api/spaces/2/documents/2/tasks"} {
		api(4, "GET", route, "", 404)
	}
	if result := api(4, "GET", "/api/v1/tasks/1", "", 404); !bytes.Contains(result, []byte(`"tasks-disabled"`)) {
		t.Fatalf("CLI did not receive closed task state: %s", result)
	}
	api(4, "GET", "/api/spaces/2/documents/2", "", 200)
	api(4, "GET", mixedPath, "", 404)
	api(4, "POST", mixedPath+"/pages/2/retry", "{}", 404)
	api(4, "POST", mixedPath+"/cancel", "{}", 404)
	create(`{"documents":[2],"createTasksIn":2,"instruction":"Blocked creation"}`, 409)
	create(fmt.Sprintf(`{"tasks":[%d],"instruction":"Blocked task edit"}`, gatedTask.ID), 409)
	docPath := create(`{"documents":[2],"instruction":"No changes prerequisite"}`, 202)
	closedCtx, closeWorker := context.WithCancel(ctx)
	closedDone := make(chan struct{})
	go func() { defer close(closedDone); closedQueue.run(closedCtx) }()
	defer func() { closeWorker(); <-closedDone }()
	if sent := nextRequest().Input[0].Content[0].Text; !strings.Contains(sent, "No changes prerequisite") {
		t.Fatalf("closed worker dispatched mixed job: %s", sent)
	}
	if result := wait(docPath); result.Pages[0].Status != "unchanged" {
		t.Fatalf("document-only job stopped with tasks disabled: %+v", result.Pages)
	}
	if jobs := api(4, "GET", "/api/agent/jobs", "", 200); !bytes.Contains(jobs, []byte(`"jobs":[`)) || bytes.Contains(jobs, []byte("Rollout gate check")) {
		t.Fatalf("mixed jobs were visible while tasks were closed: %s", jobs)
	}
	closeWorker()
	<-closedDone
	mux = enabledMux
	workerCtx3, cancel3 := context.WithCancel(ctx)
	done3 := make(chan struct{})
	go func() { defer close(done3); q.run(workerCtx3) }()
	defer func() { cancel3(); <-done3 }()
	for range 2 {
		if sent := nextRequest().Input[0].Content[0].Text; !strings.Contains(sent, "Rollout gate check") {
			t.Fatalf("worker missed paused job after reopening tasks: %s", sent)
		}
	}
	if result := wait(mixedPath); len(result.Pages) != 2 || result.Pages[0].Status != "saved" || result.Pages[1].Status != "saved" {
		t.Fatalf("mixed job did not resume: %+v", result.Pages)
	}
}
