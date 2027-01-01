package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAuthorizedTaskDetailConditional(t *testing.T) {
	const path = "/api/spaces/2/tasks/3"
	const header = "X-Phara-Task-Detail-Cache"
	page := map[string]any{"id": 3, "version": 4, "notificationsMuted": false, "title": "current"}
	do := func(route, role, tag, method string, actor int64, opt bool, value any) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, route, nil)
		if opt {
			r.Header.Set(header, "1")
		}
		if tag != "" {
			r.Header.Set("If-None-Match", tag)
		}
		w := httptest.NewRecorder()
		respondAuthorizedTaskDetail(w, r, actor, 2, 3, role, value)
		return w
	}
	first := do(path, "reader", "", http.MethodGet, 7, true, page)
	tag := first.Header().Get("ETag")
	if first.Code != 200 || !strings.HasPrefix(tag, `"phara-task-detail-v1-`) || first.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("missing authorized validator")
	}
	next := do(path, "reader", tag, http.MethodGet, 7, true, page)
	if next.Code != 304 || next.Body.Len() != 0 || next.Header().Get("ETag") != tag {
		t.Fatal("not exact empty 304")
	}
	// A user's mute, membership, history and reference projection may change
	// independently of the visible task version. Whole DTO digest is mandatory.
	for _, different := range []*httptest.ResponseRecorder{
		do(path, "reader", tag, http.MethodGet, 8, true, page),
		do(path, "editor", tag, http.MethodGet, 7, true, page),
		do(path, "reader", tag, http.MethodGet, 7, true, map[string]any{"id": 3, "version": 4, "notificationsMuted": true, "title": "current"}),
	} {
		if different.Code != 200 || different.Header().Get("ETag") == tag {
			t.Fatal("foreign or changed representation tag admitted")
		}
	}
	for _, ordinary := range []*httptest.ResponseRecorder{
		do(path+"?other=1", "reader", tag, http.MethodGet, 7, true, page),
		do("/api/spaces/2/tasks/4", "reader", tag, http.MethodGet, 7, true, page),
		do(path+"/attachments", "reader", tag, http.MethodGet, 7, true, page),
		do(path, "reader", tag, http.MethodHead, 7, true, page),
		do(path, "reader", tag, http.MethodGet, 7, false, page),
		do(path, "manager", tag, http.MethodGet, 7, true, page),
	} {
		if ordinary.Code != 200 || ordinary.Header().Get("ETag") != "" {
			t.Fatal("ineligible route emitted validator")
		}
	}
}
