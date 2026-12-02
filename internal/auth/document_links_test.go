package auth

import (
	"encoding/json"
	"testing"
)

func TestDocumentMentionsKeepSeparateRuns(t *testing.T) {
	body := json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[
		{"type":"text","text":"Сначала откройте "},
		{"type":"text","text":"главный ","marks":[{"type":"link","attrs":{"href":"/?space=1&document=2"}}]},
		{"type":"text","text":"план","marks":[{"type":"bold"},{"type":"link","attrs":{"href":"/?space=1&document=2"}}]},
		{"type":"text","text":". Затем обновите "},
		{"type":"text","text":"план","marks":[{"type":"link","attrs":{"href":"/?space=1&document=2"}}]},
		{"type":"text","text":"."}
	]}]}`)
	canonical, valid := normalizeDocumentBody(body)
	if !valid {
		t.Fatal("valid document was rejected")
	}
	refs, err := referencesInDocument(canonical)
	if err != nil || len(refs.Mentions) != 2 {
		t.Fatalf("mentions = %+v, error = %v", refs.Mentions, err)
	}
	for index, quote := range []string{"Сначала откройте главный план.", "Затем обновите план."} {
		mention := refs.Mentions[index]
		if mention.Target != (documentPointer{SpaceID: 1, DocumentID: 2}) || mention.Quote != quote {
			t.Fatalf("mention %d = %+v, want %q", index, mention, quote)
		}
	}
}

func TestDocumentMediaRequiresLocalReferences(t *testing.T) {
	for _, body := range []string{
		`{"type":"doc","content":[{"type":"image","attrs":{"src":"https://other.example/image.png"}}]}`,
		`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"link","marks":[{"type":"link","attrs":{"href":"//other.example/?space=1&document=2"}}]}]}]}`,
		`{"type":"doc","content":[{"type":"image","attrs":{"src":"/api/spaces/1/documents/2/images/../file"}}]}`,
	} {
		if _, valid := normalizeDocumentBody(json.RawMessage(body)); valid {
			t.Fatalf("accepted a nonlocal reference: %s", body)
		}
	}
}
