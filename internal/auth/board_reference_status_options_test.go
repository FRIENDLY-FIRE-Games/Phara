package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"phara/internal/visualboard"
)

func TestBoardReferenceStatusOptionsHTTPContract(t *testing.T) {
	query := "boardId=" + string(fixtureBoardID) + "&generation=1&boardRevision=2&objectId=" + string(fixtureObjectID) + "&objectRevision=1&sourceVersion=4"
	calls := 0
	var fault error
	bad := false
	auth := func(http.ResponseWriter, *http.Request) (browserSession, bool) { return browserSession{ID: 73}, true }
	read := func(_ *http.Request, s visualboard.Scope, q visualboard.TaskStatusOptionsRequest) (visualboard.TaskStatusOptions, error) {
		calls++
		if s != (visualboard.Scope{AccountID: 73, SpaceID: 9}) || q.SourceVersion != 4 || q.Reference.BoardID != fixtureBoardID {
			t.Fatal("wrong scope")
		}
		if fault != nil {
			return visualboard.TaskStatusOptions{}, fault
		}
		result := visualboard.TaskStatusOptions{BoardID: q.Reference.BoardID, Generation: q.Reference.Generation, BoardRevision: q.Reference.BoardRevision, ObjectID: q.Reference.ObjectID, ObjectRevision: q.Reference.ObjectRevision, SourceVersion: 4, Options: []visualboard.TaskStatusOption{{ID: 6, Name: "<literal>"}}}
		if bad {
			result.SourceVersion++
		}
		return result, nil
	}
	h := boardReferenceStatusOptionsHTTP(true, fixtureOrigin, auth, read)
	req := func(q string) *http.Request {
		r := httptest.NewRequest("GET", fixtureOrigin+"/api/spaces/9/board/reference/status-options?"+q, nil)
		r.SetPathValue("space", "9")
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
		if strings.Contains(w.Body.String(), "<literal>") || strings.Contains(w.Body.String(), "targetId") {
			t.Fatal("unsafe projection")
		}
	}
	test(h, req(query), 200, true)
	test(boardReferenceStatusOptionsHTTP(false, fixtureOrigin, auth, read), req(query), 404, false)
	for _, q := range []string{query + "&targetId=3", query + "&sourceVersion=4", strings.Replace(query, "sourceVersion=4", "sourceVersion=0", 1), strings.Replace(query, "sourceVersion=4", "sourceVersion=9007199254740991", 1), strings.Replace(query, "sourceVersion=4", "SourceVersion=4", 1)} {
		test(h, req(q), 400, false)
	}
	r := req(query)
	r.Header.Del("X-Phara-Account")
	test(h, r, 401, false)
	r = req(query)
	r.Header.Set("Origin", "https://foreign.test")
	test(h, r, 403, false)
	r = req(query)
	r.Header.Set("Authorization", "Bearer fake")
	test(h, r, 401, false)
	r = req(query)
	r.Method = "POST"
	test(h, r, 405, false)
	for _, pair := range []struct {
		err  error
		code int
	}{{visualboard.ErrForbidden, 404}, {visualboard.ErrConflict, 409}, {errBoardSession, 401}} {
		fault = pair.err
		test(h, req(query), pair.code, true)
	}
	fault = nil
	bad = true
	test(h, req(query), 500, true)
}
