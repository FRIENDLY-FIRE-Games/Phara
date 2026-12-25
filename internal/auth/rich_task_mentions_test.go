package auth

import (
	"encoding/json"
	"strings"
	"testing"

	"phara/internal/collaboration"
)

const richTaskMentionFixture = `{"type":"taskMention","attrs":{"taskId":42,"spaceId":7,"keySnapshot":"PHARA-17","serverScope":"63b60d51-7692-4c48-9cc2-44bc578b271a"}}`

func TestRichTaskMentionSchemaAndRoundTrip(t *testing.T) {
	body, valid := normalizeDocumentBody(personFixtureBody(richTaskMentionFixture))
	if !valid {
		t.Fatal("atom rejected")
	}
	refs, err := referencesInDocument(body)
	if err != nil || len(refs.TaskMentions) != 1 || refs.TaskMentions[0].TaskID != 42 || refs.TaskMentions[0].SpaceID != 7 || len(refs.PersonMentions) != 0 || len(refs.Mentions) != 0 {
		t.Fatalf("invalid refs %+v %v", refs, err)
	}
	for _, bad := range []string{
		strings.Replace(richTaskMentionFixture, `42`, `0`, 1), strings.Replace(richTaskMentionFixture, `42`, `9007199254740992`, 1), strings.Replace(richTaskMentionFixture, `42`, `"42"`, 1),
		strings.Replace(richTaskMentionFixture, `"spaceId":7`, `"spaceId":0`, 1), strings.Replace(richTaskMentionFixture, `PHARA-17`, `phara-17`, 1), strings.Replace(richTaskMentionFixture, `PHARA-17`, `<script>`, 1),
		strings.Replace(richTaskMentionFixture, `63b60d51-7692-4c48-9cc2-44bc578b271a`, `foreign`, 1), strings.Replace(richTaskMentionFixture, `"taskId":42`, `"taskId":42,"title":"secret title"`, 1),
		strings.Replace(richTaskMentionFixture, `"attrs":{`, `"marks":[{"type":"bold"}],"attrs":{`, 1), strings.Replace(richTaskMentionFixture, `"attrs":{`, `"content":[{"type":"text","text":"X"}],"attrs":{`, 1),
	} {
		if _, valid := normalizeDocumentBody(personFixtureBody(bad)); valid {
			t.Errorf("accepted %s", bad)
		}
	}
	if _, valid := normalizeDocumentBody(json.RawMessage(`{"type":"doc","content":[{"type":"codeBlock","content":[` + richTaskMentionFixture + `]}]}`)); valid {
		t.Fatal("atom in code block accepted")
	}
	md, err := exportDocumentMarkdown(body)
	if err != nil || !strings.Contains(md, "phara-node") {
		t.Fatalf("lossless markdown %q %v", md, err)
	}
	imported, err := parseDocumentMarkdown([]byte(md))
	if err != nil || !sameMarkdownBody(imported, body) {
		t.Fatalf("lost atom in markdown %s %v", imported, err)
	}
	plain, err := parseDocumentMarkdown([]byte("#PHARA-17"))
	if err != nil {
		t.Fatal(err)
	}
	plainRefs, err := referencesInDocument(plain)
	if err != nil || len(plainRefs.TaskMentions) != 0 {
		t.Fatal("plain text unexpectedly linked")
	}
	seed, err := collaboration.SeedDocument("Task link", body)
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
		t.Fatalf("Yjs lost task atom %s", normalized)
	}
}
