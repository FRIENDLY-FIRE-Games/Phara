package messenger

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"phara/internal/platform"
)

func TestDiscussionPageConditionalRepresentation(t *testing.T) {
	s := Server{ReceiptKey: bytes.Repeat([]byte{7}, 32)}
	c := platform.Capability{ServerScope: platform.RandomID(), Subject: 7, SessionID: platform.RandomID(), SessionEpoch: 1, Permissions: []string{"messenger:access"}}
	now := time.Now().UTC()
	row := DiscussionPreview{ChannelID: platform.RandomID(), RootID: platform.RandomID(), AuthorID: 7, RootAt: &now, Text: "Synthetic private preview", ReplyCount: 1, LastAt: &now, ParticipantIDs: []int64{7}, Unread: 1, ChannelVersion: 3, membershipID: 9}
	page := DiscussionPage{Rows: []DiscussionPreview{row}, People: []Person{{AccountID: 7, DisplayName: "Synthetic", Handle: "synthetic"}}}
	call := func(s Server, cap platform.Capability, p DiscussionPage, unread bool, offset int, query string, opts, tags []string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/api/messenger/v1/discussions?"+query, nil)
		for _, opt := range opts {
			r.Header.Add("X-Phara-Discussion-Page-Cache", opt)
		}
		for _, tag := range tags {
			r.Header.Add("If-None-Match", tag)
		}
		w := httptest.NewRecorder()
		s.writeDiscussionPage(w, r, cap, unread, offset, p)
		return w
	}
	const query = "unread=0&offset=0"
	on := []string{"1"}
	first := call(s, c, page, false, 0, query, on, nil)
	tag := first.Header().Get("ETag")
	if first.Code != 200 || !strings.HasPrefix(tag, `"phara-discussion-page-v1-`) || first.Header().Get("Cache-Control") != "no-store" || !strings.HasSuffix(first.Body.String(), "\n") || strings.Contains(first.Body.String(), "membershipID") {
		t.Fatal("bad first validator", first.Code)
	}
	match := call(s, c, page, false, 0, query, on, []string{tag})
	if match.Code != 304 || match.Body.Len() != 0 || match.Header().Get("ETag") != tag || match.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("bad exact 304", match.Code)
	}
	for _, bad := range [][]string{{"*"}, {"W/" + tag}, {tag, tag}} {
		if w := call(s, c, page, false, 0, query, on, bad); w.Code != 200 {
			t.Fatal("nonexact conditional", w.Code)
		}
	}
	check := func(w *httptest.ResponseRecorder) {
		t.Helper()
		if w.Code != 200 || w.Header().Get("ETag") == tag || w.Header().Get("ETag") == "" {
			t.Fatal("reused foreign or changed projection", w.Code)
		}
	}
	for _, change := range []func(*platform.Capability){func(x *platform.Capability) { x.Subject++ }, func(x *platform.Capability) { x.SessionEpoch++ }, func(x *platform.Capability) { x.SessionID = platform.RandomID() }, func(x *platform.Capability) { x.ServerScope = platform.RandomID() }} {
		v := c
		change(&v)
		check(call(s, v, page, false, 0, query, on, []string{tag}))
	}
	for _, change := range []func(*DiscussionPreview){func(x *DiscussionPreview) { x.membershipID++ }, func(x *DiscussionPreview) { x.Unread = 0 }, func(x *DiscussionPreview) { x.Text = "Edited" }, func(x *DiscussionPreview) { x.ChannelVersion++ }} {
		v := page
		changed := row
		change(&changed)
		v.Rows = []DiscussionPreview{changed}
		check(call(s, c, v, false, 0, query, on, []string{tag}))
	}
	empty := DiscussionPage{Rows: []DiscussionPreview{}, People: []Person{}}
	check(call(s, c, empty, false, 0, query, on, []string{tag}))
	check(call(s, c, page, true, 0, "unread=1&offset=0", on, []string{tag}))
	for _, w := range []*httptest.ResponseRecorder{call(s, c, page, false, 0, query, nil, []string{tag}), call(s, c, page, false, 0, query, []string{"1", "1"}, []string{tag}), call(s, c, page, false, 1, "unread=0&offset=1", on, []string{tag}), call(s, c, page, false, 0, "offset=0&unread=0", on, []string{tag}), call(Server{}, c, page, false, 0, query, on, []string{tag})} {
		if w.Code != 200 || w.Header().Get("ETag") != "" {
			t.Fatal("ordinary path changed", w.Code)
		}
	}
}
