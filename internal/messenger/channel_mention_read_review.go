package messenger

// Read compatibility is independent from composing/sending. Literal fallback
// is only a projection of already authorized stored messages, never a body
// normalization for a new send or a request hash rewrite.
import (
	"bytes"
	"encoding/json"
	"net/http"
	"phara/internal/platform"
)

const channelMentionReadCapability = "channel-mention-read-v1"
const channelMentionReadHeader = "X-Phara-Channel-Mention-Read"

func (s Server) channelMentionTypedRead(r *http.Request) bool {
	values := r.Header.Values(channelMentionReadHeader)
	return len(values) == 1 && values[0] == "1" && s.mentionReadReady(r.Context())
}

func projectChannelMentionRead(m *Message, scope string, typedRead bool) error {
	// Fast exact no-op for every ordinary stored body, including attachment-only,
	// deleted records and historic byte formatting.
	if m == nil || len(m.Body) == 0 || !bytes.Contains(m.Body, []byte("\"channelMention\"")) {
		return nil
	}
	if len(m.Body) > 2*MaxMessageJSON {
		return ErrMessageBody
	}
	var root bodyNode
	if !platform.DecodeStrictJSON(m.Body, &root) {
		return ErrMessageBody
	}
	found := false
	nodes := 0
	var inspect func(bodyNode, int) bool
	inspect = func(n bodyNode, depth int) bool {
		nodes++
		if depth > maxMessageDepth || nodes > maxMessageNodes {
			return false
		}
		if n.Type == "channelMention" {
			found = true
		}
		for _, child := range n.Content {
			if !inspect(child, depth+1) {
				return false
			}
		}
		return true
	}
	if !inspect(root, 0) {
		return ErrMessageBody
	}
	if !found {
		return nil
	} // ordinary literal word "channelMention"
	raw, e := json.Marshal(root)
	if e != nil {
		return ErrMessageBody
	}
	body, e := normalizeChannelMentionReviewBody(raw, scope)
	if e != nil || len(body.ChannelMentions) == 0 || body.PlainText != m.PlainText {
		return ErrMessageBody
	}
	if typedRead {
		return nil
	}
	// Downgrade typed atom to plain text, never promote a literal to a mention.
	// Preserve exact Unicode plain projection and quote offsets; don't modify
	// author, version, client id, receipts, timestamps, stored JSON or hash.
	var downgrade func(*bodyNode)
	downgrade = func(n *bodyNode) {
		if n.Type == "channelMention" {
			kind := n.Attrs["kind"].(string)
			*n = bodyNode{Type: "text", Text: "@" + kind}
			return
		}
		for i := range n.Content {
			downgrade(&n.Content[i])
		}
	}
	downgrade(&body.root)
	raw, e = json.Marshal(body.root)
	if e != nil {
		return ErrMessageBody
	}
	literal, e := NormalizeMessageBody(raw, scope)
	if e != nil || literal.PlainText != m.PlainText || len(literal.ChannelMentions) != 0 {
		return ErrMessageBody
	}
	m.Body = literal.JSON
	return nil
}
