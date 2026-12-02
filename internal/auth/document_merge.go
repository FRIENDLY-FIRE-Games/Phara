package auth

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode"
)

const maxPublicationConflicts = 64

var errInvalidMerge = errors.New("merged document is invalid")

type mergeVariant struct {
	Text   string            `json:"text,omitempty"`
	Blocks []json.RawMessage `json:"blocks,omitempty"`
}

type publicationConflict struct {
	Kind    string       `json:"kind"`
	Context string       `json:"context,omitempty"`
	Common  mergeVariant `json:"common"`
	Draft   mergeVariant `json:"draft"`
}

type publicationReview struct {
	Error          string                `json:"error"`
	CurrentVersion int64                 `json:"currentVersion"`
	Conflicts      []publicationConflict `json:"conflicts"`
}

type documentMerger struct {
	conflicts []publicationConflict
	choices   []string
}

type mergeNode struct {
	Type    string            `json:"type"`
	Text    string            `json:"text,omitempty"`
	Attrs   json.RawMessage   `json:"attrs,omitempty"`
	Marks   json.RawMessage   `json:"marks,omitempty"`
	Content []json.RawMessage `json:"content,omitempty"`
}

func mergePublications(base, common, draft documentContent, choices []string) (documentContent, []publicationConflict, error) {
	merger := &documentMerger{choices: choices}
	title := draft.Title
	switch {
	case draft.Title == base.Title:
		title = common.Title
	case common.Title != base.Title && common.Title != draft.Title:
		if !merger.choose(publicationConflict{Kind: "title", Common: mergeVariant{Text: common.Title}, Draft: mergeVariant{Text: draft.Title}}) {
			title = common.Title
		}
	}
	titleConflicts := len(merger.conflicts)
	original, err := mergeBlocks(base.Body)
	if err != nil {
		return documentContent{}, nil, err
	}
	published, err := mergeBlocks(common.Body)
	if err != nil {
		return documentContent{}, nil, err
	}
	own, err := mergeBlocks(draft.Body)
	if err != nil {
		return documentContent{}, nil, err
	}
	blocks := mergeSequences(original, published, own, merger.mergeBlocks)
	if len(merger.conflicts) > maxPublicationConflicts {
		merger.conflicts = merger.conflicts[:titleConflicts]
		blocks = merger.chooseBlocks(published, own)
	}
	if len(blocks) == 0 {
		blocks = []string{`{"type":"paragraph"}`}
	}
	body, valid := normalizeDocumentBody(json.RawMessage(`{"type":"doc","content":[` + strings.Join(blocks, ",") + `]}`))
	if !valid {
		return documentContent{}, nil, errInvalidMerge
	}
	return documentContent{Title: title, Body: body}, merger.conflicts, nil
}

func mergeBlocks(body json.RawMessage) ([]string, error) {
	normalized, ok := normalizeDocumentBody(body)
	if !ok {
		return nil, errInvalidMerge
	}
	var document mergeNode
	if err := json.Unmarshal(normalized, &document); err != nil {
		return nil, err
	}
	return blockKeys(document.Content), nil
}

func blockKeys(blocks []json.RawMessage) []string {
	keys := make([]string, len(blocks))
	for i, block := range blocks {
		keys[i] = string(block)
	}
	return keys
}

func rawBlocks(blocks []string) []json.RawMessage {
	raw := make([]json.RawMessage, len(blocks))
	for i, block := range blocks {
		raw[i] = json.RawMessage(block)
	}
	return raw
}

func (merger *documentMerger) choose(variants publicationConflict) bool {
	index := len(merger.conflicts)
	merger.conflicts = append(merger.conflicts, variants)
	return index < len(merger.choices) && merger.choices[index] == "draft"
}

func (merger *documentMerger) chooseBlocks(common, draft []string) []string {
	if merger.choose(publicationConflict{
		Kind: "blocks", Common: mergeVariant{Blocks: rawBlocks(common)}, Draft: mergeVariant{Blocks: rawBlocks(draft)},
	}) {
		return draft
	}
	return common
}

func (merger *documentMerger) mergeBlocks(base, common, draft []string) []string {
	if len(base) != len(common) || len(base) != len(draft) || movedChildren(base, common) || movedChildren(base, draft) {
		return merger.chooseBlocks(common, draft)
	}
	var result []string
	for i := range base {
		before := len(merger.conflicts)
		if merged, ok := mergeCompatibleBlock(base[i], common[i], draft[i], merger); ok {
			if _, valid := normalizeDocumentBody(json.RawMessage(`{"type":"doc","content":[` + merged + `]}`)); valid {
				result = append(result, merged)
				continue
			}
		}
		merger.conflicts = merger.conflicts[:before]
		result = append(result, merger.chooseBlocks(common[i:i+1], draft[i:i+1])...)
	}
	return result
}

