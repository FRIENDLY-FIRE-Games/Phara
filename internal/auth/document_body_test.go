package auth

import (
	"encoding/json"
	"testing"
)

func TestDocumentBodyMatchesEditorStructure(t *testing.T) {
	tests := []struct {
		name  string
		body  string
		valid bool
	}{
		{"empty", emptyDocument, true},
		{"formatted", `{"type":"doc","content":[{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"Heading"}]},{"type":"orderedList","attrs":{"start":1,"type":null},"content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"Step","marks":[{"type":"bold"}]}]}]}]},{"type":"codeBlock","attrs":{"language":"sh"},"content":[{"type":"text","text":"phara check"}]}]}`, true},
		{"inline at root", `{"type":"doc","content":[{"type":"text","text":"Not a block"}]}`, false},
		{"malformed list", `{"type":"doc","content":[{"type":"orderedList","content":[{"type":"paragraph"}]}]}`, false},
		{"unsupported attribute", `{"type":"doc","content":[{"type":"paragraph","attrs":{"onclick":"danger"}}]}`, false},
		{"text with NUL", `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"ab\u0000c"}]}]}`, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, got := normalizeDocumentBody(json.RawMessage(test.body)); got != test.valid {
				t.Fatalf("normalizeDocumentBody validity = %t, want %t", got, test.valid)
			}
		})
	}
}

func TestDocumentBodyCanonicalizesPropertyNames(t *testing.T) {
	normalized, valid := normalizeDocumentBody(json.RawMessage(`{"TYPE":"doc", "CONTENT":[{"TYPE":"paragraph"}]}`))
	if !valid || string(normalized) != emptyDocument {
		t.Fatalf("unexpected canonical document %s", normalized)
	}
}
