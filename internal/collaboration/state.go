package collaboration

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/antst/go-yjs/crdt"
)

const Fragment = "default"
const Metadata = "phara"

type node struct {
	Type    string         `json:"type"`
	Attrs   map[string]any `json:"attrs,omitempty"`
	Content []node         `json:"content,omitempty"`
	Text    string         `json:"text,omitempty"`
	Marks   []mark         `json:"marks,omitempty"`
}

type mark struct {
	Type  string      `json:"type"`
	Attrs crdt.Object `json:"attrs,omitzero"`
}

func Open(update []byte) (*crdt.Doc, error) {
	doc := crdt.NewDoc("phara")
	doc.GetXMLFragment(Fragment)
	doc.GetMap(Metadata)
	if err := Apply(doc, update); err != nil {
		doc.Destroy()
		return nil, err
	}
	return doc, nil
}

// Apply rejects malformed updates even if the codec panics instead of returning an error.
func Apply(doc *crdt.Doc, update []byte) (err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("invalid Yjs update")
		}
	}()
	return crdt.ApplyUpdate(doc, update, nil)
}

func Seed(title string) ([]byte, error) {
	return SeedDocument(title, json.RawMessage(`{"type":"doc","content":[{"type":"paragraph"}]}`))
}

func SeedDocument(title string, body json.RawMessage) ([]byte, error) {
	var root node
	if err := json.Unmarshal(body, &root); err != nil {
		return nil, err
	}
	doc := crdt.NewDoc("phara")
	defer doc.Destroy()
	fragment, metadata := doc.GetXMLFragment(Fragment), doc.GetMap(Metadata)
	doc.Transact(func(*crdt.Transaction) {
		seedChildren(fragment, root.Content)
		metadata.Set("title", title)
	}, nil)
	return crdt.EncodeStateAsUpdate(doc, nil)
}

func seedChildren(parent interface{ Insert(int, crdt.ArrayAny) }, children []node) {
	insertChildren(parent, 0, children)
}

func insertChildren(parent interface{ Insert(int, crdt.ArrayAny) }, index int, children []node) {
	for i := 0; i < len(children); index++ {
		child := children[i]
		if child.Type != "text" {
			element := crdt.NewYXmlElement(child.Type)
			// Attach the element before writing its children so they enter the checkpoint.
			parent.Insert(index, crdt.ArrayAny{element})
			for key, value := range child.Attrs {
				if value != nil {
					element.SetAttribute(key, value)
				}
			}
			seedChildren(element, child.Content)
			i++
			continue
		}
		var runs []crdt.EventOperator
		for ; i < len(children) && children[i].Type == "text"; i++ {
			var marks crdt.Object
			for _, mark := range children[i].Marks {
				marks.Set(mark.Type, mark.Attrs)
			}
			runs = append(runs, crdt.NewTextDeltaOp(children[i].Text, marks))
		}
		run := crdt.NewYXmlText()
		parent.Insert(index, crdt.ArrayAny{run})
		run.ApplyDelta(runs, false)
	}
}

func Body(doc *crdt.Doc) (json.RawMessage, error) {
	children, err := projectChildren(doc.GetXMLFragment(Fragment).ToArray(), 0)
	if err != nil {
		return nil, err
	}
	return json.Marshal(node{Type: "doc", Content: children})
}

func projectChildren(children crdt.ArrayAny, depth int) ([]node, error) {
	if depth > 32 {
		return nil, errors.New("document is too deeply nested")
	}
	var nodes []node
	for _, child := range children {
		switch child := child.(type) {
		case *crdt.YXmlElement:
			content, err := projectChildren(child.ToArray(), depth+1)
			if err != nil {
				return nil, err
			}
			nodes = append(nodes, node{Type: child.NodeName, Attrs: child.GetAttributes().ToMap(), Content: content})
		case *crdt.YXmlText:
			for _, segment := range child.ToDelta(nil, nil, nil) {
				if segment.GetKind() != crdt.EventOperatorInsertText {
					return nil, errors.New("unexpected embedded value in Yjs text")
				}
				text := node{Type: "text", Text: segment.InsertText}
				for _, key := range segment.Attributes.Keys() {
					value, _ := segment.Attributes.Get(key)
					attrs, ok := value.(crdt.Object)
					if !ok {
						return nil, fmt.Errorf("expected object attributes for mark %q", key)
					}
					name := key
					if suffix := strings.LastIndex(key, "--"); suffix > 0 && len(key)-suffix == 10 {
						name = key[:suffix]
					}
					if attrs.Len() == 0 {
						attrs = crdt.Object{}
					}
					text.Marks = append(text.Marks, mark{Type: name, Attrs: attrs})
				}
				nodes = append(nodes, text)
			}
		default:
			return nil, fmt.Errorf("unexpected Yjs child type %T", child)
		}
	}
	return nodes, nil
}