func mergeCompatibleBlock(base, common, draft string, merger *documentMerger) (string, bool) {
	switch {
	case common == draft || draft == base:
		return common, true
	case common == base:
		return draft, true
	}
	var original, published, own mergeNode
	if json.Unmarshal([]byte(base), &original) != nil || json.Unmarshal([]byte(common), &published) != nil ||
		json.Unmarshal([]byte(draft), &own) != nil || original.Type != published.Type || original.Type != own.Type {
		return "", false
	}

	// Plain paragraphs, headings and commands can keep independent word edits within one block.
	if before, ok := plainBlockText(original); ok && string(original.Attrs) == string(published.Attrs) &&
		string(original.Attrs) == string(own.Attrs) {
		live, liveOK := plainBlockText(published)
		local, localOK := plainBlockText(own)
		if liveOK && localOK {
			text := mergeWords(before, live, local, merger)
			original.Content = nil
			if text != "" {
				inline, _ := json.Marshal(mergeNode{Type: "text", Text: text})
				original.Content = []json.RawMessage{inline}
			}
			result, err := json.Marshal(original)
			return string(result), err == nil
		}
	}

	// Changed rich structures are atomic unless their existing children still line up.
	children := blockKeys(original.Content)
	leftFields, rightFields := published, own
	leftFields.Content, rightFields.Content = nil, nil
	originalFields := original
	originalFields.Content = nil
	baseAttrs, _ := json.Marshal(originalFields)
	leftAttrs, _ := json.Marshal(leftFields)
	rightAttrs, _ := json.Marshal(rightFields)
	if string(leftAttrs) == string(baseAttrs) {
		original = rightFields
	} else if string(rightAttrs) == string(baseAttrs) || string(leftAttrs) == string(rightAttrs) {
		original = leftFields
	} else {
		return "", false
	}
	left, right := blockKeys(published.Content), blockKeys(own.Content)
	if len(children) != len(left) || len(children) != len(right) {
		return "", false
	}
	if movedChildren(children, left) || movedChildren(children, right) {
		return "", false
	}
	for i := range children {
		merged, ok := mergeCompatibleBlock(children[i], left[i], right[i], merger)
		if !ok {
			return "", false
		}
		original.Content = append(original.Content, json.RawMessage(merged))
	}
	result, err := json.Marshal(original)
	return string(result), err == nil
}

func movedChildren(base, next []string) bool {
	original := make(map[string]bool, len(base))
	for _, key := range base {
		original[key] = true
	}
	for i, key := range next {
		if key != base[i] && original[key] {
			return true
		}
	}
	return false
}

func plainBlockText(node mergeNode) (string, bool) {
	switch node.Type {
	case "paragraph", "heading", "codeBlock":
	default:
		return "", false
	}
	if len(node.Content) == 0 {
		return "", true
	}
	if len(node.Content) != 1 {
		return "", false
	}
	var child mergeNode
	if json.Unmarshal(node.Content[0], &child) != nil || child.Type != "text" || len(child.Marks) != 0 {
		return "", false
	}
	return child.Text, true
}

func mergeWords(base, common, draft string, merger *documentMerger) string {
	result := mergeSequences(wordTokens(base), wordTokens(common), wordTokens(draft), func(original, live, own []string) []string {
		if merger.choose(publicationConflict{
			Kind: "text", Context: strings.Join(original, ""),
			Common: mergeVariant{Text: strings.Join(live, "")}, Draft: mergeVariant{Text: strings.Join(own, "")},
		}) {
			return own
		}
		return live
	})
	return strings.Join(result, "")
}

func wordTokens(text string) []string {
	var tokens []string
	start, previous := 0, 0
	for position, char := range text {
		class := 0
		switch {
		case unicode.IsLetter(char) || unicode.IsNumber(char) || unicode.IsMark(char) || char == '_':
			class = 1
		case unicode.IsSpace(char):
			class = 2
		}
		if position != start && (class == 0 || class != previous) {
			tokens = append(tokens, text[start:position])
			start = position
		}
		previous = class
	}
	if start < len(text) {
		tokens = append(tokens, text[start:])
	}
	return tokens
}
