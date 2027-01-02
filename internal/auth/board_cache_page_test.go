package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"phara/internal/visualboard"
)

func TestBoardCacheBundleCurrentConditional(t *testing.T) {
	const path = "/api/spaces/9/board/cache-snapshot"
	actor := int64(73)
	revision := int64(2)
	denied, large, mixed := false, false, false
	reads := 0
	auth := func(w http.ResponseWriter, r *http.Request) (browserSession, bool) {
		return browserSession{ID: actor}, true
	}
	read := func(_ *http.Request, scope visualboard.Scope, q visualboard.SnapshotRequest) (visualboard.SnapshotPage, error) {
		reads++
		if denied {
			return visualboard.SnapshotPage{}, visualboard.ErrForbidden
		}
		if scope.AccountID != actor || scope.SpaceID != 9 || q != (visualboard.SnapshotRequest{Limit: 200}) {
			t.Fatal("wrong scope or selector")
		}
		p := fixtureBoardPage(fixtureObjectID)
		p.Board.Revision = revision
		if mixed && reads%2 == 0 {
			p.Board.Revision++
		}
		if large {
			p.NextAfter = fixtureObjectID
		}
		return p, nil
	}
	present := func(_ *http.Request, scope visualboard.Scope, q visualboard.PresentationPageRequest) (visualboard.PresentationPage, error) {
		if scope.AccountID != actor || scope.SpaceID != 9 || q.BoardID != fixtureBoardID || q.Generation != 1 || q.Revision != revision || q.Limit != 32 {
			t.Fatal("wrong pinned presentation")
		}
		p := visualboard.PresentationPage{Board: fixtureBoardPage(fixtureObjectID).Board, Kind: q.Kind, Labels: []visualboard.LabelStyle{}, Lines: []visualboard.VersionedLine{}}
		p.Board.Revision = revision
		return p, nil
	}
	m := http.NewServeMux()
	m.HandleFunc("GET /api/spaces/{space}/board/cache-snapshot", boardCacheHTTP(fixtureOrigin, auth, read, present))
	call := func(tag string) *httptest.ResponseRecorder {
		h := [][2]string{{"X-Phara-Board-Page-Cache", "1"}}
		if tag != "" {
			h = append(h, [2]string{"If-None-Match", tag})
		}
		return testBoardRequest(m, "GET", path, "", h...)
	}
	first := call("")
	tag := first.Header().Get("ETag")
	if first.Code != 200 || tag == "" || first.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(first.Code, tag)
	}
	if w := call(tag); w.Code != 304 || w.Body.Len() != 0 || reads != 4 {
		t.Fatal("unchanged requires fresh reads", w.Code, reads)
	}
	revision++
	changed := call(tag)
	if changed.Code != 200 || changed.Header().Get("ETag") == tag {
		t.Fatal("revision stale")
	}
	tag = changed.Header().Get("ETag")
	actor++
	if w := call(tag); w.Code != 200 || w.Header().Get("ETag") == tag {
		t.Fatal("foreign account reused")
	}
	actor--
	denied = true
	if w := call(tag); w.Code != 404 || w.Header().Get("ETag") != "" {
		t.Fatal("revoked admitted")
	}
	denied = false
	large = true
	if w := call(tag); w.Code != 409 || w.Header().Get("ETag") != "" {
		t.Fatal("incomplete scene admitted")
	}
	large = false
	reads = 0
	mixed = true
	if w := call(tag); w.Code != 409 || w.Header().Get("ETag") != "" {
		t.Fatal("mixed revision admitted")
	}
	mixed = false
	if w := testBoardRequest(m, "GET", path+"?limit=1", "", [2]string{"X-Phara-Board-Page-Cache", "1"}); w.Code != 404 {
		t.Fatal("arbitrary query accepted")
	}
	if w := testBoardRequest(m, "GET", path, "", [2]string{"X-Phara-Board-Page-Cache", "1"}, [2]string{"Origin", "https://other.invalid"}); w.Code != 404 {
		t.Fatal("foreign origin accepted")
	}
}
