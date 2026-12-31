package auth

import (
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
