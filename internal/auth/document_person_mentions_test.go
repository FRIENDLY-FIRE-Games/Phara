package auth

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"phara/internal/collaboration"
)

const personMentionFixture = `{"type":"userMention","attrs":{"accountId":42,"handleSnapshot":"roman.b","serverScope":"63b60d51-7692-4c48-9cc2-44bc578b271a"}}`

func personFixtureBody(node string) json.RawMessage {
	return json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Hello "},` + node + `]}]}`)
}

func TestDocumentPersonMentionSchema(t *testing.T) {
	body, valid := normalizeDocumentBody(personFixtureBody(personMentionFixture))
	if !valid {
		t.Fatal("atom rejected")
	}
	refs, err := referencesInDocument(body)
	if err != nil || len(refs.PersonMentions) != 1 || refs.PersonMentions[0].AccountID != 42 || len(refs.Mentions) != 0 {
		t.Fatalf("invalid refs %+v %v", refs, err)
	}
	for _, bad := range []string{
		strings.Replace(personMentionFixture, `42`, `0`, 1), strings.Replace(personMentionFixture, `42`, `9007199254740992`, 1), strings.Replace(personMentionFixture, `42`, `"42"`, 1),
		strings.Replace(personMentionFixture, `roman.b`, `Roman`, 1), strings.Replace(personMentionFixture, `roman.b`, `<img>`, 1),
		strings.Replace(personMentionFixture, `63b60d51-7692-4c48-9cc2-44bc578b271a`, `foreign`, 1),
		strings.Replace(personMentionFixture, `"accountId":42`, `"accountId":42,"src":"https://evil.example/x"`, 1),
		strings.Replace(personMentionFixture, `"attrs":{`, `"marks":[{"type":"bold"}],"attrs":{`, 1),
		strings.Replace(personMentionFixture, `"attrs":{`, `"content":[{"type":"text","text":"X"}],"attrs":{`, 1),
	} {
		if _, valid := normalizeDocumentBody(personFixtureBody(bad)); valid {
			t.Errorf("accepted %s", bad)
		}
	}
	code := json.RawMessage(`{"type":"doc","content":[{"type":"codeBlock","content":[` + personMentionFixture + `]}]}`)
	if _, valid := normalizeDocumentBody(code); valid {
		t.Fatal("atom in code block")
	}
}

func TestDocumentPersonMentionLosslessMarkdownAndYjs(t *testing.T) {
	body, valid := normalizeDocumentBody(personFixtureBody(personMentionFixture))
	if !valid {
		t.Fatal("atom rejected")
	}
	markdown, err := exportDocumentMarkdown(body)
	if err != nil || !strings.Contains(markdown, "phara-node") {
		t.Fatalf("structured markdown %q %v", markdown, err)
	}
	imported, err := parseDocumentMarkdown([]byte(markdown))
	if err != nil || !sameMarkdownBody(imported, body) {
		t.Fatalf("markdown lost atom %s %v", imported, err)
	}
	plain, err := parseDocumentMarkdown([]byte("@roman.b"))
	if err != nil {
		t.Fatal(err)
	}
	refs, err := referencesInDocument(plain)
	if err != nil || len(refs.PersonMentions) != 0 {
		t.Fatalf("plain text linked %+v %v", refs, err)
	}
	seed, err := collaboration.SeedDocument("Mention", body)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := collaboration.Open(seed)
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Destroy()
	projected, err := collaboration.Body(doc)
	if err != nil {
		t.Fatal(err)
	}
	normalized, valid := normalizeDocumentBody(projected)
	if !valid || !sameMarkdownBody(normalized, body) {
		t.Fatalf("Yjs lost atom %s", projected)
	}
}

func TestContentNotificationCursor(t *testing.T) {
	note := contentNotification{Source: "document", ID: 42, CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 123456000, time.UTC)}
	when, source, id, ok := parseContentCursor(contentNotificationCursor(note))
	if !ok || when == nil || !when.Equal(note.CreatedAt) || source != note.Source || id != note.ID {
		t.Fatalf("cursor lost fields %v %s %d", when, source, id)
	}
	for _, bad := range []string{"?", "abc", strings.Repeat("a", 129)} {
		if _, _, _, valid := parseContentCursor(bad); valid {
			t.Errorf("accepted invalid cursor %q", bad)
		}
	}
}
