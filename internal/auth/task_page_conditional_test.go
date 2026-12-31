package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAuthorizedTaskPageConditionalExactRepresentation(t *testing.T) {
	page := map[string]any{"role": "reader", "tasks": []any{map[string]any{"id": 1, "title": "fixture"}}}
	request := func(actor, space int64, path, role, tag string, current any, opt bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		if opt {
			r.Header.Set("X-Phara-Task-Page-Cache", "1")
		}
		if tag != "" {
			r.Header.Set("If-None-Match", tag)
		}
		w := httptest.NewRecorder()
		respondAuthorizedTaskPage(w, r, actor, space, role, current)
		return w
	}
	path := "/api/spaces/1/tasks?board=1&query=foo"
	first := request(4, 1, path, "reader", "", page, true)
	tag := first.Header().Get("ETag")
	if first.Code != 200 || tag == "" || first.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("first response missing validator")
	}
	same := request(4, 1, path, "reader", tag, page, true)
	if same.Code != 304 || same.Body.Len() != 0 || same.Header().Get("ETag") != tag || same.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("exact fresh match did not return 304")
	}
	for _, changed := range []*httptest.ResponseRecorder{
		request(5, 1, path, "reader", tag, page, true),
		request(4, 2, "/api/spaces/2/tasks?board=1&query=foo", "reader", tag, page, true),
		request(4, 1, "/api/spaces/1/tasks?query=foo&board=1", "reader", tag, page, true),
		request(4, 1, path, "editor", tag, page, true),
		request(4, 1, path, "reader", tag, map[string]any{"role": "reader", "tasks": []any{}}, true),
	} {
		if changed.Code != 200 || changed.Header().Get("ETag") == tag {
			t.Fatal("changed authorized representation returned stale 304")
		}
	}
	for _, invalid := range []*httptest.ResponseRecorder{
		request(4, 1, path, "reader", "W/"+tag, page, true), request(4, 1, path, "reader", "*", page, true), request(4, 1, path, "reader", tag+", "+tag, page, true),
		request(4, 1, path, "", tag, page, true), request(4, 1, path, "reader", tag, page, false),
	} {
		if invalid.Code != 200 {
			t.Fatal("unsupported conditional accepted")
		}
	}
	for _, noCache := range []*httptest.ResponseRecorder{request(4, 1, path, "", tag, page, true), request(4, 1, path, "reader", tag, page, false)} {
		if noCache.Header().Get("ETag") != "" {
			t.Fatal("ordinary/manager-only path exposed cache validator")
		}
	}
}
func TestAuthorizedFolderPageConditionalExactRepresentation(t *testing.T) {
	page := map[string]any{"folder": nil, "folders": []any{}, "documents": []any{map[string]any{"id": 7, "title": "fixture", "published": true}}}
	request := func(actor int64, path, role, tag, header string, folder *int64, current any) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Header.Set(header, "1")
		if tag != "" {
			r.Header.Set("If-None-Match", tag)
		}
		w := httptest.NewRecorder()
		respondAuthorizedFolderPage(w, r, actor, 1, role, folder, current)
		return w
	}
	const header = "X-Phara-Folder-Page-Cache"
	const root = "/api/spaces/1/library"
	first := request(4, root, "reader", "", header, nil, page)
	tag := first.Header().Get("ETag")
	if first.Code != 200 || tag == "" || first.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("missing folder validator")
	}
	match := request(4, root, "reader", tag, header, nil, page)
	if match.Code != 304 || match.Body.Len() != 0 || match.Header().Get("ETag") != tag {
		t.Fatal("exact fresh folder match not 304")
	}
	folder := int64(2)
	for _, changed := range []*httptest.ResponseRecorder{request(5, root, "reader", tag, header, nil, page), request(4, root, "editor", tag, header, nil, page), request(4, root+"?folder=2", "reader", tag, header, &folder, page), request(4, root, "reader", tag, header, nil, map[string]any{"folder": nil, "folders": []any{}, "documents": []any{}})} {
		if changed.Code != 200 || changed.Header().Get("ETag") == tag {
			t.Fatal("changed folder returned stale validator")
		}
	}
	for _, uncached := range []*httptest.ResponseRecorder{request(4, root+"?folder=2&extra=1", "reader", tag, header, &folder, page), request(4, root, "reader", tag, "X-Phara-Task-Page-Cache", nil, page), request(4, root, "", tag, header, nil, page)} {
		if uncached.Code != 200 || uncached.Header().Get("ETag") != "" {
			t.Fatal("noncanonical or unauthorized folder validator")
		}
	}
}
func TestAuthorizedDocumentPageConditionalExactPublishedReader(t *testing.T) {
	page := documentDetail{ID: 4, Version: 1, Generation: 1, Mode: manualDocument, Published: &documentContent{Title: "Fixture", Body: json.RawMessage(`{"type":"doc","content":[]}`)}}
	const path = "/api/spaces/1/documents/4"
	const header = "X-Phara-Document-Page-Cache"
	request := func(actor int64, p, role, tag, kind string, current documentDetail) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, p, nil)
		r.Header.Set(kind, "1")
		if tag != "" {
			r.Header.Set("If-None-Match", tag)
		}
		w := httptest.NewRecorder()
		respondAuthorizedDocumentPage(w, r, actor, 1, role, current)
		return w
	}
	first := request(4, path, "reader", "", header, page)
	tag := first.Header().Get("ETag")
	if first.Code != 200 || tag == "" || first.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("reader document missing validator")
	}
	match := request(4, path, "reader", tag, header, page)
	if match.Code != 304 || match.Body.Len() != 0 || match.Header().Get("ETag") != tag {
		t.Fatal("reader document exact response not 304")
	}
	updated := page
	updated.Version = 2
	for _, changed := range []*httptest.ResponseRecorder{request(5, path, "reader", tag, header, page), request(4, path, "reader", tag, header, updated)} {
		if changed.Code != 200 || changed.Header().Get("ETag") == tag {
			t.Fatal("stale document validator")
		}
	}
	for _, change := range []func(*documentDetail){func(p *documentDetail) { p.CanEdit = true }, func(p *documentDetail) { p.Mode = collaborativeDocument }, func(p *documentDetail) { p.Draft = &documentDraft{} }, func(p *documentDetail) { p.Retained = []int64{1} }, func(p *documentDetail) { p.Published = nil }, func(p *documentDetail) { p.SyncRevision = 1 }, func(p *documentDetail) { p.Version = 0 }} {
		bad := page
		change(&bad)
		w := request(4, path, "reader", tag, header, bad)
		if w.Code != 200 || w.Header().Get("ETag") != "" {
			t.Fatal("ineligible reader detail received validator")
		}
	}
	for _, uncached := range []*httptest.ResponseRecorder{request(4, path, "editor", tag, header, page), request(4, path+"?extra=1", "reader", tag, header, page), request(4, path, "reader", tag, "X-Phara-Folder-Page-Cache", page)} {
		if uncached.Code != 200 || uncached.Header().Get("ETag") != "" {
			t.Fatal("wrong document policy received validator")
		}
	}
}
