package auth

import (
	"net/http"
	"phara/internal/visualboard"
	"strings"
	"testing"
	"time"
)

const versionPath = "/api/spaces/9/board/versions"

func versionQuery() string { return "?boardId=" + string(fixtureBoardID) + "&generation=2" }
func TestBoardVersionsReadOnlyContract(t *testing.T) {
	mount := func(h http.HandlerFunc) *http.ServeMux {
		m := http.NewServeMux()
		m.HandleFunc("/api/spaces/{space}/board/versions", h)
		return m
	}
	s := &Service{}
	w := testBoardRequest(mount(s.boardVersionsHandler(false)), "GET", versionPath+versionQuery(), "")
	if w.Code != 404 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("default off", w.Code)
	}
	meta := visualboard.NamedVersionMeta{ID: fixtureObjectID, BoardID: fixtureBoardID, Generation: 1, Revision: 1, CreatorID: 73, Name: "<script>literal</script>", CreatedAt: time.Unix(1, 0).UTC(), OmittedGeometry: true}
	snap := visualboard.NamedVersion{Meta: meta, Snapshot: visualboard.NamedVersionSnapshot{Board: visualboard.Board{ID: fixtureBoardID, SpaceID: 9, Schema: 1, Generation: 1, Revision: 1}, Objects: []visualboard.SnapshotObject{{ID: fixtureSecondID, BoardID: fixtureBoardID, Kind: visualboard.Sticky, Revision: 1, Geometry: visualboard.Geometry{Width: 10, Height: 10}}}, Labels: []visualboard.LabelStyle{}, Lines: []visualboard.VersionedLine{}, OmittedGeometry: true}}
	auth := func(http.ResponseWriter, *http.Request) (browserSession, bool) { return browserSession{ID: 73}, true }
	calls := 0
	var fault error
	var corrupt bool
	scope := visualboard.Scope{AccountID: 73, SpaceID: 9}
	list := func(_ *http.Request, got visualboard.Scope, q boardVersionQuery) ([]visualboard.NamedVersionMeta, error) {
		calls++
		if got != scope || q.board != fixtureBoardID || q.generation != 2 || q.version != "" {
			t.Fatal("bad list scope")
		}
		if fault != nil {
			return nil, fault
		}
		if corrupt {
			return []visualboard.NamedVersionMeta{meta, meta}, nil
		}
		return []visualboard.NamedVersionMeta{meta}, nil
	}
	read := func(_ *http.Request, got visualboard.Scope, q boardVersionQuery) (visualboard.NamedVersion, error) {
		calls++
		if got != scope || q.board != fixtureBoardID || q.generation != 2 || q.version != fixtureObjectID {
			t.Fatal("bad read scope")
		}
		if fault != nil {
			return visualboard.NamedVersion{}, fault
		}
		v := snap
		if corrupt {
			v.Snapshot.Board.SpaceID = 5
		}
		return v, nil
	}
	mux := mount(boardVersionsHTTP(true, fixtureOrigin, auth, list, read))
	w = testBoardRequest(mux, "GET", versionPath+versionQuery(), "")
	if w.Code != 200 || strings.Contains(w.Body.String(), "<script>") || !strings.Contains(w.Body.String(), `"kind":"native-geometry"`) || !strings.Contains(w.Body.String(), `"omittedGeometry":true`) {
		t.Fatal(w.Code, w.Body.String())
	}
	detail := versionPath + versionQuery() + "&versionId=" + string(fixtureObjectID)
	w = testBoardRequest(mux, "GET", detail, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"snapshot":`) || strings.Contains(w.Body.String(), "referenceSlot") {
		t.Fatal(w.Code, w.Body.String())
	}
	for _, tc := range []struct {
		method, path, body string
		headers            [][2]string
		code               int
	}{{"POST", versionPath + versionQuery(), "{}", nil, 405}, {"DELETE", detail, "", nil, 405}, {"GET", versionPath + versionQuery() + "&accountId=73", "", nil, 400}, {"GET", versionPath + versionQuery() + "&generation=2", "", nil, 400}, {"GET", versionPath + "?boardId=" + string(fixtureBoardID), "", nil, 400}, {"GET", versionPath + versionQuery() + "&versionId=bad", "", nil, 400}, {"GET", versionPath + versionQuery(), "x", nil, 400}, {"GET", detail, "", [][2]string{{"Origin", "https://foreign.test"}}, 403}, {"GET", detail, "", [][2]string{{"Authorization", "Bearer fake"}}, 401}} {
		n := calls
		w = testBoardRequest(mux, tc.method, tc.path, tc.body, tc.headers...)
		if w.Code != tc.code || calls != n {
			t.Fatal("bad request reached repo", w.Code, tc.code)
		}
	}
	for _, f := range []struct {
		e    error
		code int
	}{{visualboard.ErrForbidden, 404}, {errBoardSession, 401}, {visualboard.ErrConflict, 409}} {
		fault = f.e
		w = testBoardRequest(mux, "GET", detail, "")
		if w.Code != f.code || strings.Contains(w.Body.String(), string(fixtureObjectID)) {
			t.Fatal("non-neutral error", w.Code, w.Body.String())
		}
	}
	fault = nil
	corrupt = true
	for _, p := range []string{detail, versionPath + versionQuery()} {
		w = testBoardRequest(mux, "GET", p, "")
		if w.Code != 500 || strings.Contains(w.Body.String(), string(fixtureObjectID)) {
			t.Fatal("corrupt version accepted", w.Code, w.Body.String())
		}
	}
}
