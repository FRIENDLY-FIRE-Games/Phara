package auth

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"phara/internal/visualboard"
)

const fixtureBoardID visualboard.ID = "10000000-0000-4000-8000-000000000001"
const fixtureObjectID visualboard.ID = "10000000-0000-4000-8000-000000000002"
const fixtureSecondID visualboard.ID = "10000000-0000-4000-8000-000000000003"
const fixtureOrigin = "https://board-fixture.invalid"

func fixtureBoardPage(id visualboard.ID) visualboard.SnapshotPage {
	return visualboard.SnapshotPage{Board: visualboard.Board{ID: fixtureBoardID, SpaceID: 9, Schema: visualboard.SchemaVersion, Generation: 1, Revision: 2}, Access: visualboard.SnapshotAccess{CanComment: true}, Objects: []visualboard.SnapshotObject{{ID: id, BoardID: fixtureBoardID, Kind: visualboard.Reference, Revision: 1, Geometry: visualboard.Geometry{Width: 100, Height: 50}}}}
}
func testBoardRequest(handler http.Handler, method, path, body string, headers ...[2]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	for _, h := range headers {
		r.Header.Add(h[0], h[1])
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w
}
func fixtureMux(h http.HandlerFunc) *http.ServeMux {
	m := http.NewServeMux()
	m.HandleFunc("/api/spaces/{space}/board/snapshot", h)
	return m
}

func TestBoardSnapshotStrictHTTPAndDefaultOff(t *testing.T) {
	const path = "/api/spaces/9/board/snapshot"
	// Real factory default-OFF does not touch the nil service DB.
	disabled := fixtureMux((&Service{}).boardSnapshotHandler(false))
	if w := testBoardRequest(disabled, "GET", path, ""); w.Code != 404 || w.Body.String() != "{\"error\":\"board\"}\n" {
		t.Fatalf("disabled response %d %s", w.Code, w.Body.String())
	}
	authCalls, readCalls := 0, 0
	auth := func(w http.ResponseWriter, _ *http.Request) (browserSession, bool) {
		authCalls++
		return browserSession{ID: 73}, true
	}
	read := func(_ *http.Request, scope visualboard.Scope, req visualboard.SnapshotRequest) (visualboard.SnapshotPage, error) {
		readCalls++
		if scope != (visualboard.Scope{AccountID: 73, SpaceID: 9}) || req != (visualboard.SnapshotRequest{Limit: visualboard.MaxSnapshotPage}) {
			t.Fatalf("wrong scope/request: %+v %+v", scope, req)
		}
		return fixtureBoardPage(fixtureObjectID), nil
	}
	m := fixtureMux(boardSnapshotHTTP(true, fixtureOrigin, auth, read))
	cases := []struct {
		name, method, path, body string
		headers                  [][2]string
		status                   int
	}{
		{name: "HEAD", method: "HEAD", path: path, status: 405},
		{name: "POST", method: "POST", path: path, status: 405},
		{name: "body", method: "GET", path: path, body: "{}", status: 400},
		{name: "zero space", method: "GET", path: "/api/spaces/0/board/snapshot", status: 400},
		{name: "alias space", method: "GET", path: "/api/spaces/09/board/snapshot", status: 400},
		{name: "overflow space", method: "GET", path: "/api/spaces/9007199254740992/board/snapshot", status: 400},
		{name: "cross origin", method: "GET", path: path, headers: [][2]string{{"Origin", "https://other.invalid"}}, status: 403},
		{name: "duplicate origin", method: "GET", path: path, headers: [][2]string{{"Origin", fixtureOrigin}, {"Origin", fixtureOrigin}}, status: 403},
		{name: "bearer not supported", method: "GET", path: path, headers: [][2]string{{"Authorization", "Bearer synthetic"}}, status: 401},
		{name: "foreign account parameter", method: "GET", path: path + "?account=74", status: 400},
		{name: "unknown source expansion", method: "GET", path: path + "?include=references", status: 400},
		{name: "duplicate limit", method: "GET", path: path + "?limit=1&limit=2", status: 400},
		{name: "oversize limit", method: "GET", path: path + "?limit=201", status: 400},
		{name: "empty limit", method: "GET", path: path + "?limit=", status: 400},
		{name: "noncanonical limit", method: "GET", path: path + "?limit=01", status: 400},
		{name: "oversize query", method: "GET", path: path + "?limit=" + strings.Repeat("1", 513), status: 400},
		{name: "partial cursor", method: "GET", path: path + "?revision=0", status: 400},
		{name: "partial cursor missing revision", method: "GET", path: path + "?board=" + string(fixtureBoardID) + "&generation=1&after=" + string(fixtureObjectID), status: 400},
		{name: "malformed board", method: "GET", path: path + "?board=not-uuid&generation=1&revision=2&after=" + string(fixtureObjectID), status: 400},
		{name: "unsafe revision", method: "GET", path: path + "?board=" + string(fixtureBoardID) + "&generation=1&revision=9007199254740992&after=" + string(fixtureObjectID), status: 400},
		{name: "negative revision", method: "GET", path: path + "?board=" + string(fixtureBoardID) + "&generation=1&revision=-1&after=" + string(fixtureObjectID), status: 400},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := testBoardRequest(m, c.method, c.path, c.body, c.headers...)
			if w.Code != c.status {
				t.Fatalf("got %d %s want %d", w.Code, w.Body.String(), c.status)
			}
			if w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("cacheable denial")
			}
			if strings.Contains(w.Body.String(), string(fixtureBoardID)) {
				t.Fatal("denial leaked metadata")
			}
		})
	}
	if authCalls != 0 || readCalls != 0 {
		t.Fatal("invalid request reached auth/repository")
	}
	w := testBoardRequest(m, "GET", path, "", [2]string{"Origin", fixtureOrigin})
	if w.Code != 200 || authCalls != 1 || readCalls != 1 {
		t.Fatalf("valid request failed %d %s", w.Code, w.Body.String())
	}
	if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("unsafe snapshot response headers")
	}
	var page visualboard.SnapshotPage
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil || len(page.Objects) != 1 || page.Objects[0].Kind != visualboard.Reference {
		t.Fatalf("wrong projected shape %s", w.Body.String())
	}
	for _, private := range []string{"referenceSlot", "sourceSpace", "targetId", "sourceKind", "title", "token", "email"} {
		if strings.Contains(w.Body.String(), private) {
			t.Fatalf("unexpected private field %s", private)
		}
	}
}

