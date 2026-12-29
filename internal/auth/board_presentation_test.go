package auth

import (
	"net/http"
	"phara/internal/visualboard"
	"testing"
)

func TestBoardPresentationHTTP(t *testing.T) {
	path := "/api/spaces/9/board/snapshot"
	query := "?boardId=" + string(fixtureBoardID) + "&generation=1&revision=2&kind=labels&limit=1"
	if w := testBoardRequest(fixtureMux((&Service{}).boardPresentationHandler(false)), http.MethodGet, path+query, ""); w.Code != 404 {
		t.Fatal(w.Code)
	}
	calls := 0
	var deny bool
	handler := fixtureMux(boardPresentationHTTP(true, fixtureOrigin, func(http.ResponseWriter, *http.Request) (browserSession, bool) { return browserSession{ID: 73}, true }, func(_ *http.Request, s visualboard.Scope, q visualboard.PresentationPageRequest) (visualboard.PresentationPage, error) {
		calls++
		if s.AccountID != 73 || s.SpaceID != 9 || q.BoardID != fixtureBoardID || q.Generation != 1 || q.Revision != 2 || q.Kind != "labels" || q.Limit != 1 {
			t.Fatal(s, q)
		}
		if deny {
			return visualboard.PresentationPage{}, visualboard.ErrForbidden
		}
		return visualboard.PresentationPage{Board: fixtureBoardPage(fixtureObjectID).Board, Kind: q.Kind, Labels: []visualboard.LabelStyle{{ObjectID: fixtureObjectID, Label: "literal <img>", Color: visualboard.Sky}}, Lines: []visualboard.VersionedLine{}}, nil
	}))
	for _, bad := range []string{"", "?boardId=" + string(fixtureBoardID) + "&generation=1&kind=labels", query + "&revision=2", query + "&sourceId=3", query + "&after=invalid"} {
		if w := testBoardRequest(handler, "GET", path+bad, ""); w.Code != 400 {
			t.Fatalf("invalid query response %d", w.Code)
		}
	}
	if w := testBoardRequest(handler, "GET", path+query, "", [2]string{"Origin", "https://foreign.invalid"}); w.Code != 403 {
		t.Fatal(w.Code)
	}
	if calls != 0 {
		t.Fatal("invalid request reached read")
	}
	if w := testBoardRequest(handler, "GET", path+query, ""); w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(w.Code, w.Body.String())
	}
	deny = true
	if w := testBoardRequest(handler, "GET", path+query, ""); w.Code != 404 || w.Body.String() != "{\"error\":\"board\"}\n" {
		t.Fatal(w.Code, w.Body.String())
	}
}
