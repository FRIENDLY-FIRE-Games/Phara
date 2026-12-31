package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAuthorizedEditableDocumentPageConditionalExactOwnDraft(t *testing.T) {
	const path = "/api/spaces/1/documents/4"
	const header = "X-Phara-Editable-Document-Page-Cache"
	content := documentContent{Title: "Fixture", Body: json.RawMessage(`{"type":"doc","content":[]}`)}
	page := documentDetail{ID: 4, Version: 1, Generation: 1, Mode: manualDocument, CanEdit: true, Published: &content, Draft: &documentDraft{documentContent: content, BaseVersion: 1, Revision: 2}}
	request := func(actor int64, role, tag, query string, p documentDetail, both bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, path+query, nil)
		r.Header.Set(header, "1")
		if both {
			r.Header.Set("X-Phara-Document-Page-Cache", "1")
		}
		if tag != "" {
			r.Header.Set("If-None-Match", tag)
		}
		w := httptest.NewRecorder()
		respondAuthorizedDocumentPage(w, r, actor, 1, role, p)
		return w
	}
	first := request(4, "editor", "", "", page, false)
	tag := first.Header().Get("ETag")
	if first.Code != 200 || !strings.HasPrefix(tag, `"phara-editable-document-page-v1-`) || first.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("editable validator absent")
	}
	match := request(4, "editor", tag, "", page, false)
	if match.Code != 304 || match.Body.Len() != 0 || match.Header().Get("ETag") != tag {
		t.Fatal("editable exact match failed")
	}
	changed := page
	draft := *page.Draft
	draft.Revision++
	changed.Draft = &draft
	for _, w := range []*httptest.ResponseRecorder{request(4, "editor", tag, "", changed, false), request(5, "editor", tag, "", page, false)} {
		if w.Code != 200 || w.Header().Get("ETag") == tag {
			t.Fatal("changed revision/account reused tag")
		}
	}
	for _, modify := range []func(*documentDetail){func(p *documentDetail) { p.CanEdit = false }, func(p *documentDetail) { p.Mode = collaborativeDocument }, func(p *documentDetail) { p.Retained = []int64{1} }, func(p *documentDetail) { q := *p.Draft; q.BaseVersion = 0; p.Draft = &q }, func(p *documentDetail) { q := *p.Draft; q.Revision = 0; p.Draft = &q }, func(p *documentDetail) { p.Published = nil }, func(p *documentDetail) { p.SyncRevision = 1 }} {
		p := page
		modify(&p)
		w := request(4, "editor", tag, "", p, false)
		if w.Code != 200 || w.Header().Get("ETag") != "" {
			t.Fatal("ineligible draft validator")
		}
	}
	for _, w := range []*httptest.ResponseRecorder{request(4, "reader", tag, "", page, false), request(4, "editor", tag, "?draft=1", page, false), request(4, "editor", tag, "", page, true)} {
		if w.Code != 200 || w.Header().Get("ETag") != "" {
			t.Fatal("wrong policy validator")
		}
	}
	newDraft := page
	newDraft.Version = 0
	newDraft.Published = nil
	q := *page.Draft
	q.BaseVersion = 0
	newDraft.Draft = &q
	if w := request(4, "editor", tag, "", newDraft, false); w.Code != 200 || w.Header().Get("ETag") == "" || w.Header().Get("ETag") == tag {
		t.Fatal("own initial draft validator missing")
	}
}
