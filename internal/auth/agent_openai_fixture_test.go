package auth

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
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
	ctx, stop := context.WithTimeout(t.Context(), 25*time.Second)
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
			}
		}
	}
	dispatched := make(chan outgoing, 10)
	replies := make(chan struct{})
	imageReplies := make(chan struct{})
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
		_, _ = fmt.Fprintf(w, `{"status":"completed","output":[{"type":"message","role":"assistant","status":"completed",
			"content":[{"type":"output_text","text":%q}]}]}`, output)
	}))
	mock.EnableHTTP2 = true
	mock.StartTLS()
	defer mock.Close()
	q := &agentQueue{Service: app, openAI: &openAIClient{endpoint: mock.URL, apiKey: "synthetic", http: mock.Client()}, images: dir}
	mux := http.NewServeMux()
	q.registerOpenAIPolicy(mux)
	mux.HandleFunc("POST /api/agent/jobs", q.sameOrigin(q.create))
	mux.HandleFunc("GET /api/agent/jobs/{job}", q.get)
	mux.HandleFunc("POST /api/agent/jobs/{job}/pages/{document}/retry", q.sameOrigin(q.change(true)))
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
}
