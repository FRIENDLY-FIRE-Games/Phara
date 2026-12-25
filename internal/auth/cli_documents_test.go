package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMarkdownRoundTripPreservesCommonElements(t *testing.T) {
	image := "/api/spaces/1/documents/2/images/" + strings.Repeat("a", 43)
	source := strings.Join([]string{
		"# Выпуск", "", "См. [план](/?space=1&document=3). **Важно** и `--dry-run`.", "",
		"| Параметр | Порт |", "| --- | ---: |", "| DB_PORT | 5432 |", "",
		"- [x] Проверить сборку", "- [ ] Открыть отчёт", "",
		"```sh", "phara check http://127.0.0.1:8080/readyz", "```", "",
		"![Скриншот](" + image + ")", "",
	}, "\n")
	body, err := parseDocumentMarkdown([]byte(source))
	if err != nil {
		t.Fatal(err)
	}
	out, err := exportDocumentMarkdown(body)
	if err != nil || strings.Contains(out, structuredFence) {
		t.Fatalf("expected normal Markdown throughout: %q, %v", out, err)
	}
	result, err := parseDocumentMarkdown([]byte(out))
	if err != nil || !sameMarkdownBody(body, result) {
		t.Fatalf("round trip changed the document: %s", result)
	}
}

func TestMarkdownKeepsTableWidthsAndRejectsUnsupportedMarkup(t *testing.T) {
	body := json.RawMessage(`{"type":"doc","content":[{"type":"table","content":[{"type":"tableRow","content":[
		{"type":"tableHeader","attrs":{"colspan":1,"rowspan":1,"colwidth":[120]},
		"content":[{"type":"paragraph","content":[{"type":"text","text":"Параметр"}]}]}]}]}]}`)
	out, err := exportDocumentMarkdown(body)
	if err != nil || !strings.Contains(out, structuredFence) {
		t.Fatalf("expected lossless table representation: %q, %v", out, err)
	}
	result, err := parseDocumentMarkdown([]byte(out))
	if err != nil || !sameMarkdownBody(result, body) {
		t.Fatalf("table attributes lost: %s", result)
	}
	for _, input := range []string{"[Опасная ссылка](javascript:alert%281%29)", "<div>HTML</div>", "текст\x00"} {
		if _, err := parseDocumentMarkdown([]byte(input)); err == nil {
			t.Fatalf("unsupported source accepted: %q", input)
		}
	}
}

func TestCLIRedirectAndBearerSeparation(t *testing.T) {
	valid := "http://127.0.0.1:18200/callback"
	if _, ok := validCLIRedirect(valid); !ok {
		t.Fatal("loopback callback should be accepted")
	}
	for _, input := range []string{valid + "?x=1", "https://example.test/callback", "http://localhost:18200/callback", "http://127.0.0.1:0/callback"} {
		if _, ok := validCLIRedirect(input); ok {
			t.Fatalf("unsupported callback accepted: %s", input)
		}
	}
	service := &Service{}
	mux := http.NewServeMux()
	service.Register(mux)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/documents/1/markdown", nil)
	req.AddCookie(&http.Cookie{Name: "phara_session", Value: strings.Repeat("a", 43)})
	result := httptest.NewRecorder()
	mux.ServeHTTP(result, req)
	if result.Code != 401 || !strings.Contains(result.Body.String(), "cli-credentials") {
		t.Fatalf("web cookie passed the bearer check: %d %s", result.Code, result.Body)
	}
}
