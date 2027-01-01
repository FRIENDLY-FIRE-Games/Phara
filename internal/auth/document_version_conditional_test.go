package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAuthorizedDocumentVersionConditional(t *testing.T) {
	const path = "/api/spaces/2/documents/3/versions/4"
	const header = "X-Phara-Document-Version-Cache"
	page := map[string]any{"version": 4, "body": map[string]string{"type": "doc"}, "title": "published"}
	do := func(route, role, tag, method string, actor int64, opt bool, value any) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, route, nil)
		if opt {
			r.Header.Set(header, "1")
		}
		if tag != "" {
			r.Header.Set("If-None-Match", tag)
		}
		w := httptest.NewRecorder()
		respondAuthorizedDocumentVersion(w, r, actor, 2, 3, 4, role, value)
		return w
	}
	first := do(path, "reader", "", http.MethodGet, 7, true, page)
	tag := first.Header().Get("ETag")
	if first.Code != 200 || !strings.HasPrefix(tag, `"phara-document-version-v1-`) || first.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("missing authorized validator")
	}
	next := do(path, "reader", tag, http.MethodGet, 7, true, page)
	if next.Code != 304 || next.Body.Len() != 0 || next.Header().Get("ETag") != tag {
		t.Fatal("not exact empty 304")
	}
	for _, different := range []*httptest.ResponseRecorder{
		do(path, "reader", tag, http.MethodGet, 8, true, page),
		do(path, "editor", tag, http.MethodGet, 7, true, page),
		do(path, "reader", tag, http.MethodGet, 7, true, map[string]int{"version": 4}),
	} {
		if different.Code != 200 || different.Header().Get("ETag") == tag {
			t.Fatal("foreign tag admitted")
		}
	}
	for _, ordinary := range []*httptest.ResponseRecorder{
		do(path+"?other=1", "reader", tag, http.MethodGet, 7, true, page),
		do("/api/spaces/2/documents/3/versions/5", "reader", tag, http.MethodGet, 7, true, page),
		do(path, "reader", tag, http.MethodHead, 7, true, page),
		do(path, "reader", tag, http.MethodGet, 7, false, page),
		do(path, "manager", tag, http.MethodGet, 7, true, page),
	} {
		if ordinary.Code != 200 || ordinary.Header().Get("ETag") != "" {
			t.Fatal("ineligible route emitted validator")
		}
	}
}
