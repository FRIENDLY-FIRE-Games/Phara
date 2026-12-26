package auth

import (
	"bytes"
	"encoding/json"
	"errors"
	"html"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	xast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

const (
	maxMarkdownBytes = 2 << 20
	structuredFence  = "phara-node"
)

var (
	errDocumentMarkdown = errors.New("markdown cannot be represented as a Phara document")
	documentMarkdown    = goldmark.New(goldmark.WithExtensions(extension.Table, extension.TaskList, extension.Strikethrough, &documentHighlightExtension{}))
)

func parseDocumentMarkdown(body []byte) (json.RawMessage, error) {
	if len(body) > maxMarkdownBytes || !utf8.Valid(body) || bytes.IndexByte(body, 0) >= 0 {
		return nil, errDocumentMarkdown
	}
	source := bytes.ReplaceAll(body, []byte("\r\n"), []byte("\n"))
	root := documentMarkdown.Parser().Parse(text.NewReader(source))
	nodes, err := markdownBlocks(root, source, 0)
	if err != nil {
		return nil, err
	}
	if len(nodes) == 0 {
		nodes = []documentNode{{Type: "paragraph"}}
	}
	document := documentNode{Type: "doc", Content: nodes}
	if len(nodes) == 1 && nodes[0].Type == "doc" {
		document = nodes[0]
	}
	raw, err := json.Marshal(document)
	if err != nil || len(raw) > 1<<20 {
		return nil, errDocumentMarkdown
	}
	canonical, valid := normalizeDocumentBody(raw)
	if !valid {
		return nil, errDocumentMarkdown
	}
	return canonical, nil
}

func markdownBlocks(parent ast.Node, source []byte, depth int) ([]documentNode, error) {
	if depth > 32 {
		return nil, errDocumentMarkdown
	}
	var result []documentNode
	for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
		node, err := markdownBlock(child, source, depth)
		if err != nil {
			return nil, err
		}
		result = append(result, node)
	}
	return result, nil
}

func markdownBlock(block ast.Node, source []byte, depth int) (documentNode, error) {
	var node documentNode
	var err error
	switch value := block.(type) {
	case *ast.Paragraph, *ast.TextBlock:
		if image, ok := block.FirstChild().(*ast.Image); ok && image.NextSibling() == nil {
			return markdownImage(image, source)
		}
		node.Type = "paragraph"
		node.Content, err = markdownInline(block, source, nil, depth+1)
	case *ast.Heading:
		node.Type, node.Attrs = "heading", map[string]any{"level": json.Number(strconv.Itoa(value.Level))}
		node.Content, err = markdownInline(block, source, nil, depth+1)
	case *ast.Blockquote:
		node.Type = "blockquote"
		node.Content, err = markdownBlocks(block, source, depth+1)
	case *ast.ThematicBreak:
		node.Type = "horizontalRule"
	case *ast.CodeBlock, *ast.FencedCodeBlock:
		node.Type = "codeBlock"
		raw := markdownLines(block, source)
		if fenced, ok := block.(*ast.FencedCodeBlock); ok {
			language := string(fenced.Language(source))
			if language == structuredFence {
				decoder := json.NewDecoder(strings.NewReader(raw))
				decoder.UseNumber()
				decoder.DisallowUnknownFields()
				if !json.Valid([]byte(raw)) || decoder.Decode(&node) != nil {
					return node, errDocumentMarkdown
				}
				return node, nil
			}
			if language != "" {
				node.Attrs = map[string]any{"language": language}
			}
		}
		if raw != "" {
			node.Content = []documentNode{{Type: "text", Text: raw}}
		}
	case *ast.List:
		return markdownList(value, source, depth)
	case *xast.Table:
		node.Type = "table"
		node.Content, err = markdownBlocks(block, source, depth+1)
	case *xast.TableHeader, *xast.TableRow:
		node.Type = "tableRow"
		node.Content, err = markdownBlocks(block, source, depth+1)
	case *xast.TableCell:
		node.Type = "tableCell"
		if _, header := block.Parent().(*xast.TableHeader); header {
			node.Type = "tableHeader"
		}
		if align := value.Alignment.String(); align != "" && align != "none" {
			node.Attrs = map[string]any{"align": align}
		}
		inline, err := markdownInline(block, source, nil, depth+1)
		node.Content = []documentNode{{Type: "paragraph", Content: inline}}
		return node, err
	default:
		return node, errDocumentMarkdown
	}
	return node, err
}

func markdownLines(node ast.Node, source []byte) string {
	var result strings.Builder
	lines := node.Lines()
	for i := 0; i < lines.Len(); i++ {
		segment := lines.At(i)
		result.Write(segment.Value(source))
	}
	return strings.TrimSuffix(result.String(), "\n")
}

