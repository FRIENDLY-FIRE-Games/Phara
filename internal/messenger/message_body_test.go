package messenger

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"phara/internal/platform"
)

func TestMessageBodyProjectionAndStableMention(t *testing.T) {
	scope := platform.RandomID()
	body := json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Привет ","marks":[{"type":"bold"}]},{"type":"userMention","attrs":{"accountId":42,"handleSnapshot":"old","serverScope":"` + scope + `"}},{"type":"text","text":" :emoji:ABCDEFGHIJKLMNOPQRSTUV:"}]},{"type":"codeBlock","attrs":{"language":null},"content":[{"type":"text","text":":emoji:ZZZZZZZZZZZZZZZZZZZZZZ:"}]}]}`)
	normalized, err := NormalizeMessageBody(body, scope)
	if err != nil {
		t.Fatal(err)
	}
	if normalized.PlainText != "Привет @old :emoji:ABCDEFGHIJKLMNOPQRSTUV:\n:emoji:ZZZZZZZZZZZZZZZZZZZZZZ:" || len(normalized.Mentions) != 1 || len(normalized.EmojiIDs) != 1 || normalized.EmojiIDs[0] != "ABCDEFGHIJKLMNOPQRSTUV" {
		t.Fatalf("bad projection: %+v", normalized)
	}
	hash := normalized.RequestHash()
	bound, err := normalized.BindHandles(map[int64]string{42: "renamed"})
	if err != nil || !strings.Contains(bound.PlainText, "@renamed") || !bytes.Contains(bound.JSON, []byte(`"accountId":42`)) {
		t.Fatal("stable ID rebinding failed", err)
	}
	if normalized.RequestHash() != hash || strings.Contains(normalized.PlainText, "renamed") {
		t.Fatal("binding mutated idempotency request")
	}
	if _, err = normalized.BindHandles(map[int64]string{}); err == nil {
		t.Fatal("unresolved mention accepted")
	}
	if _, err = NormalizeMessageBody(body, platform.RandomID()); err == nil {
		t.Fatal("foreign scope mention accepted")
	}
}
func TestMessageBodyWhitelist(t *testing.T) {
	scope := platform.RandomID()
	wrap := func(content string) json.RawMessage {
		return json.RawMessage(`{"type":"doc","content":[` + content + `]}`)
	}
	cases := []struct {
		name string
		body json.RawMessage
	}{
		{"empty", wrap(`{"type":"paragraph"}`)},
		{"image", wrap(`{"type":"image","attrs":{"src":"https://evil.invalid/tracker"}}`)},
		{"table", wrap(`{"type":"table","content":[]}`)},
		{"task ref", wrap(`{"type":"paragraph","content":[{"type":"taskMention","attrs":{"taskId":1}}]}`)},
		{"javascript", wrap(`{"type":"paragraph","content":[{"type":"text","text":"x","marks":[{"type":"link","attrs":{"href":"javascript:alert(1)"}}]}]}`)},
		{"link preview", wrap(`{"type":"paragraph","content":[{"type":"text","text":"x","marks":[{"type":"link","attrs":{"href":"https://example.invalid","preview":"image"}}]}]}`)},
		{"userinfo link", wrap(`{"type":"paragraph","content":[{"type":"text","text":"x","marks":[{"type":"link","attrs":{"href":"https://fake@example.invalid"}}]}]}`)},
		{"html attr", wrap(`{"type":"paragraph","attrs":{"onclick":"evil()"},"content":[{"type":"text","text":"x"}]}`)},
		{"bad mark", wrap(`{"type":"paragraph","content":[{"type":"text","text":"x","marks":[{"type":"textStyle","attrs":{"color":"red"}}]}]}`)},
		{"duplicate", wrap(`{"type":"paragraph","type":"codeBlock","content":[{"type":"text","text":"x"}]}`)},
		{"too many runes", wrap(`{"type":"paragraph","content":[{"type":"text","text":"` + strings.Repeat("x", MaxMessageRunes+1) + `"}]}`)},
		{"unsafe controls", wrap(`{"type":"paragraph","content":[{"type":"text","text":"x\u0000"}]}`)},
		{"mention in code", wrap(`{"type":"codeBlock","content":[{"type":"userMention","attrs":{"accountId":42,"handleSnapshot":"old","serverScope":"` + scope + `"}}]}`)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := NormalizeMessageBody(c.body, scope); err == nil {
				t.Fatal("unsafe or empty body accepted")
			}
		})
	}
	valid := wrap(`{"type":"paragraph","content":[{"type":"text","text":"Сайт","marks":[{"type":"link","attrs":{"href":"https://example.invalid/path?query=1","target":null,"rel":null,"class":null,"title":null}}]},{"type":"hardBreak"},{"type":"text","text":"literal <script> text"}]}`)
	result, err := NormalizeMessageBody(valid, scope)
	if err != nil || result.PlainText != "Сайт\nliteral <script> text" || bytes.Contains(result.JSON, []byte("target")) {
		t.Fatal("safe inert link/text rejected", err)
	}
}