func TestBoardSnapshotDenialAndPinnedPages(t *testing.T) {
	const path = "/api/spaces/9/board/snapshot"
	auth := func(http.ResponseWriter, *http.Request) (browserSession, bool) { return browserSession{ID: 73}, true }
	readCalled := false
	deniedAuth := func(w http.ResponseWriter, _ *http.Request) (browserSession, bool) {
		invalidCredentials(w)
		return browserSession{}, false
	}
	neverRead := func(*http.Request, visualboard.Scope, visualboard.SnapshotRequest) (visualboard.SnapshotPage, error) {
		readCalled = true
		return fixtureBoardPage(fixtureObjectID), nil
	}
	if w := testBoardRequest(fixtureMux(boardSnapshotHTTP(true, fixtureOrigin, deniedAuth, neverRead)), "GET", path, ""); w.Code != 401 || readCalled {
		t.Fatal("unauthenticated request reached repository")
	}
	for _, c := range []struct {
		err    error
		status int
		body   string
	}{{visualboard.ErrForbidden, 404, "board"}, {errBoardSnapshotSession, 401, "credentials"}, {visualboard.ErrConflict, 409, "board-snapshot-stale"}, {errors.New("PRIVATE-SOURCE-ERROR"), 500, "server"}} {
		m := fixtureMux(boardSnapshotHTTP(true, fixtureOrigin, auth, func(*http.Request, visualboard.Scope, visualboard.SnapshotRequest) (visualboard.SnapshotPage, error) {
			return fixtureBoardPage(fixtureObjectID), c.err
		}))
		w := testBoardRequest(m, "GET", path, "")
		if w.Code != c.status || !strings.Contains(w.Body.String(), c.body) || strings.Contains(w.Body.String(), string(fixtureBoardID)) || strings.Contains(w.Body.String(), "PRIVATE-SOURCE-ERROR") {
			t.Fatalf("bad denied response %d %s", w.Code, w.Body.String())
		}
	}
	called := 0
	m := fixtureMux(boardSnapshotHTTP(true, fixtureOrigin, auth, func(_ *http.Request, scope visualboard.Scope, req visualboard.SnapshotRequest) (visualboard.SnapshotPage, error) {
		called++
		if scope.AccountID != 73 || scope.SpaceID != 9 || req.Limit != 1 {
			t.Fatal("request scope changed")
		}
		if called == 1 {
			p := fixtureBoardPage(fixtureObjectID)
			p.NextAfter = fixtureObjectID
			return p, nil
		}
		if req.BoardID != fixtureBoardID || req.Generation != 1 || req.Revision != 2 || req.After != fixtureObjectID {
			t.Fatalf("pinned cursor changed: %+v", req)
		}
		return fixtureBoardPage(fixtureSecondID), nil
	}))
	w := testBoardRequest(m, "GET", path+"?limit=1", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "nextAfter") {
		t.Fatalf("first page %d %s", w.Code, w.Body.String())
	}
	next := path + "?limit=1&board=" + string(fixtureBoardID) + "&generation=1&revision=2&after=" + string(fixtureObjectID)
	w = testBoardRequest(m, "GET", next, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), string(fixtureSecondID)) || strings.Contains(w.Body.String(), "nextAfter") || called != 2 {
		t.Fatalf("continuation %d %s", w.Code, w.Body.String())
	}
	for name, change := range map[string]func(*visualboard.SnapshotPage){"foreign-board": func(p *visualboard.SnapshotPage) { p.Objects[0].BoardID = fixtureSecondID }, "foreign-space": func(p *visualboard.SnapshotPage) { p.Board.SpaceID++ }, "wrong-revision": func(p *visualboard.SnapshotPage) { p.Board.Revision++ }, "too-many": func(p *visualboard.SnapshotPage) { p.Objects = append(p.Objects, p.Objects[0]) }, "wrong-order": func(p *visualboard.SnapshotPage) { p.Objects[0].ID = fixtureObjectID }} {
		t.Run(name, func(t *testing.T) {
			bad := fixtureBoardPage(fixtureSecondID)
			change(&bad)
			m := fixtureMux(boardSnapshotHTTP(true, fixtureOrigin, auth, func(*http.Request, visualboard.Scope, visualboard.SnapshotRequest) (visualboard.SnapshotPage, error) {
				return bad, nil
			}))
			w := testBoardRequest(m, "GET", next, "")
			if w.Code != 500 || strings.Contains(w.Body.String(), string(fixtureBoardID)) {
				t.Fatalf("invalid repository projection escaped %d %s", w.Code, w.Body.String())
			}
		})
	}
}
