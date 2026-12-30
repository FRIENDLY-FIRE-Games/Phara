package auth

import (
	"net/http/httptest"
	"phara/internal/visualboard"
	"testing"
)

func TestBoardPolicyDraftWire(t *testing.T) {
	b := true
	f := false
	n := int64(0)
	q, e := (boardPolicyWire{&n, &b, &b, &b, &f, &b}).domain()
	if e != nil || q.AllowEdit || !q.AllowComment {
		t.Fatal(q, e)
	}
	_, e = (boardPolicyWire{&n, &f, &f, &b, &f, &b}).domain()
	if e != visualboard.ErrInvalid {
		t.Fatal(e)
	}
	_, e = (boardPolicyWire{&n, &b, &b, &b, &f, nil}).domain()
	if e != visualboard.ErrInvalid {
		t.Fatal(e)
	}
	w := httptest.NewRecorder()
	(&Service{}).boardPolicyHandler(false)(w, httptest.NewRequest("GET", "/fixture", nil))
	if w.Code != 404 {
		t.Fatal(w.Code)
	}
}
