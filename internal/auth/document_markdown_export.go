package auth

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

var markdownEscapes = strings.NewReplacer(
	"==", "\\=\\=",
	"\\", "\\\\", "*", "\\*", "_", "\\_", "[", "\\[", "]", "\\]",
	"`", "\\`", "~", "\\~", "|", "\\|", "<", "&lt;", ">", "&gt;", "&", "&amp;",
)

func exportDocumentMarkdown(body json.RawMessage) (string, error) {
	var root documentNode
	if err := decodeMarkdownTree(body, &root); err != nil {
		return "", err
	}
	blocks := make([]string, 0, len(root.Content))
	for _, node := range root.Content {
		rendered := renderMarkdownBlock(node)
		single := documentNode{Type: "doc", Content: []documentNode{node}}
		if !markdownRoundTrip(rendered, single) {
			rendered = structuredMarkdown(node)
		}
		blocks = append(blocks, rendered)
	}
	result := strings.Join(blocks, "\n\n") + "\n"
	if len(result) > maxMarkdownBytes || !markdownRoundTrip(result, root) {
		result = structuredMarkdown(root) + "\n"
	}
	if !markdownRoundTrip(result, root) {
		return "", errDocumentMarkdown
	}
	return result, nil
}

func decodeMarkdownTree(raw json.RawMessage, root *documentNode) error {
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	return decoder.Decode(root)
}

func markdownRoundTrip(markdown string, root documentNode) bool {
	parsed, err := parseDocumentMarkdown([]byte(markdown))
	if err != nil {
		return false
	}
	var other documentNode
	return decodeMarkdownTree(parsed, &other) == nil && markdownEqual(root, other)
}

func markdownEqual(left, right documentNode) bool {
	return reflect.DeepEqual(comparableMarkdown(left), comparableMarkdown(right))
}

func comparableMarkdown(node documentNode) documentNode {
	attrs := make(map[string]any, len(node.Attrs))
	for name, value := range node.Attrs {
		if value == nil || ((name == "colspan" || name == "rowspan" || name == "start") && value == json.Number("1")) ||
			(name == "checked" && value == false) {
			continue
		}
		attrs[name] = value
	}
	node.Attrs = nil
	if len(attrs) > 0 {
		node.Attrs = attrs
	}
	node.Marks = append([]documentMark(nil), node.Marks...)
	sort.Slice(node.Marks, func(i, j int) bool { return node.Marks[i].Type < node.Marks[j].Type })
	var children []documentNode
	for _, child := range node.Content {
		child = comparableMarkdown(child)
		if len(children) > 0 && child.Type == "text" {
			last := &children[len(children)-1]
			if last.Type == "text" && reflect.DeepEqual(last.Marks, child.Marks) {
				last.Text += child.Text
				continue
			}
		}
		children = append(children, child)
	}
	node.Content = children
	return node
}

func structuredMarkdown(node documentNode) string {
	data, _ := json.Marshal(node)
	return "```" + structuredFence + "\n" + string(data) + "\n```"
}

func renderMarkdownBlock(node documentNode) string {
	switch node.Type {
	case "paragraph":
		return renderMarkdownInline(node.Content)
	case "heading":
		return strings.Repeat("#", markdownNumber(node, "level")) + " " + renderMarkdownInline(node.Content)
	case "horizontalRule":
		return "---"
	case "image":
		src, _ := node.Attrs["src"].(string)
		alt, _ := node.Attrs["alt"].(string)
		title, _ := node.Attrs["title"].(string)
		destination := "<" + src + ">"
		if title != "" {
			destination += ` "` + strings.NewReplacer("\\", "\\\\", `"`, `\"`).Replace(title) + `"`
		}
		return "![" + markdownEscapes.Replace(alt) + "](" + destination + ")"
	case "codeBlock":
		var code strings.Builder
		for _, child := range node.Content {
			code.WriteString(child.Text)
		}
		language, _ := node.Attrs["language"].(string)
		fence := markdownFence(code.String(), 3)
		return fence + language + "\n" + code.String() + "\n" + fence
	case "blockquote":
		return "> " + strings.ReplaceAll(renderMarkdownChildren(node.Content), "\n", "\n> ")
	case "bulletList", "orderedList", "taskList":
		var result []string
		for index, item := range node.Content {
			marker := "- "
			if node.Type == "orderedList" {
				marker = fmt.Sprintf("%d. ", markdownNumber(node, "start")+index)
			}
			text := renderMarkdownChildren(item.Content)
			if node.Type == "taskList" {
				check := "[ ] "
				if item.Attrs["checked"] == true {
					check = "[x] "
				}
				text = check + text
			}
			result = append(result, marker+strings.ReplaceAll(text, "\n", "\n"+strings.Repeat(" ", len(marker))))
		}
		return strings.Join(result, "\n")
	case "table":
		return renderMarkdownTable(node)
	}
	return ""
}

