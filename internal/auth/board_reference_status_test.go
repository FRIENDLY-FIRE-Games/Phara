package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"phara/internal/visualboard"
)

func TestBoardReferenceStatusHTTPContract(t *testing.T) {
	body := `{"boardId":"` + string(fixtureBoardID) + `","generation":1,"boardRevision":2,"objectId":"` + string(fixtureObjectID) + `","objectRevision":1,"sourceVersion":4,"statusId":6}`
	calls := 0
	var fault error
	version := int64(5)
	auth := func(http.ResponseWriter, *http.Request) (browserSession, bool) { return browserSession{ID: 73}, true }
	write := func(_ *http.Request, s visualboard.Scope, q visualboard.TaskStatusRequest) (int64, error) {
		calls++
		if s != (visualboard.Scope{AccountID: 73, SpaceID: 9}) || q.Reference.BoardID != fixtureBoardID || q.Reference.ObjectID != fixtureObjectID || q.Reference.Generation != 1 || q.Reference.BoardRevision != 2 || q.Reference.ObjectRevision != 1 || q.SourceVersion != 4 || q.StatusID != 6 {
			t.Fatal("wrong scope or pins")
		}
		return version, fault
	}
	h := boardReferenceStatusHTTP(true, fixtureOrigin, auth, write)
	req := func(raw string) *http.Request {
		r := httptest.NewRequest("POST", fixtureOrigin+"/api/spaces/9/board/reference/status", strings.NewReader(raw))
		r.SetPathValue("space", "9")
		r.Header.Set("Origin", fixtureOrigin)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Phara-Account", "73")
		return r
	}
	test := func(handler http.HandlerFunc, r *http.Request, want int, reached bool) {
		t.Helper()
		before := calls
		w := httptest.NewRecorder()
		handler(w, r)
		if w.Code != want || (calls != before) != reached || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(w.Code, want, calls-before, w.Body.String())
		}
		if want == 200 && strings.TrimSpace(w.Body.String()) != `{"sourceVersion":5}` {
			t.Fatal("source fields returned", w.Body.String())
		}
	}
	test(h, req(body), 200, true)
	test(boardReferenceStatusHTTP(false, fixtureOrigin, auth, write), req(body), 404, false)
	test((&Service{tasksDisabled: true, origin: fixtureOrigin}).boardReferenceStatusHandler(true), req(body), 404, false)
	for _, raw := range []string{strings.Replace(body, `"statusId":6`, `"statusId":6,"statusId":7`, 1), strings.Replace(body, `"statusId":6`, `"StatusId":6`, 1), strings.Replace(body, `"statusId":6`, `"targetId":6`, 1), strings.Replace(body, `"sourceVersion":4`, `"sourceVersion":0`, 1), strings.Replace(body, `"sourceVersion":4`, `"sourceVersion":9007199254740991`, 1), strings.Replace(body, `"statusId":6`, `"statusId":null`, 1)} {
		test(h, req(raw), 400, false)
	}
	for _, name := range []string{"Origin", "X-Phara-Account"} {
		r := req(body)
		r.Header.Add(name, r.Header.Get(name))
		want := 403
		if name == "X-Phara-Account" {
			want = 401
		}
		test(h, r, want, false)
		r = req(body)
		r.Header.Del(name)
		test(h, r, want, false)
	}
	r := req(body)
	r.Header.Set("Authorization", "Bearer fake")
	test(h, r, 401, false)
	r = req(body)
	r.URL.RawQuery = "task=1"
	test(h, r, 400, false)
	r = req(body)
	r.Method = "GET"
	test(h, r, 405, false)
	for _, pair := range []struct {
		err  error
		code int
	}{{visualboard.ErrForbidden, 404}, {visualboard.ErrConflict, 409}, {visualboard.ErrInvalid, 400}, {errBoardSession, 401}} {
		fault = pair.err
		test(h, req(body), pair.code, true)
	}
	fault = nil
	version = 6
	test(h, req(body), 500, true)
}
