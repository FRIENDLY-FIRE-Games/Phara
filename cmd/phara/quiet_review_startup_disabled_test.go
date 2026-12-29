//go:build !phara_quiet_hours_fixture

package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestQuietReviewStartupOrdinaryBuildIsInert(t *testing.T) {
	t.Setenv("PHARA_TEST_QUIET_STARTUP", "1")
	mux := http.NewServeMux()
	if e := registerQuietReviewStartup(t.Context(), nil, mux); e != nil {
		t.Fatal(e)
	}
	for _, x := range []struct{ method, path string }{
		{"GET", "/api/auth/admin/notification-quiet-hours-default"},
		{"POST", "/api/auth/admin/draft/quiet-hours-mandatory/prepare"},
		{"POST", "/api/auth/admin/draft/quiet-hours-mandatory/apply"},
		{"GET", "/fixture/quiet-startup-activity"},
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(x.method, x.path, nil))
		if w.Code != 404 {
			t.Fatal("ordinary build enabled an isolated candidate")
		}
	}
}