func markdownList(list *ast.List, source []byte, depth int) (documentNode, error) {
	node := documentNode{Type: "bulletList"}
	if list.IsOrdered() {
		node.Type = "orderedList"
		if list.Start != 1 {
			node.Attrs = map[string]any{"start": json.Number(strconv.Itoa(list.Start))}
		}
	}
	itemType := ""
	for item := list.FirstChild(); item != nil; item = item.NextSibling() {
		entry := documentNode{Type: "listItem"}
		if first := item.FirstChild(); first != nil {
			if check, ok := first.FirstChild().(*xast.TaskCheckBox); ok {
				if list.IsOrdered() {
					return node, errDocumentMarkdown
				}
				entry.Type = "taskItem"
				entry.Attrs = map[string]any{"checked": check.IsChecked}
				node.Type = "taskList"
			}
		}
		if itemType != "" && itemType != entry.Type {
			return node, errDocumentMarkdown
		}
		itemType = entry.Type
		content, err := markdownBlocks(item, source, depth+2)
		if err != nil {
			return node, err
		}
		if len(content) == 0 || content[0].Type != "paragraph" {
			content = append([]documentNode{{Type: "paragraph"}}, content...)
		}
		entry.Content = content
		node.Content = append(node.Content, entry)
	}
	return node, nil
}

func markdownImage(image *ast.Image, source []byte) (documentNode, error) {
	dst := markdownPlain(string(image.Destination))
	attrs := map[string]any{"src": dst}
	parts, err := markdownInline(image, source, nil, 1)
	if err != nil {
		return documentNode{}, err
	}
	var alt strings.Builder
	for _, part := range parts {
		alt.WriteString(part.Text)
	}
	if alt.Len() > 0 {
		attrs["alt"] = alt.String()
	}
	if len(image.Title) > 0 {
		attrs["title"] = markdownPlain(string(image.Title))
	}
	return documentNode{Type: "image", Attrs: attrs}, nil
}

func markdownInline(parent ast.Node, source []byte, marks []documentMark, depth int) ([]documentNode, error) {
	if depth > 32 {
		return nil, errDocumentMarkdown
	}
	var result []documentNode
	appendText := func(value string, style []documentMark) {
		if value != "" {
			result = append(result, documentNode{Type: "text", Text: value, Marks: style})
		}
	}
	for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
		style := documentMark{}
		switch value := child.(type) {
		case *ast.Text:
			content := string(value.Value(source))
			if !value.IsRaw() {
				content = markdownPlain(content)
			}
			appendText(content, marks)
			if value.HardLineBreak() {
				result = append(result, documentNode{Type: "hardBreak", Marks: marks})
			} else if value.SoftLineBreak() {
				appendText(" ", marks)
			}
			continue
		case *ast.String:
			appendText(markdownPlain(string(value.Value)), marks)
			continue
		case *ast.CodeSpan:
			var code strings.Builder
			for part := child.FirstChild(); part != nil; part = part.NextSibling() {
				code.WriteString(strings.ReplaceAll(string(part.(*ast.Text).Value(source)), "\n", " "))
			}
			if len(marks) > 0 {
				return nil, errDocumentMarkdown
			}
			appendText(code.String(), []documentMark{{Type: "code"}})
			continue
		case *ast.Emphasis:
			style.Type = "italic"
			if value.Level == 2 {
				style.Type = "bold"
			}
		case *xast.Strikethrough:
			style.Type = "strike"
		case *markdownHighlightNode:
			style = documentMark{Type: "highlight", Attrs: map[string]any{"color": defaultDocumentHighlight}}
		case *ast.Link:
			attrs := map[string]any{"href": markdownPlain(string(value.Destination))}
			if len(value.Title) != 0 {
				kind, ok := strings.CutPrefix(markdownPlain(string(value.Title)), "phara-preview:")
				if !ok || !validDocumentPreview(kind) {
					return nil, errDocumentMarkdown
				}
				attrs["preview"] = kind
			}
			style = documentMark{Type: "link", Attrs: attrs}
		case *xast.TaskCheckBox:
			if child != parent.FirstChild() || parent.Parent() == nil || parent.Parent().Kind() != ast.KindListItem {
				return nil, errDocumentMarkdown
			}
			continue
		default:
			return nil, errDocumentMarkdown
		}
		nested, err := markdownInline(child, source, append(append([]documentMark{}, marks...), style), depth+1)
		if err != nil {
			return nil, err
		}
		result = append(result, nested...)
	}
	return result, nil
}

func markdownPlain(value string) string {
	return html.UnescapeString(string(util.UnescapePunctuations([]byte(value))))
}
