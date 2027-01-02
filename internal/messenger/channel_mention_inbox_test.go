package messenger

import (
	"context"
	"net/http/httptest"
	"testing"
)

func TestOrdinaryMentionInboxCursorAndDefaultOff(t *testing.T) {
	id := "01234567-1234-1234-1234-012345678901"
	for _, q := range []string{"", "?before=123&id=" + id} {
		if _, e := parseMentionInboxCursor(httptest.NewRequest("GET", "/mentions"+q, nil)); e != nil {
			t.Fatal(q, e)
		}
	}
	for _, q := range []string{"?", "?before=0&id=" + id, "?before=01&id=" + id, "?before=1&id=" + id + "&other=1", "?before=1&id=" + id + "&id=" + id, "?id=" + id + "&before=1", "?before=9007199254740992&id=" + id, "?before=1&id=bad"} {
		if _, e := parseMentionInboxCursor(httptest.NewRequest("GET", "/mentions"+q, nil)); e == nil {
			t.Fatal("accepted", q)
		}
	}
	var s Server
	for _, flag := range []string{"", "0"} {
		stop, e := s.PrepareOrdinaryMentionSource(context.Background(), flag, OrdinaryMentionSourceConfig{})
		if e != nil || stop == nil {
			t.Fatal("off", e)
		}
		stop()
	}
	if _, e := s.PrepareOrdinaryMentionSource(context.Background(), "1", OrdinaryMentionSourceConfig{}); e == nil {
		t.Fatal("unconfigured enabled")
	}
	if len(s.ordinaryMentionCapabilities(context.Background(), 2)) != 0 {
		t.Fatal("off capability")
	}
}
