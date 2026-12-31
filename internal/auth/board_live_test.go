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
	for _, enabled := range []bool{false, true} {
		w = httptest.NewRecorder()
		s.boardRuntimeLiveHandler(enabled, nil).ServeHTTP(w, httptest.NewRequest("POST", "https://fixture.test/api/spaces/1/board/live", nil))
		if w.Code != 404 {
			t.Fatal(w.Code)
		}
	}
}

func TestOrdinaryBoardLeafFeatureAdmission(t *testing.T) {
	if got := ordinaryBoardLeafFeatures(false); got != (boardLeafFeatures{}) {
		t.Fatalf("disabled live runtime advertised leaf operations: %+v", got)
	}
	want := boardLeafFeatures{ChildCreate: true, Reparent: true, Group: true, Ungroup: true, Inverse: true}
	if got := ordinaryBoardLeafFeatures(true); got != want {
		t.Fatalf("reviewed live leaf operation mismatch: %+v", got)
	}
	// No runtime authority means no ordinary route even when enabled requested.
	s := &Service{origin: "https://fixture.test"}
	w := httptest.NewRecorder()
	s.boardRuntimeLiveHandler(true, nil).ServeHTTP(w, httptest.NewRequest("POST", "https://fixture.test/api/spaces/1/board/live", nil))
	if w.Code != 404 {
		t.Fatal(w.Code)
	}
}
