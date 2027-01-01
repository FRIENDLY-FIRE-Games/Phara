package messenger

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestChannelMentionReviewParserDormant(t *testing.T) {
	const scope = "00000000-0000-4000-8000-000000000001"
	atom := func(kind string) string {
		return "{\"type\":\"channelMention\",\"attrs\":{\"kind\":\"" + kind + "\",\"serverScope\":\"" + scope + "\"}}"
	}
	person := "{\"type\":\"userMention\",\"attrs\":{\"accountId\":42,\"handleSnapshot\":\"person\",\"serverScope\":\"" + scope + "\"}}"
	wrap := func(nodes string) json.RawMessage {
		return json.RawMessage("{\"type\":\"doc\",\"content\":[{\"type\":\"paragraph\",\"content\":[" + nodes + "]}]}")
	}
	text := func(v string) string { return "{\"type\":\"text\",\"text\":\"" + v + "\"}" }
	raw := wrap(text("hello ") + "," + atom("all") + "," + text(" ") + "," + atom("here") + "," + text(" ") + "," + person)
	if _, err := NormalizeMessageBody(raw, scope); err == nil {
		t.Fatal("ordinary parser must remain OFF")
	}
	b, err := normalizeChannelMentionReviewBody(raw, scope)
	if err != nil || b.PlainText != "hello @all @here @person" || len(b.ChannelMentions) != 2 || len(b.Mentions) != 1 {
		t.Fatal("typed review projection")
	}
	bound, err := b.BindHandles(map[int64]string{42: "current"})
	if err != nil || bound.PlainText != "hello @all @here @current" || len(bound.ChannelMentions) != 2 {
		t.Fatal("personal binding changed special atom")
	}
	literal, err := NormalizeMessageBody(wrap(text("@all @here")), scope)
	if err != nil || len(literal.ChannelMentions) != 0 || literal.PlainText != "@all @here" {
		t.Fatal("literal text activated mass mention")
	}
	for _, bad := range []json.RawMessage{
		wrap(atom("everyone")),
		wrap(strings.Replace(atom("all"), "\"kind\":\"all\"", "\"kind\":\"all\",\"accountIds\":[1,2]", 1)),
		wrap(strings.Replace(atom("all"), scope, "00000000-0000-4000-8000-000000000002", 1)),
		wrap(strings.Replace(atom("all"), "\"kind\":\"all\"", "\"kind\":\"all\",\"kind\":\"here\"", 1)),
		wrap(strings.Replace(atom("all"), "\"attrs\":", "\"marks\":[{\"type\":\"link\",\"attrs\":{\"href\":\"https://example.test\"}}],\"attrs\":", 1)),
		wrap(strings.Repeat(atom("all")+",", 50) + person),
		json.RawMessage("{\"type\":\"doc\",\"content\":[{\"type\":\"blockquote\",\"content\":[{\"type\":\"paragraph\",\"content\":[" + atom("all") + "]}]}]}"),
		json.RawMessage("{\"type\":\"doc\",\"content\":[{\"type\":\"codeBlock\",\"content\":[" + atom("all") + "]}]}"),
	} {
		if _, err := normalizeChannelMentionReviewBody(bad, scope); err == nil {
			t.Fatal("invalid review atom accepted")
		}
	}
	channel := Channel{ID: "00000000-0000-4000-8000-000000000003", Kind: "text", Visibility: "private", Member: true}
	if !channelMentionReviewEligible(b, channel, scope, true, true) ||
		channelMentionReviewEligible(b, channel, scope, false, true) ||
		channelMentionReviewEligible(b, channel, scope, true, false) {
		t.Fatal("review writer/source eligibility")
	}
	channel.Kind, channel.Visibility = "direct", "direct"
	if channelMentionReviewEligible(b, channel, scope, true, true) {
		t.Fatal("direct broadcast accepted")
	}
}
