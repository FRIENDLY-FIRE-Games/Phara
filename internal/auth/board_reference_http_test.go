package auth

import (
	"net/http"
	"phara/internal/visualboard"
	"strings"
	"testing"
)

func TestBoardReferenceHTTPContract(t *testing.T) {
	path := "/api/spaces/9/board/reference"
	query := "?boardId=" + string(fixtureBoardID) + "&generation=1&boardRevision=2&objectId=" + string(fixtureObjectID) + "&objectRevision=1"
	mount := func(h http.HandlerFunc) *http.ServeMux {
		m := http.NewServeMux()
		m.HandleFunc("/api/spaces/{space}/board/reference", h)
		return m
	}
	s := &Service{}
	w := testBoardRequest(mount(s.boardReferenceHandler(false)), "GET", path+query, "")
	if w.Code != 404 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("default off", w.Code)
	}
	calls := 0
	var fault error
	mode := "task"
	auth := func(http.ResponseWriter, *http.Request) (browserSession, bool) { return browserSession{ID: 73}, true }
	read := func(_ *http.Request, scope visualboard.Scope, q visualboard.ReferenceReadRequest) (visualboard.LinkedReferenceView, error) {
		calls++
		if scope != (visualboard.Scope{AccountID: 73, SpaceID: 9}) || q.BoardID != fixtureBoardID || q.ObjectID != fixtureObjectID || q.Generation != 1 || q.BoardRevision != 2 || q.ObjectRevision != 1 {
			t.Fatal("invalid scope or query", scope, q)
		}
		if fault != nil {
			return visualboard.LinkedReferenceView{}, fault
		}
		v := visualboard.LinkedReferenceView{BoardID: q.BoardID, Generation: q.Generation, BoardRevision: q.BoardRevision, ObjectID: q.ObjectID, ObjectRevision: q.ObjectRevision}
		if mode == "hidden" {
			return v, nil
		}
		v.Available = true
		v.Target = &visualboard.LinkedTarget{Kind: visualboard.TaskSource, SpaceID: 9, TargetID: 19, Title: "<script>literal</script>", Version: 2, Task: &visualboard.LinkedTask{Number: "T-1", Status: "Todo"}}
		if mode == "foreign" {
			v.Target.SpaceID = 10
		}
		return v, nil
	}
	mux := mount(boardReferenceHTTP(true, fixtureOrigin, auth, read))
	w = testBoardRequest(mux, "GET", path+query, "")
	if w.Code != 200 || strings.Contains(w.Body.String(), "<script>") || !strings.Contains(w.Body.String(), `"available":true`) {
		t.Fatal(w.Code, w.Body.String())
	}
	mode = "hidden"
	w = testBoardRequest(mux, "GET", path+query, "")
	if w.Code != 200 || strings.Contains(w.Body.String(), "target") || !strings.Contains(w.Body.String(), `"available":false`) {
		t.Fatal("redaction", w.Code, w.Body.String())
	}
	for _, tc := range []struct {
		method, path, body string
		headers            [][2]string
		code               int
	}{{"GET", path + query + "&targetId=19", "", nil, 400}, {"GET", path + query + "&slot=bad", "", nil, 400}, {"GET", path + query + "&generation=1", "", nil, 400}, {"GET", path + query, "body", nil, 400}, {"GET", path + query, "", [][2]string{{"Origin", "https://foreign.test"}}, 403}, {"GET", path + query, "", [][2]string{{"Authorization", "Bearer fake"}}, 401}, {"POST", path + query, "{}", nil, 405}} {
		n := calls
		w = testBoardRequest(mux, tc.method, tc.path, tc.body, tc.headers...)
		if w.Code != tc.code || calls != n {
			t.Fatal("invalid request reached source", w.Code, tc.code)
		}
	}
	for _, f := range []struct {
		e    error
		code int
	}{{visualboard.ErrForbidden, 404}, {errBoardSession, 401}, {visualboard.ErrConflict, 409}} {
		fault = f.e
		w = testBoardRequest(mux, "GET", path+query, "")
		if w.Code != f.code || strings.Contains(w.Body.String(), "target") {
			t.Fatal("neutral error", w.Code, w.Body.String())
		}
	}
	fault = nil
	mode = "foreign"
	w = testBoardRequest(mux, "GET", path+query, "")
	if w.Code != 500 || strings.Contains(w.Body.String(), "target") {
		t.Fatal("foreign response exposed", w.Code, w.Body.String())
	}
}
