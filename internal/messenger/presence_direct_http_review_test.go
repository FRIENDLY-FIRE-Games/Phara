package messenger

import (
	"net/http"
	"net/http/httptest"
	"phara/internal/presence"
	"testing"
)

func TestDirectPresenceReviewHTTPAbsentProvider(t *testing.T) {
	s := Server{}
	mux := http.NewServeMux()
	mux.HandleFunc(directPresenceReviewPattern, s.directPresenceReviewHTTP(presence.DirectKeys{}, "", nil))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/messenger/v1/channels/10000000-0000-4000-8000-000000000001/presence-review", nil))
	if w.Code != 404 {
		t.Fatal(w.Code)
	}
}
