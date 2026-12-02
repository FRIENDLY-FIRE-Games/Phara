package auth

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOpenAIDocumentProtectsReferences(t *testing.T) {
	content := documentContent{Title: "Target", Body: json.RawMessage(`{"type":"doc","content":[
		{"type":"paragraph","content":[{"type":"text","text":"Editable"}]},
		{"type":"paragraph","content":[{"type":"text","text":"Private label","marks":[{"type":"link","attrs":{"href":"/?space=4&document=9"}}]}]}
	]}`)}
	payload, err := buildOpenAIRequest("fixture-model", agentRequest{Target: content, Instruction: "Update"}, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	body := payload.body()
	defer body.Close()
	raw, err := io.ReadAll(body)
	if err != nil {
		t.Fatal(err)
	}
	input := string(raw)
	if !json.Valid(raw) || int64(len(raw)) != payload.length() {
		t.Fatalf("invalid request body: %s", raw)
	}
	for _, expected := range []string{"Editable", "protected", "json_schema", `"store":false`} {
		if !strings.Contains(input, expected) {
			t.Errorf("missing %q in request", expected)
		}
	}
	if strings.Contains(input, "Private label") || strings.Contains(input, "document=9") {
		t.Fatalf("private reference left the target: %s", raw)
	}
	changed, err := applyOpenAIEdits(content, []openAIEdit{{new(0), new(1), new("Changed")}})
	if err != nil || !strings.Contains(string(changed), "Private label") || !strings.Contains(string(changed), "Changed") {
		t.Fatalf("valid edit failed or lost protected content: %s %v", changed, err)
	}
	for _, edit := range []openAIEdit{
		{new(1), new(2), new("")},
		{new(-1), new(0), new("Changed")},
		{new(0), new(1), nil},
		{new(0), new(1), new("[Invented](/?space=4&document=9)")},
	} {
		if _, err := applyOpenAIEdits(content, []openAIEdit{edit}); !errors.Is(err, errDocumentMarkdown) {
			t.Fatalf("accepted unsafe edit: %+v", edit)
		}
	}
}

func TestOpenAIImagePayloadStream(t *testing.T) {
	path := filepath.Join(t.TempDir(), "synthetic")
	if err := os.WriteFile(path, []byte{1, 2, 3, 4}, 0o600); err != nil {
		t.Fatal(err)
	}
	payload, err := buildOpenAIRequest("model", agentRequest{Target: documentContent{Body: json.RawMessage(emptyDocument)}}, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	payload.files = []openAIFile{{number: 7, path: path, mime: "image/png", size: 4}}
	body := payload.body()
	defer body.Close()
	raw, err := io.ReadAll(body)
	if err != nil || int64(len(raw)) != payload.length() || !json.Valid(raw) ||
		!strings.Contains(string(raw), `"type":"input_image"`) ||
		!strings.Contains(string(raw), "data:image/png;base64,AQIDBA==") ||
		strings.Contains(string(raw), path) {
		t.Fatalf("image JSON incorrect (length %d / %d): %s %v", len(raw), payload.length(), raw, err)
	}
}

type openAITestTransport func(*http.Request) (*http.Response, error)

func (receive openAITestTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return receive(r)
}

func TestOpenAIResponsesProtocol(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		body       string
		wantReason string
		rateLimit  bool
	}{
		{"edit", 200, `{"status":"completed","output":[{"type":"reasoning"},{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"{\"edits\":[{\"start\":0,\"end\":1,\"markdown\":\"Next\"}],\"images\":[]}"}]}]}`, "", false},
		{"refusal", 200, `{"status":"completed","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"refusal","refusal":"No"}]}]}`, "provider-refusal", false},
		{"rate limit", 429, `{"error":{"code":"rate_limit_exceeded"}}`, "", true},
		{"quota", 429, `{"error":{"code":"insufficient_quota"}}`, "provider-quota", false},
		{"undetermined", 503, `{"error":{"type":"server_error"}}`, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mock := openAITestTransport(func(r *http.Request) (*http.Response, error) {
				if r.Method != http.MethodPost || r.URL.Path != "/v1/responses" || r.Header.Get("Authorization") != "Bearer synthetic" ||
					r.Header.Get("Content-Type") != "application/json" {
					t.Error("invalid Responses API request")
				}
				body, err := io.ReadAll(r.Body)
				if err != nil || !json.Valid(body) || r.ContentLength != int64(len(body)) {
					t.Errorf("invalid request body: %v", err)
				}
				return &http.Response{StatusCode: tc.status,
					Header: http.Header{"Retry-After": {"3"}}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})
			p := &openAIClient{endpoint: openAIResponsesURL, apiKey: "synthetic", http: &http.Client{Transport: mock}}
			payload, err := buildOpenAIRequest("fixture", agentRequest{Target: documentContent{Body: json.RawMessage(emptyDocument)}}, nil, false)
			if err != nil {
				t.Fatal(err)
			}
			wrote, done := p.start(t.Context(), payload)
			<-wrote
			result := <-done
			if tc.rateLimit {
				var limit openAIRateLimit
				if !errors.As(result.err, &limit) || limit.retryAfter != 3*time.Second {
					t.Fatalf("rate limit result = %+v", result)
				}
			} else if tc.wantReason != "" {
				var failure agentPageFailure
				if !errors.As(result.err, &failure) || failure.reason != tc.wantReason {
					t.Fatalf("expected %s, got %v", tc.wantReason, result.err)
				}
			} else if tc.status == 200 {
				if result.err != nil || len(result.Edits) != 1 || *result.Edits[0].Markdown != "Next" {
					t.Fatalf("edit result = %+v, error %v", result, result.err)
				}
			} else if result.err == nil || errors.Is(result.err, errAgentRejected) {
				t.Fatalf("uncertain request must not retry automatically: %+v", result)
			}
		})
	}
}
