package messenger

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"phara/internal/platform"
)

const (
	MessageSchemaVersion = 1
	MaxMessageJSON       = 32 << 10
	MaxMessageRunes      = 4000
	maxMessageNodes      = 512
	maxMessageDepth      = 12
	maxMessageRefs       = 50
	maxSafeSequence      = 9007199254740991
)

var ErrMessageBody = errors.New("invalid-message-body")
var (
	messageHandle    = regexp.MustCompile("^[a-z0-9][a-z0-9._-]{0,31}$")
	customEmojiToken = regexp.MustCompile(":emoji:([A-Za-z0-9_-]{22}):")
)

type bodyMark struct {
	Type  string         `json:"type"`
	Attrs map[string]any `json:"attrs,omitempty"`
}
type bodyNode struct {
	Type    string         `json:"type"`
	Text    string         `json:"text,omitempty"`
	Attrs   map[string]any `json:"attrs,omitempty"`
	Marks   []bodyMark     `json:"marks,omitempty"`
	Content []bodyNode     `json:"content,omitempty"`
}
type MentionRef struct {
	AccountID      int64
	HandleSnapshot string
	Scope          string
}
type ChannelMentionRef struct {
	Kind  string
	Scope string
}
type MessageBody struct {
	JSON                 json.RawMessage
	PlainText            string
	Mentions             []MentionRef
	ChannelMentions      []ChannelMentionRef
	EmojiIDs             []string
	root                 bodyNode
	scope                string
	channelMentionReview bool
}

func (b MessageBody) RequestHash() [32]byte {
	// JSON is canonical before current-user binding. Retrying the identical
	// draft after a profile rename returns the original committed message.
	return sha256.Sum256(b.JSON)
}
func validHandle(value string) bool {
	if !messageHandle.MatchString(value) {
		return false
	}
	switch value {
	case "all", "everyone", "here", "channel", "system", "admin", "phara":
		return false
	}
	return true
}
func safeNumber(value any, min, max int64) (int64, bool) {
	number, ok := value.(float64)
	if !ok || math.Trunc(number) != number || number < float64(min) || number > float64(max) {
		return 0, false
	}
	return int64(number), true
}
func safeText(value string) bool {
	if !utf8.ValidString(value) {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return false
		}
	}
	return true
}
func validMessageURL(value string) bool {
	if len(value) == 0 || len(value) > 2048 || strings.IndexFunc(value, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) != -1 {
		return false
	}
	parsed, err := url.Parse(value)
	return err == nil && parsed.Hostname() != "" && parsed.User == nil && parsed.Opaque == "" && (parsed.Scheme == "http" || parsed.Scheme == "https")
}
func NormalizeMessageBody(raw json.RawMessage, scope string) (MessageBody, error) {
	return normalizeMessageBody(raw, scope, false)
}

