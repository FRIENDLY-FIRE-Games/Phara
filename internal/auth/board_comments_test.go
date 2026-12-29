package auth

import (
	"encoding/json"
	"errors"
	"net/http"
	"phara/internal/visualboard"
	"strings"
	"testing"
	"time"
)

const commentPath = "/api/spaces/9/board/comments"

func commentQuery() string { return "?boardId=" + string(fixtureBoardID) + "&generation=1" }
func commentJSON() string {
	return `{"boardId":"` + string(fixtureBoardID) + `","generation":1,"opId":"` + fixtureOpID + `","threadId":"` + string(fixtureObjectID) + `","action":"create","expectedRevision":0,"anchor":{"point":{"x":0,"y":-5}},"body":"<script>literal</script>"}`
}
func commentMux(h http.HandlerFunc) *http.ServeMux {
	m := http.NewServeMux()
	m.HandleFunc("/api/spaces/{space}/board/comments", h)
	return m
}
func TestBoardCommentHTTPContract(t *testing.T) {
	s := &Service{}
	off := commentMux(s.boardCommentsHandler(false))
	if w := testBoardRequest(off, "GET", commentPath+commentQuery(), ""); w.Code != 404 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("default off", w.Code)
	}
	authCalls, reads, writes := 0, 0, 0
	var fault error
	var corrupt bool
	auth := func(http.ResponseWriter, *http.Request) (browserSession, bool) {
		authCalls++
		return browserSession{ID: 73}, true
	}
	scope := visualboard.Scope{AccountID: 73, SpaceID: 9}
	read := func(_ *http.Request, got visualboard.Scope, q visualboard.CommentReadRequest) (visualboard.CommentPage, error) {
		reads++
		if got != scope || q.BoardID != fixtureBoardID || q.Generation != 1 {
			t.Fatal("scope", got, q)
		}
		if fault != nil {
			return visualboard.CommentPage{}, fault
		}
		p := visualboard.CommentPage{Seq: 2, CanComment: true}
		if q.ThreadID == "" {
			p.Threads = []visualboard.CommentThread{{ID: fixtureObjectID, CreatorID: 73, Anchor: &visualboard.CommentAnchor{Point: &visualboard.CommentPoint{X: 1, Y: 2}}, Revision: 2, CanResolve: true}}
		} else {
			p.Messages = []visualboard.CommentMessage{{Seq: 1, ActorID: 73, Body: "<script>literal</script>", CreatedAt: time.Unix(1, 0).UTC()}}
		}
		if corrupt {
			p.Seq = 0
		}
		return p, nil
	}
	apply := func(_ *http.Request, got visualboard.Scope, q visualboard.CommentRequest) (visualboard.CommentReceipt, error) {
		writes++
		if got != scope || q.BoardID != fixtureBoardID || q.ThreadID != fixtureObjectID || q.Anchor.Point.Y != -5 || q.Body != "<script>literal</script>" {
			t.Fatal("scope/request", got, q)
		}
		if fault != nil {
			return visualboard.CommentReceipt{}, fault
		}
		a := visualboard.CommentReceipt{Seq: 1, ThreadID: q.ThreadID, Revision: 1, Action: q.Action}
		if corrupt {
			a.ThreadID = fixtureSecondID
		}
		return a, nil
	}
	mux := commentMux(boardCommentsHTTP(true, fixtureOrigin, auth, read, apply))
	w := testBoardRequest(mux, "GET", commentPath+commentQuery(), "")
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(w.Body.String(), `"canComment":true`) || !strings.Contains(w.Body.String(), `"canResolve":true`) {
		t.Fatal(w.Code, w.Body.String())
	}
	w = testBoardRequest(mux, "GET", commentPath+commentQuery()+"&threadId="+string(fixtureObjectID), "")
	if w.Code != 200 || strings.Contains(w.Body.String(), "<script>") {
		t.Fatal("unsafe JSON", w.Code, w.Body.String())
	}
	var payload struct {
		Messages []visualboard.CommentMessage `json:"messages"`
	}
	if json.Unmarshal(w.Body.Bytes(), &payload) != nil || len(payload.Messages) != 1 || payload.Messages[0].Body != "<script>literal</script>" {
		t.Fatal("literal round trip")
	}
	w = testBoardRequest(mux, "POST", commentPath, commentJSON(), mutationHeaders()...)
	if w.Code != 200 || !strings.Contains(w.Body.String(), fixtureOpID) || !strings.Contains(w.Body.String(), `"revision":1`) {
		t.Fatal(w.Code, w.Body.String())
	}
	for _, tc := range []struct {
		method, path, body string
		headers            [][2]string
		code               int
	}{{"GET", commentPath + commentQuery() + "&accountId=99", "", nil, 400}, {"GET", commentPath + commentQuery() + "&generation=1", "", nil, 400}, {"GET", commentPath + commentQuery() + "&after=" + string(fixtureObjectID), "", nil, 400}, {"GET", commentPath + commentQuery() + "&threadId=" + string(fixtureObjectID) + "&commentSeq=1&afterSeq=2", "", nil, 400}, {"GET", commentPath + commentQuery(), "", [][2]string{{"Origin", "https://foreign.test"}}, 403}, {"GET", commentPath + commentQuery(), "", [][2]string{{"Authorization", "Bearer fake"}}, 401}, {"POST", commentPath, commentJSON(), [][2]string{{"Content-Type", "application/json"}}, 403}, {"POST", commentPath, commentJSON(), [][2]string{{"Origin", fixtureOrigin}, {"Origin", fixtureOrigin}, {"Content-Type", "application/json"}}, 403}, {"POST", commentPath, commentJSON(), [][2]string{{"Origin", fixtureOrigin}, {"Content-Type", "text/plain"}}, 415}, {"POST", commentPath + "?accountId=99", commentJSON(), mutationHeaders(), 400}, {"POST", commentPath, strings.Replace(commentJSON(), `"generation":1`, `"generation":1,"gen\u0065ration":1`, 1), mutationHeaders(), 400}, {"POST", commentPath, strings.Replace(commentJSON(), `"generation":1`, `"Generation":1`, 1), mutationHeaders(), 400}, {"POST", commentPath, strings.Replace(commentJSON(), `"x":0,`, "", 1), mutationHeaders(), 400}, {"POST", commentPath, strings.Replace(commentJSON(), `"body":`, `"accountId":73,"body":`, 1), mutationHeaders(), 400}, {"POST", commentPath, strings.Repeat("x", 16385), mutationHeaders(), 413}} {
		before := reads + writes
		w = testBoardRequest(mux, tc.method, tc.path, tc.body, tc.headers...)
		if w.Code != tc.code || reads+writes != before {
			t.Fatalf("invalid request reached repo: %d want %d response %s", w.Code, tc.code, w.Body.String())
		}
	}
	for _, e := range []struct {
		err    error
		status int
	}{{visualboard.ErrForbidden, 404}, {errBoardSession, 401}, {visualboard.ErrConflict, 409}, {errors.New("private storage failure"), 500}} {
		fault = e.err
		for _, method := range []string{"GET", "POST"} {
			path, body, h := commentPath+commentQuery(), "", [][2]string(nil)
			if method == "POST" {
				path, body, h = commentPath, commentJSON(), mutationHeaders()
			}
			w = testBoardRequest(mux, method, path, body, h...)
			if w.Code != e.status || strings.Contains(w.Body.String(), "private storage") || strings.Contains(w.Body.String(), string(fixtureObjectID)) {
				t.Fatal("neutral failure", w.Code, w.Body.String())
			}
		}
	}
	fault = nil
	corrupt = true
	w = testBoardRequest(mux, "GET", commentPath+commentQuery(), "")
	if w.Code != 500 {
		t.Fatal("invalid page accepted", w.Code)
	}
	w = testBoardRequest(mux, "POST", commentPath, commentJSON(), mutationHeaders()...)
	if w.Code != 500 {
		t.Fatal("invalid receipt accepted", w.Code)
	}
	if authCalls == 0 {
		t.Fatal("no auth")
	}
}
