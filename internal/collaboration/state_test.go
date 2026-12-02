package collaboration

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/antst/go-yjs/crdt"
)

func TestSeedAndReplayPreserveInitialDocument(t *testing.T) {
	seed, err := Seed("Совместный документ")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := Open(seed)
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Destroy()
	if got := doc.GetMap(Metadata).Get("title"); got != "Совместный документ" {
		t.Fatalf("title = %v", got)
	}
	body, err := Body(doc)
	if err != nil || string(body) != `{"type":"doc","content":[{"type":"paragraph"}]}` {
		t.Fatalf("body = %s; err = %v", body, err)
	}
	if err := Apply(doc, seed); err != nil {
		t.Fatal(err)
	}
	again, err := crdt.EncodeStateAsUpdate(doc, nil)
	if err != nil || !bytes.Equal(seed, again) {
		t.Fatalf("repeated delivery changed state; err = %v", err)
	}
}

func TestSeedStructuredDocumentPreservesContent(t *testing.T) {
	content := json.RawMessage(`{"type":"doc","content":[
		{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"Регламент 📝"}]},
		{"type":"paragraph","content":[{"type":"text","text":"Важно","marks":[{"type":"bold"}]},
		{"type":"text","text":" · "},{"type":"text","text":"Пример","marks":[{"type":"link","attrs":{"href":"/?space=1&document=2"}}]}]},
		{"type":"taskList","content":[{"type":"taskItem","attrs":{"checked":true},"content":[
			{"type":"paragraph","content":[{"type":"text","text":"Проверить"}]}]}]},
		{"type":"table","content":[{"type":"tableRow","content":[{"type":"tableCell","attrs":{"colspan":1,"rowspan":1,"colwidth":[120]},
			"content":[{"type":"paragraph"}]}]}]}
	]}`)
	seed, err := SeedDocument("Регламент", content)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := Open(seed)
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Destroy()
	body, err := Body(doc)
	if err != nil {
		t.Fatal(err)
	}
	var expected, actual any
	if err := json.Unmarshal(content, &expected); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(body, &actual); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(actual, expected) {
		t.Fatalf("structured body changed: %s", body)
	}
}

func TestEditPreservesOfflineInsertionInSharedParagraph(t *testing.T) {
	before := json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Начало 😀 старое. Конец."}]}]}`)
	next := json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Начало 😀 новое. Конец."}]}]}`)
	seed, err := SeedDocument("Документ", before)
	if err != nil {
		t.Fatal(err)
	}
	author, err := Open(seed)
	if err != nil {
		t.Fatal(err)
	}
	defer author.Destroy()
	shared, err := Open(seed)
	if err != nil {
		t.Fatal(err)
	}
	defer shared.Destroy()
	paragraph := author.GetXMLFragment(Fragment).ToArray()[0].(*crdt.YXmlElement)
	run := paragraph.ToArray()[0].(*crdt.YXmlText)
	run.Insert(run.GetLength(), " Офлайн.", crdt.Object{})
	offline, err := crdt.EncodeStateAsUpdate(author, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := EditBody(shared, next); err != nil {
		t.Fatal(err)
	}
	if err := Apply(shared, offline); err != nil {
		t.Fatal(err)
	}
	body, err := Body(shared)
	if err != nil || !bytes.Contains(body, []byte("Начало 😀 новое. Конец. Офлайн.")) {
		t.Fatalf("edit and offline insertion did not merge: %s, %v", body, err)
	}
}
