package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Rich JSON is authoritative whenever present. The old searchable plain-text
// fields and person anchors are a validated projection, not a second editor.
type compactText struct {
	body   json.RawMessage
	text   string
	people []taskDescriptionAnchor
	tasks  []documentTaskMention
	scope  []string
}

func projectCompactBody(raw json.RawMessage) (compactText, bool) {
	var result compactText
	if len(raw) == 0 || len(raw) > 128<<10 {
		return result, false
	}
	canonical, ok := normalizeDocumentBody(raw)
	if !ok {
		return result, false
	}
	var doc documentNode
	dec := json.NewDecoder(bytes.NewReader(canonical))
	dec.UseNumber()
	if dec.Decode(&doc) != nil {
		return result, false
	}
	var chars []rune
	var blocks int
	meaningful := false
	var visit func(documentNode) bool
	visit = func(node documentNode) bool {
		switch node.Type {
		case "doc":
		case "paragraph", "heading", "codeBlock":
			if blocks > 0 {
				chars = append(chars, '\n')
			}
			blocks++
			if node.Type != "paragraph" || node.Attrs["textAlign"] != nil {
				meaningful = true
			}
		case "blockquote", "bulletList", "orderedList", "listItem", "taskList", "taskItem", "horizontalRule", "table", "tableRow", "tableCell", "tableHeader":
			meaningful = true
		case "text":
			if len(node.Marks) > 0 {
				meaningful = true
			}
			chars = append(chars, []rune(node.Text)...)
		case "hardBreak":
			chars = append(chars, '\n')
			meaningful = true
		case "userMention":
			ref, valid := personMentionFromAttrs(node.Attrs)
			if !valid {
				return false
			}
			start := len(chars)
			chars = append(chars, []rune("@"+ref.HandleSnapshot)...)
			result.people = append(result.people, taskDescriptionAnchor{Start: start, End: len(chars), AccountID: ref.AccountID, HandleSnapshot: ref.HandleSnapshot})
			result.scope = append(result.scope, ref.ServerScope)
		case "taskMention":
			ref, valid := taskMentionFromAttrs(node.Attrs)
			if !valid {
				return false
			}
			meaningful = true
			chars = append(chars, []rune("#"+ref.KeySnapshot)...)
			result.tasks = append(result.tasks, ref)
		default:
			return false
		}
		for _, child := range node.Content {
			if !visit(child) {
				return false
			}
		}
		return true
	}
	if !visit(doc) || len(result.people) > 100 || len(result.tasks) > 100 {
		return result, false
	}
	text := string(chars)
	result.text = strings.TrimSpace(text)
	leading := utf8.RuneCountInString(text) - utf8.RuneCountInString(strings.TrimLeftFunc(text, func(r rune) bool { return strings.TrimSpace(string(r)) == "" }))
	for i := range result.people {
		result.people[i].Start -= leading
		result.people[i].End -= leading
	}
	if meaningful {
		result.body = canonical
	}
	return result, true
}

func equalCompactBody(a, b json.RawMessage) bool {
	if len(a) == 0 || bytes.Equal(a, []byte("null")) {
		return len(b) == 0 || bytes.Equal(b, []byte("null"))
	}
	if len(b) == 0 || bytes.Equal(b, []byte("null")) {
		return false
	}
	x, ok := normalizeDocumentBody(a)
	y, ok2 := normalizeDocumentBody(b)
	return ok && ok2 && bytes.Equal(x, y)
}

func normalizeCompactText(ctx context.Context, tx pgx.Tx, actor int64, raw, prior json.RawMessage, text string, people []taskDescriptionAnchor, copying bool) (json.RawMessage, error) {
	// A null is only accepted as an explicit rich-to-plain conversion. The old
	// client omits the field altogether and cannot inadvertently strip rich data.
	if bytes.Equal(raw, []byte("null")) {
		return nil, nil
	}
	projection, ok := projectCompactBody(raw)
	if !ok || projection.text != text || !slices.Equal(projection.people, people) {
		return nil, taskInputError("task-rich-text")
	}
	if len(projection.scope) > 0 {
		var scope string
		if err := tx.QueryRow(ctx, `SELECT scope::text FROM phara_document_person_scope`).Scan(&scope); err != nil {
			return nil, err
		}
		for _, id := range projection.scope {
			if id != scope {
				return nil, taskInputError("task-rich-text")
			}
		}
	}
	var previous []documentTaskMention
	if !copying && len(prior) > 0 {
		p, valid := projectCompactBody(prior)
		if !valid {
			return nil, taskInputError("task-rich-text")
		}
		previous = p.tasks
	}
	if err := validateRichTaskMentions(ctx, tx, actor, projection.tasks, previous, nil, true); err != nil {
		if errors.Is(err, errDocumentTaskMention) {
			return nil, taskInputError("task-rich-text-reference")
		}
		return nil, err
	}
	return projection.body, nil
}

func descriptionAnchorsForComment(anchors []commentMentionAnchor) []taskDescriptionAnchor {
	result := make([]taskDescriptionAnchor, 0, len(anchors))
	for _, a := range anchors {
		result = append(result, taskDescriptionAnchor{Start: a.Start, End: a.End, AccountID: a.AccountID, HandleSnapshot: a.HandleSnapshot})
	}
	return result
}

// A copy can cross into a space where a referenced person is not a member.
// Preserve their literal token and formatting, but not the inaccessible binding.
func flattenCompactPeople(raw json.RawMessage, retain []taskDescriptionAnchor) json.RawMessage {
	projection, ok := projectCompactBody(raw)
	if !ok {
		return nil
	}
	var doc documentNode
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if dec.Decode(&doc) != nil {
		return nil
	}
	i := 0
	var visit func(*documentNode)
	visit = func(node *documentNode) {
		if node.Type == "userMention" {
			a := projection.people[i]
			i++
			if !slices.Contains(retain, a) {
				*node = documentNode{Type: "text", Text: "@" + a.HandleSnapshot}
			}
			return
		}
		for j := range node.Content {
			visit(&node.Content[j])
		}
	}
	visit(&doc)
	canonical, err := json.Marshal(doc)
	if err != nil {
		return nil
	}
	result, valid := projectCompactBody(canonical)
	if !valid {
		return nil
	}
	return result.body
}

func compactTaskTargets(ctx context.Context, tx pgx.Tx, actor int64, bodies ...json.RawMessage) (map[int64]richTaskTarget, error) {
	ids := []int64{}
	seen := map[int64]bool{}
	for _, body := range bodies {
		if len(body) == 0 {
			continue
		}
		refs, err := referencesInDocument(body)
		if err != nil {
			return nil, err
		}
		for _, ref := range refs.TaskMentions {
			if !seen[ref.TaskID] {
				seen[ref.TaskID] = true
				ids = append(ids, ref.TaskID)
			}
		}
	}
	targets, err := loadRichTaskTargets(ctx, tx, actor, ids)
	if err != nil {
		return nil, err
	}
	result := map[int64]richTaskTarget{}
	for _, target := range targets {
		result[target.ID] = target
	}
	return result, nil
}