func markdownNumber(node documentNode, name string) int {
	number, ok := node.Attrs[name].(json.Number)
	if !ok {
		return 1
	}
	value, _ := strconv.Atoi(string(number))
	return value
}

func renderMarkdownChildren(nodes []documentNode) string {
	blocks := make([]string, 0, len(nodes))
	for _, child := range nodes {
		blocks = append(blocks, renderMarkdownBlock(child))
	}
	return strings.Join(blocks, "\n\n")
}

func renderMarkdownInline(nodes []documentNode) string {
	var result strings.Builder
	for _, child := range nodes {
		if child.Type == "hardBreak" {
			result.WriteString("  \n")
			continue
		}
		if child.Type == "taskMention" {
			if mention, ok := taskMentionFromAttrs(child.Attrs); ok {
				result.WriteString("#" + markdownEscapes.Replace(mention.KeySnapshot))
			}
			continue
		}
		if child.Type == "userMention" {
			if mention, ok := personMentionFromAttrs(child.Attrs); ok {
				result.WriteString("@" + markdownEscapes.Replace(mention.HandleSnapshot))
			}
			continue
		}
		value := markdownEscapes.Replace(child.Text)
		for index := len(child.Marks) - 1; index >= 0; index-- {
			switch mark := child.Marks[index]; mark.Type {
			case "bold":
				value = "**" + value + "**"
			case "italic":
				value = "*" + value + "*"
			case "strike":
				value = "~~" + value + "~~"
			case "highlight":
				if mark.Attrs["color"] == defaultDocumentHighlight {
					value = "==" + value + "=="
				}
			case "link":
				href, _ := mark.Attrs["href"].(string)
				destination := "<" + href + ">"
				if kind, ok := mark.Attrs["preview"].(string); ok && validDocumentPreview(kind) {
					destination += ` "phara-preview:` + kind + `"`
				}
				value = "[" + value + "](" + destination + ")"
			case "code":
				fence := markdownFence(child.Text, 1)
				value = fence + " " + child.Text + " " + fence
			}
		}
		result.WriteString(value)
	}
	return result.String()
}

func markdownFence(value string, minimum int) string {
	maximum := minimum
	run := 0
	for _, char := range value {
		if char != '`' {
			run = 0
			continue
		}
		run++
		maximum = max(maximum, run+1)
	}
	return strings.Repeat("`", maximum)
}

func renderMarkdownTable(table documentNode) string {
	var rows []string
	for i, row := range table.Content {
		var cells, alignment []string
		for _, cell := range row.Content {
			if len(cell.Content) != 1 || cell.Content[0].Type != "paragraph" {
				return ""
			}
			cells = append(cells, renderMarkdownInline(cell.Content[0].Content))
			rule := "---"
			switch cell.Attrs["align"] {
			case "left":
				rule = ":---"
			case "center":
				rule = ":---:"
			case "right":
				rule = "---:"
			}
			alignment = append(alignment, rule)
		}
		rows = append(rows, "| "+strings.Join(cells, " | ")+" |")
		if i == 0 {
			rows = append(rows, "| "+strings.Join(alignment, " | ")+" |")
		}
	}
	return strings.Join(rows, "\n")
}
