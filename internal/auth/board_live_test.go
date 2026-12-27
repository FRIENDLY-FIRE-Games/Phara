package auth

import (
	"net/http/httptest"
	"testing"

	"phara/internal/visualboard"
)

func TestBoardLiveFactoryDefaultOff(t *testing.T) {
	// No real registration or DB access even when direct synthetic caller mounts
	// the disabled factory. Existing requireAccount is never reached.
	s := &Service{origin: "https://fixture.test"}
	w := httptest.NewRecorder()
	s.boardLiveHandler(false, visualboard.Board{}, nil).ServeHTTP(w, httptest.NewRequest("POST", "https://fixture.test/api/spaces/1/board/live", nil))
	if w.Code != 404 {
		t.Fatal(w.Code)
	}
}
