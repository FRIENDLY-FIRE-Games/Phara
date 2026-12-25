package auth

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"unicode/utf8"
)

var documentColorPattern = regexp.MustCompile(`^#[0-9a-f]{6}$`)

const emptyDocument = `{"type":"doc","content":[{"type":"paragraph"}]}`

type documentNode struct {
	Type    string         `json:"type"`
	Text    string         `json:"text,omitempty"`
	Content []documentNode `json:"content,omitempty"`
	Attrs   map[string]any `json:"attrs,omitempty"`
	Marks   []documentMark `json:"marks,omitempty"`
}

type documentMark struct {
	Type  string         `json:"type"`
	Attrs map[string]any `json:"attrs,omitempty"`
}

func normalizeDocumentBody(raw json.RawMessage) (json.RawMessage, bool) {
	if !utf8.Valid(raw) {
		return nil, false
	}
	var document documentNode
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	decoder.UseNumber()
	if decoder.Decode(&document) != nil || document.Type != "doc" || !validDocumentNode(document, 0) {
		return nil, false
	}
	canonical, err := json.Marshal(document)
	return canonical, err == nil
}

func validDocumentNode(node documentNode, depth int) bool {
	if depth > 32 || strings.ContainsRune(node.Text, 0) ||
		(node.Type != "text" && node.Text != "") ||
		(node.Type != "text" && node.Type != "hardBreak" && len(node.Marks) != 0) {
		return false
	}
	if !validNodeAttributes(node) {
		return false
	}
	switch node.Type {
	case "text", "hardBreak":
		if (node.Type == "text" && node.Text == "") || len(node.Content) > 0 {
			return false
		}
		seen := make(map[string]bool, len(node.Marks))
		for i, mark := range node.Marks {
			if seen[mark.Type] {
				return false
			}
			seen[mark.Type] = true
			switch mark.Type {
			case "bold", "code", "italic", "strike", "underline":
				if len(mark.Attrs) != 0 || (mark.Type == "code" && len(node.Marks) > 1) {
					return false
				}
			case "textStyle", "highlight":
				color, _ := mark.Attrs["color"].(string)
				if len(mark.Attrs) != 1 || !documentColorPattern.MatchString(color) {
					return false
				}
			case "link":
				href, _ := mark.Attrs["href"].(string)
				_, internal := parseDocumentLink(href)
				if !internal && !validSpaceLinkURL(href) {
					return false
				}
				attrs := map[string]any{"href": href}
				if preview := mark.Attrs["preview"]; preview != nil && preview != "" {
					kind, ok := preview.(string)
					if internal || !ok || !validDocumentPreview(kind) {
						return false
					}
					attrs["preview"] = kind
				}
				node.Marks[i].Attrs = attrs
			default:
				return false
			}
		}
	case "horizontalRule", "image", "userMention", "taskMention":
		return len(node.Content) == 0
	case "doc", "blockquote", "bulletList", "orderedList", "listItem",
		"table", "tableCell", "tableHeader", "taskList", "taskItem":
		if len(node.Content) == 0 {
			return false
		}
	case "paragraph", "heading", "codeBlock", "tableRow":
	default:
		return false
	}
	for i, child := range node.Content {
		var allowed bool
		switch node.Type {
		case "paragraph", "heading":
			allowed = child.Type == "text" || child.Type == "hardBreak" || child.Type == "userMention" || child.Type == "taskMention"
		case "codeBlock":
			allowed = child.Type == "text" && len(child.Marks) == 0
		case "bulletList", "orderedList":
			allowed = child.Type == "listItem"
		case "taskList":
			allowed = child.Type == "taskItem"
		case "table":
			allowed = child.Type == "tableRow"
		case "tableRow":
			allowed = child.Type == "tableCell" || child.Type == "tableHeader"
		case "doc", "blockquote", "listItem", "tableCell", "tableHeader", "taskItem":
			if (node.Type == "listItem" || node.Type == "taskItem") && i == 0 {
				allowed = child.Type == "paragraph"
			} else {
				switch child.Type {
				case "paragraph", "heading", "codeBlock", "blockquote", "bulletList", "orderedList",
					"horizontalRule", "image", "table", "taskList":
					allowed = true
				}
			}
		}
		if !allowed || !validDocumentNode(child, depth+1) {
			return false
		}
	}
	return node.Type != "table" || validTableGrid(node)
}

// Preview marks are inert presentation metadata, never a request to retrieve a URL.
func validDocumentPreview(kind string) bool {
	return kind == "page" || kind == "video" || kind == "image"
}

func validNodeAttributes(node documentNode) bool {
	if node.Type == "taskMention" {
		_, ok := taskMentionFromAttrs(node.Attrs)
		return ok
	}
	if node.Type == "userMention" {
		return validPersonMentionAttrs(node.Attrs)
	}
	if node.Type == "tableCell" || node.Type == "tableHeader" {
		return validTableCellAttributes(node)
	}
	if node.Type == "image" {
		src, _ := node.Attrs["src"].(string)
		if _, valid := parseImagePath(src); !valid {
			return false
		}
	}
	for key, value := range node.Attrs {
		switch {
		case (node.Type == "paragraph" || node.Type == "heading") && key == "textAlign":
			if value == nil {
				continue
			}
			if alignment, ok := value.(string); !ok || (alignment != "left" && alignment != "center" && alignment != "right" && alignment != "justify") {
				return false
			}
		case node.Type == "heading" && key == "level":
			if !validAttributeInteger(value, 1, 6) {
				return false
			}
		case node.Type == "orderedList" && key == "start":
			if !validAttributeInteger(value, -1_000_000, 1_000_000) {
				return false
			}
		case (node.Type == "codeBlock" && key == "language") || (node.Type == "orderedList" && key == "type"):
			if value == nil {
				continue
			}
			text, ok := value.(string)
			if !ok || len(text) > 64 || strings.ContainsRune(text, 0) {
				return false
			}
		case node.Type == "image" && key == "src":
		case node.Type == "image" && (key == "alt" || key == "title"):
			if value == nil {
				continue
			}
			text, ok := value.(string)
			if !ok || len(text) > 500 || strings.ContainsRune(text, 0) {
				return false
			}
		case node.Type == "image" && (key == "width" || key == "height"):
			if value != nil && !validAttributeInteger(value, 1, 8192) {
				return false
			}
		case node.Type == "taskItem" && key == "checked":
			if _, ok := value.(bool); !ok {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func validAttributeInteger(value any, minimum, maximum int64) bool {
	number, ok := value.(json.Number)
	if !ok {
		return false
	}
	integer, err := number.Int64()
	return err == nil && integer >= minimum && integer <= maximum
}
