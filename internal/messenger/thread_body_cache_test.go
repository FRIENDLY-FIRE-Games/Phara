package messenger

import (
	"bytes"
	"net/http/httptest"
	"phara/internal/platform"
	"testing"
)

func TestThreadBodyCacheRepresentation(t *testing.T) {
	s := Server{ReceiptKey: bytes.Repeat([]byte{7}, 32)}
	channel, root := platform.RandomID(), platform.RandomID()
	cap := platform.Capability{ServerScope: platform.RandomID(), Subject: 7, SessionID: platform.RandomID(), SessionEpoch: 1}
	m := Message{ID: platform.RandomID(), ChannelID: channel, ThreadRootID: root, Seq: 3, PlainText: "sample", ReceiptToken: "token"}
	page := ThreadPage{RootID: root, Root: &Message{ID: root, ChannelID: channel, Seq: 1}, MessagePage: MessagePage{Messages: []Message{m}, ServerCursor: 8, MembershipID: 5}}
	request := func(p ThreadPage, c platform.Capability, tag string) (int, string, string) {
		r := httptest.NewRequest("GET", "/api/messenger/v1/channels/"+channel+"/threads/"+root+"/messages?limit=50", nil)
		r.Header.Set(threadCacheOpt, "1")
		if !threadCacheRequested(r, channel, root, 0, 50) {
			t.Fatal("exact route")
		}
		r.Header.Set("If-None-Match", tag)
		w := httptest.NewRecorder()
		s.writeThreadCache(w, r, c, channel, p)
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("storage policy")
		}
		if w.Code == 304 && w.Body.Len() != 0 {
			t.Fatal("304 body")
		}
		return w.Code, w.Header().Get("ETag"), w.Header().Get(threadCursorHeader)
	}
	code, tag, _ := request(page, cap, "")
	if code != 200 || tag == "" {
		t.Fatal("initial")
	}
	page.ServerCursor++
	page.Messages[0].ReceiptToken = "new"
	if code, _, cursor := request(page, cap, tag); code != 304 || cursor != "9" {
		t.Fatal("unchanged", code, cursor)
	}
	page.Messages[0].PlainText = "edited"
	if code, newTag, _ := request(page, cap, tag); code != 200 || tag == newTag {
		t.Fatal("edit")
	}
	page.Messages = []Message{}
	page.RootDeleted = true
	page.Root = nil
	if code, newTag, _ := request(page, cap, tag); code != 200 || tag == newTag {
		t.Fatal("deletion")
	}
	_, tag, _ = request(page, cap, "")
	cap.SessionEpoch++
	if code, _, _ := request(page, cap, tag); code != 200 {
		t.Fatal("session reuse")
	}
	cap.SessionEpoch--
	page.MembershipID++
	if code, _, _ := request(page, cap, tag); code != 200 {
		t.Fatal("membership reuse")
	}
}
