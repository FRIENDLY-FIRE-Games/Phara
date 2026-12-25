package auth

import (
	"encoding/json"
	"strings"
	"testing"

	"phara/internal/collaboration"
)

func TestRichEditorSchemaMarkdownYjs(t *testing.T) {
	body := json.RawMessage(`{"type":"doc","content":[{"type":"heading","attrs":{"level":2,"textAlign":"center"},"content":[{"type":"text","text":"Heading","marks":[{"type":"bold"},{"type":"textStyle","attrs":{"color":"#237db5"}},{"type":"highlight","attrs":{"color":"#f6d675"}}]}]},{"type":"paragraph","attrs":{"textAlign":"justify"},"content":[{"type":"text","text":"Other","marks":[{"type":"highlight","attrs":{"color":"#ffd4c5"}}]}]}]}`)
	canonical, valid := normalizeDocumentBody(body)
	if !valid {
		t.Fatal("valid rich document rejected")
	}
	for _, bad := range []string{strings.Replace(string(body), "#237db5", "red", 1), strings.Replace(string(body), "#237db5", "#237db5; background:url(https://evil.example)", 1), strings.Replace(string(body), "#237db5", "#237DB5", 1), strings.Replace(string(body), `"color":"#237db5"`, `"color":"#237db5","style":"evil"`, 1), strings.Replace(string(body), `"textAlign":"center"`, `"textAlign":"rtl"`, 1), strings.Replace(string(body), `"textAlign":"center"`, `"textAlign":42`, 1)} {
		if _, ok := normalizeDocumentBody(json.RawMessage(bad)); ok {
			t.Errorf("invalid formatting accepted: %s", bad)
		}
	}
	markdown, err := exportDocumentMarkdown(canonical)
	if err != nil || !strings.Contains(markdown, "phara-node") {
		t.Fatalf("rich structured fallback %s %v", markdown, err)
	}
	imported, err := parseDocumentMarkdown([]byte(markdown))
	if err != nil || !sameMarkdownBody(imported, canonical) {
		t.Fatalf("Markdown roundtrip lost styles %s %v", imported, err)
	}
	checkpoint, err := collaboration.SeedDocument("Rich", canonical)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := collaboration.Open(checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Destroy()
	projected, err := collaboration.Body(doc)
	if err != nil {
		t.Fatal(err)
	}
	normalized, valid := normalizeDocumentBody(projected)
	if !valid || !sameMarkdownBody(normalized, canonical) {
		t.Fatalf("Yjs roundtrip lost marks: %s", projected)
	}
}

func TestDefaultMarkdownHighlight(t *testing.T) {
	body, err := parseDocumentMarkdown([]byte(`before ==**marked** phrase== after \=\=escaped\=\= and ` + "`==code==`"))
	if err != nil {
		t.Fatal(err)
	}
	var doc documentNode
	if err := json.Unmarshal(body, &doc); err != nil {
		t.Fatal(err)
	}
	highlighted := 0
	for _, node := range doc.Content[0].Content {
		for _, mark := range node.Marks {
			if mark.Type == "highlight" {
				if mark.Attrs["color"] != defaultDocumentHighlight {
					t.Fatal("wrong highlight color")
				}
				highlighted++
			}
		}
	}
	if highlighted != 2 {
		t.Fatalf("expected nested bold and plain highlight, got %d: %s", highlighted, body)
	}
	markdown, err := exportDocumentMarkdown(body)
	if err != nil {
		t.Fatal(err)
	}
	next, err := parseDocumentMarkdown([]byte(markdown))
	if err != nil || !sameMarkdownBody(body, next) {
		t.Fatalf("highlight markdown lost content %s: %v", markdown, err)
	}
	plain, err := parseDocumentMarkdown([]byte(`x = y and \=\=literal\=\=`))
	if err != nil || strings.Contains(string(plain), `"highlight"`) {
		t.Fatalf("literal delimiter changed %s %v", plain, err)
	}
}
