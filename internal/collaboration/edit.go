package collaboration

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"

	"github.com/antst/go-yjs/crdt"
)

type xmlParent interface {
	Insert(int, crdt.ArrayAny)
	Delete(int, int)
	ToArray() crdt.ArrayAny
}

// EditBody keeps existing XML nodes and text outside a changed range connected to live editors.
func EditBody(doc *crdt.Doc, body json.RawMessage) (err error) {
	var root node
	if err := json.Unmarshal(body, &root); err != nil {
		return err
	}
	defer func() {
		if recover() != nil {
			err = errors.New("could not update the shared document tree")
		}
	}()
	fragment := doc.GetXMLFragment(Fragment)
	doc.Transact(func(*crdt.Transaction) { editChildren(fragment, root.Content) }, nil)
	return nil
}

func editChildren(parent xmlParent, next []node) {
	old := parent.ToArray()
	var groups [][]node
	for start := 0; start < len(next); {
		end := start + 1
		if next[start].Type == "text" {
			for end < len(next) && next[end].Type == "text" {
				end++
			}
		}
		groups = append(groups, next[start:end])
		start = end
	}
	equal := func(left, right int) bool {
		projected, err := projectChildren(crdt.ArrayAny{old[left]}, 0)
		return err == nil && sameJSON(projected, groups[right])
	}
	prefix := 0
	for prefix < len(old) && prefix < len(groups) && equal(prefix, prefix) {
		prefix++
	}
	oldEnd, nextEnd := len(old), len(groups)
	for oldEnd > prefix && nextEnd > prefix && equal(oldEnd-1, nextEnd-1) {
		oldEnd--
		nextEnd--
	}
	if oldEnd != nextEnd {
		parent.Delete(prefix, oldEnd-prefix)
		insertChildren(parent, prefix, flattenGroups(groups[prefix:nextEnd]))
		return
	}
	for i := prefix; i < oldEnd; i++ {
		if equal(i, i) {
			continue
		}
		child := groups[i][0]
		switch value := old[i].(type) {
		case *crdt.YXmlElement:
			if child.Type == value.NodeName {
				editElement(value, child)
				continue
			}
		case *crdt.YXmlText:
			if child.Type == "text" {
				previous, _ := projectChildren(crdt.ArrayAny{value}, 0)
				editText(value, previous, groups[i])
				continue
			}
		}
		parent.Delete(i, 1)
		insertChildren(parent, i, groups[i])
	}
}

func flattenGroups(groups [][]node) []node {
	var result []node
	for _, group := range groups {
		result = append(result, group...)
	}
	return result
}

func editElement(element *crdt.YXmlElement, next node) {
	current := element.GetAttributes().ToMap()
	for key := range current {
		if next.Attrs[key] == nil {
			element.RemoveAttribute(key)
		}
	}
	for key, value := range next.Attrs {
		if value != nil && !sameJSON(current[key], value) {
			element.SetAttribute(key, value)
		}
	}
	editChildren(element, next.Content)
}

type styledRune struct {
	char rune
	key  string
}

func textStyles(nodes []node) ([]styledRune, map[string]crdt.Object) {
	var result []styledRune
	styles := make(map[string]crdt.Object)
	for _, text := range nodes {
		var attrs crdt.Object
		for _, mark := range text.Marks {
			attrs.Set(mark.Type, mark.Attrs)
		}
		encoded, _ := json.Marshal(attrs)
		key := string(encoded)
		styles[key] = attrs
		for _, char := range text.Text {
			result = append(result, styledRune{char, key})
		}
	}
	return result, styles
}

func editText(text *crdt.YXmlText, previous, next []node) {
	old, _ := textStyles(previous)
	updated, styles := textStyles(next)
	start, position := 0, 0
	for start < len(old) && start < len(updated) && old[start] == updated[start] {
		position += utf16Width(old[start].char)
		start++
	}
	oldEnd, newEnd := len(old), len(updated)
	for oldEnd > start && newEnd > start && old[oldEnd-1] == updated[newEnd-1] {
		oldEnd--
		newEnd--
	}
	deleted := 0
	for _, entry := range old[start:oldEnd] {
		deleted += utf16Width(entry.char)
	}
	if deleted > 0 {
		text.Delete(position, deleted)
	}
	for index := start; index < newEnd; {
		key := updated[index].key
		var value strings.Builder
		width := 0
		for index < newEnd && updated[index].key == key {
			char := updated[index].char
			value.WriteRune(char)
			width += utf16Width(char)
			index++
		}
		text.Insert(position, value.String(), styles[key])
		position += width
	}
}

func utf16Width(char rune) int {
	if char > 0xffff {
		return 2
	}
	return 1
}

func sameJSON(a, b any) bool {
	left, _ := json.Marshal(a)
	right, _ := json.Marshal(b)
	return bytes.Equal(left, right)
}