// normalizeChannelMentionReviewBody is intentionally unregistered. The ordinary
// send parser above remains OFF until an actual owner/outbox authority exists.
func normalizeChannelMentionReviewBody(raw json.RawMessage, scope string) (MessageBody, error) {
	return normalizeMessageBody(raw, scope, true)
}
func normalizeMessageBody(raw json.RawMessage, scope string, channelMentionReview bool) (MessageBody, error) {
	var result MessageBody
	if !platform.ValidID(scope) || len(raw) == 0 || len(raw) > MaxMessageJSON || !utf8.Valid(raw) || !platform.DecodeStrictJSON(raw, &result.root) || result.root.Type != "doc" {
		return result, ErrMessageBody
	}
	result.scope = scope
	result.channelMentionReview = channelMentionReview
	if !result.rebuild() {
		return MessageBody{}, ErrMessageBody
	}
	return result, nil
}
func (b *MessageBody) rebuild() bool {
	var text strings.Builder
	blocks, nodes := 0, 0
	b.Mentions = nil
	b.ChannelMentions = nil
	b.EmojiIDs = nil
	emojiSeen := map[string]bool{}
	var validate func(*bodyNode, int, bool, bool) bool
	validate = func(node *bodyNode, depth int, literal, specialExcluded bool) bool {
		nodes++
		if depth > maxMessageDepth || nodes > maxMessageNodes || !safeText(node.Text) || (node.Type != "text" && node.Text != "") || (node.Type != "text" && node.Type != "hardBreak" && len(node.Marks) > 0) {
			return false
		}
		switch node.Type {
		case "doc", "blockquote", "bulletList", "listItem":
			if len(node.Attrs) != 0 || len(node.Content) == 0 {
				return false
			}
		case "orderedList":
			if len(node.Content) == 0 {
				return false
			}
			for key, val := range node.Attrs {
				switch key {
				case "start":
					if _, ok := safeNumber(val, 1, 1_000_000); !ok {
						return false
					}
				case "type":
					if val != nil {
						typ, ok := val.(string)
						if !ok || (typ != "1" && typ != "a" && typ != "A" && typ != "i" && typ != "I") {
							return false
						}
					}
				default:
					return false
				}
			}
		case "paragraph":
			if len(node.Attrs) > 0 {
				if len(node.Attrs) != 1 {
					return false
				}
				value, ok := node.Attrs["textAlign"]
				if !ok || value != nil {
					return false
				}
				node.Attrs = nil
			}
		case "codeBlock":
			for key, val := range node.Attrs {
				if key != "language" {
					return false
				}
				if val != nil {
					language, ok := val.(string)
					if !ok || len(language) > 64 || !safeText(language) || strings.ContainsAny(language, "\n\t") {
						return false
					}
				}
			}
			literal = true
		case "userMention":
			if literal || len(node.Content) != 0 || len(node.Attrs) != 3 {
				return false
			}
			id, ok := safeNumber(node.Attrs["accountId"], 1, maxSafeSequence)
			handle, hOK := node.Attrs["handleSnapshot"].(string)
			scope, sOK := node.Attrs["serverScope"].(string)
			if !ok || !hOK || !sOK || scope != b.scope || !validHandle(handle) {
				return false
			}
			b.Mentions = append(b.Mentions, MentionRef{AccountID: id, HandleSnapshot: handle, Scope: scope})
			if len(b.Mentions)+len(b.ChannelMentions) > maxMessageRefs {
				return false
			}
			text.WriteString("@" + handle)
		case "channelMention":
			if !b.channelMentionReview || literal || specialExcluded || len(node.Content) != 0 || len(node.Attrs) != 2 {
				return false
			}
			kind, kOK := node.Attrs["kind"].(string)
			scope, sOK := node.Attrs["serverScope"].(string)
			if !kOK || !sOK || scope != b.scope || (kind != "all" && kind != "here") {
				return false
			}
			b.ChannelMentions = append(b.ChannelMentions, ChannelMentionRef{Kind: kind, Scope: scope})
			if len(b.Mentions)+len(b.ChannelMentions) > maxMessageRefs {
				return false
			}
			text.WriteString("@" + kind)
		case "text", "hardBreak":
			if len(node.Attrs) != 0 || len(node.Content) != 0 || node.Type == "text" && node.Text == "" {
				return false
			}
			seen := map[string]bool{}
			for i := range node.Marks {
				mark := &node.Marks[i]
				if seen[mark.Type] || literal {
					return false
				}
				seen[mark.Type] = true
				switch mark.Type {
				case "bold", "italic", "strike", "underline", "code":
					if len(mark.Attrs) != 0 {
						return false
					}
				case "link":
					href, ok := mark.Attrs["href"].(string)
					// Tiptap link defaults include inert null attrs. Canonicalize only
					// safe href; reject preview/target or all unknown attributes.
					if !ok || !validMessageURL(href) {
						return false
					}
					for key, val := range mark.Attrs {
						if key != "href" && ((key != "target" && key != "rel" && key != "class" && key != "title") || val != nil) {
							return false
						}
					}
					mark.Attrs = map[string]any{"href": href}
				default:
					return false
				}
			}
			if seen["code"] && len(node.Marks) > 1 {
				return false
			}
			sort.Slice(node.Marks, func(i, j int) bool { return node.Marks[i].Type < node.Marks[j].Type })
			if node.Type == "hardBreak" {
				text.WriteByte('\n')
			} else {
				text.WriteString(node.Text)
				if !literal && !seen["code"] {
					for _, match := range customEmojiToken.FindAllStringSubmatch(node.Text, -1) {
						id := match[1]
						if !emojiSeen[id] {
							emojiSeen[id] = true
							b.EmojiIDs = append(b.EmojiIDs, id)
						}
						if len(b.EmojiIDs) > maxMessageRefs {
							return false
						}
					}
				}
			}
		default:
			return false
		}
		if node.Type == "paragraph" || node.Type == "codeBlock" {
			if blocks > 0 {
				text.WriteByte('\n')
			}
			blocks++
		}
		for i := range node.Content {
			child := &node.Content[i]
			allowed := false
			switch node.Type {
			case "doc", "blockquote", "listItem":
				allowed = child.Type == "paragraph" || child.Type == "codeBlock" || child.Type == "blockquote" || child.Type == "bulletList" || child.Type == "orderedList"
				if node.Type == "listItem" && i == 0 {
					allowed = child.Type == "paragraph"
				}
			case "paragraph":
				allowed = child.Type == "text" || child.Type == "hardBreak" || child.Type == "userMention" || child.Type == "channelMention" && b.channelMentionReview
			case "codeBlock":
				allowed = child.Type == "text" && len(child.Marks) == 0
			case "bulletList", "orderedList":
				allowed = child.Type == "listItem"
			}
			if !allowed || !validate(child, depth+1, literal, specialExcluded || node.Type == "blockquote") {
				return false
			}
		}
		return text.Len() <= MaxMessageJSON
	}
	if !validate(&b.root, 0, false, false) {
		return false
	}
	rawText := text.String()
	b.PlainText = strings.TrimSpace(rawText)
	if b.PlainText == "" || utf8.RuneCountInString(rawText) > MaxMessageRunes {
		return false
	}
	body, err := json.Marshal(b.root)
	if err != nil || len(body) > MaxMessageJSON {
		return false
	}
	b.JSON = body
	return true
}

// Bind current handles supplied by the identity facade after server-side
// channel membership validation. Stable account IDs remain authoritative.
func (b MessageBody) BindHandles(people map[int64]string) (MessageBody, error) {
	var root bodyNode
	if !platform.DecodeStrictJSON(b.JSON, &root) {
		return MessageBody{}, ErrMessageBody
	}
	b.root = root
	var walk func(*bodyNode) bool
	walk = func(node *bodyNode) bool {
		if node.Type == "userMention" {
			id, ok := safeNumber(node.Attrs["accountId"], 1, maxSafeSequence)
			handle := people[id]
			if !ok || !validHandle(handle) {
				return false
			}
			node.Attrs["handleSnapshot"] = handle
		}
		for i := range node.Content {
			if !walk(&node.Content[i]) {
				return false
			}
		}
		return true
	}
	if !walk(&b.root) || !b.rebuild() {
		return MessageBody{}, ErrMessageBody
	}
	return b, nil
}
