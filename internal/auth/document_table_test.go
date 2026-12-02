package auth

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDocumentTablesAndChecklists(t *testing.T) {
	const document = `{"type":"doc","content":[
		{"type":"table","content":[
			{"type":"tableRow","content":[
				{"type":"tableHeader","attrs":{"rowspan":2,"colspan":1,"colwidth":[96],"align":"center"},"content":[{"type":"paragraph"}]},
				{"type":"tableHeader","content":[{"type":"paragraph"}]}
			]},
			{"type":"tableRow","content":[{"type":"tableCell","content":[{"type":"paragraph"}]}]}
		]},
		{"type":"taskList","content":[
			{"type":"taskItem","attrs":{"checked":true},"content":[
				{"type":"paragraph","content":[{"type":"text","text":"Release"}]},
				{"type":"taskList","content":[{"type":"taskItem","attrs":{"checked":false},"content":[{"type":"paragraph"}]}]}
			]}
		]}
	]}`
	canonical, ok := normalizeDocumentBody(json.RawMessage(document))
	if !ok {
		t.Fatal("table with a row span and nested checklist was rejected")
	}
	for _, attribute := range []string{`"rowspan":2`, `"colwidth":[96]`, `"align":"center"`, `"checked":true`, `"checked":false`} {
		if !strings.Contains(string(canonical), attribute) {
			t.Fatalf("document lost %s", attribute)
		}
	}
	for _, test := range []struct {
		name, from, to string
	}{
		{"missing cell", `"rowspan":2`, `"rowspan":1`},
		{"row span exceeds height", `"rowspan":2`, `"rowspan":3`},
		{"cell widths do not match span", `"colwidth":[96]`, `"colwidth":[96,64]`},
		{"wrong node in a row", `"type":"tableCell"`, `"type":"paragraph"`},
		{"nonboolean check state", `"checked":true`, `"checked":"true"`},
		{"wrong node in a checklist", `"type":"taskItem"`, `"type":"listItem"`},
	} {
		t.Run(test.name, func(t *testing.T) {
			body := strings.Replace(document, test.from, test.to, 1)
			if _, valid := normalizeDocumentBody(json.RawMessage(body)); valid {
				t.Fatal("accepted an invalid table or checklist")
			}
		})
	}
}
