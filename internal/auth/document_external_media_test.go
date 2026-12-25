package auth

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDocumentExternalPreviewMarks(t *testing.T) {
	for _, source := range []string{
		`[Legacy](/?space=1&document=2)`,
		`[Plain](https://example.test/path?a=1&b=2#anchor)`,
		`[**Page**](<https://example.test/article> "phara-preview:page")`,
		`[Video](<https://youtu.be/fixture> "phara-preview:video")`,
		`[Image](<https://example.test/photo.png> "phara-preview:image")`,
		`[Local explicit open](http://127.0.0.1:8080/)`,
	} {
		body, err := parseDocumentMarkdown([]byte(source))
		if err != nil {
			t.Fatalf("rejected %s: %v", source, err)
		}
		out, err := exportDocumentMarkdown(body)
		if err != nil || strings.Contains(out, structuredFence) {
			t.Fatalf("not ordinary Markdown: %s (%v)", out, err)
		}
		restored, err := parseDocumentMarkdown([]byte(out))
		if err != nil || !sameMarkdownBody(body, restored) {
			t.Fatalf("round-trip changed %s: %s %v", source, restored, err)
		}
		refs, err := referencesInDocument(body)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(source, "/?space=") {
			if len(refs.Mentions) != 1 {
				t.Fatal("legacy link reference lost")
			}
		} else if len(refs.Mentions)+len(refs.Images) != 0 {
			t.Fatal("external URL must not become an internal reference or fetch")
		}
	}
}

func TestDocumentRejectsUnsafePreviewAndRemoteImage(t *testing.T) {
	for _, attrs := range []string{
		`{"href":"javascript:alert(1)","preview":"video"}`,
		`{"href":"data:text/html,test","preview":"page"}`,
		`{"href":"file:///etc/passwd","preview":"page"}`,
		`{"href":"//example.test/path","preview":"page"}`,
		`{"href":"https://user:pass@example.test/","preview":"page"}`,
		`{"href":"https://example.test/\nfoo","preview":"page"}`,
		`{"href":"https://example.test/","preview":"iframe"}`,
		`{"href":"https://example.test/","preview":{}}`,
		`{"href":"/?space=1&document=2","preview":"page"}`,
	} {
		body := json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"link","marks":[{"type":"link","attrs":` + attrs + `}]}]}]}`)
		if _, valid := normalizeDocumentBody(body); valid {
			t.Fatalf("accepted unsafe preview %s", attrs)
		}
	}
	for _, source := range []string{`![remote](https://example.test/track.png)`, `[link](https://example.test/ "phara-preview:iframe")`, `[link](/?space=1&document=2 "phara-preview:page")`, `[link](https://example.test/ "other title")`} {
		if _, err := parseDocumentMarkdown([]byte(source)); err == nil {
			t.Fatalf("accepted unsupported %s", source)
		}
	}
	body := json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"link","marks":[{"type":"link","attrs":{"href":"https://example.test/","preview":"video","target":"_self","onclick":"alert(1)","rel":"opener"}}]}]}]}`)
	normalized, valid := normalizeDocumentBody(body)
	if !valid || strings.Contains(string(normalized), "onclick") || strings.Contains(string(normalized), "opener") || !strings.Contains(string(normalized), `"preview":"video"`) {
		t.Fatalf("unsafe attrs or lost preview: %s", normalized)
	}
}
