package auth

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"phara/internal/visualboard"
)

const mutationOpenPath = "/api/spaces/9/board/open"
const mutationOpsPath = "/api/spaces/9/board/ops"
const fixtureClientID = "10000000-0000-4000-8000-000000000010"
const fixtureOpID = "10000000-0000-4000-8000-000000000011"

func fixtureOperationJSON() string {
	return `{"protocol":1,"boardId":"` + string(fixtureBoardID) + `","generation":1,"baseSeq":0,"clientId":"` + fixtureClientID + `","opId":"` + fixtureOpID + `","operations":[{"action":"create","id":"` + string(fixtureObjectID) + `","expectedRevision":0,"kind":"frame","parentId":null,"geometry":{"x":0,"y":0,"width":100,"height":50,"rotation":0}},{"action":"update","id":"` + string(fixtureSecondID) + `","expectedRevision":1,"kind":"sticky","parentId":"` + string(fixtureObjectID) + `","geometry":{"x":5,"y":6,"width":25,"height":20,"rotation":5}}]}`
}
func mutationFixtureMux(open, ops http.HandlerFunc) *http.ServeMux {
	m := http.NewServeMux()
	m.HandleFunc("/api/spaces/{space}/board/open", open)
	m.HandleFunc("/api/spaces/{space}/board/ops", ops)
	return m
}
func mutationHeaders() [][2]string {
	return [][2]string{{"Origin", fixtureOrigin}, {"Content-Type", "application/json"}}
}
func fixtureMutationAck(req visualboard.StructuralRequest) visualboard.StructuralAck {
	result := visualboard.StructuralAck{OpID: req.Operation.OpID, Generation: req.Operation.Generation, Seq: 3}
	for _, c := range req.Changes {
		result.Targets = append(result.Targets, visualboard.TargetResult{ID: c.ID, Revision: c.Expected + 1, Action: c.Action})
	}
	return result
}

func TestBoardMutationDefaultOffStrictCSRFAndAuth(t *testing.T) {
	// Real disabled factory never touches its nil DB or authentication.
	s := &Service{}
	disabled := mutationFixtureMux(s.boardMutationHandler(false, boardOpenAction), s.boardMutationHandler(false, boardApplyAction))
	for _, path := range []string{mutationOpenPath, mutationOpsPath} {
		if w := testBoardRequest(disabled, "POST", path, "{}", mutationHeaders()...); w.Code != 404 || w.Body.String() != "{\"error\":\"board\"}\n" {
			t.Fatalf("default off failed %d %s", w.Code, w.Body.String())
		}
	}
	authCalls, openCalls, applyCalls := 0, 0, 0
	auth := func(http.ResponseWriter, *http.Request) (browserSession, bool) {
		authCalls++
		return browserSession{ID: 73}, true
	}
	open := func(_ *http.Request, scope visualboard.Scope) (visualboard.Board, error) {
		openCalls++
		if scope != (visualboard.Scope{AccountID: 73, SpaceID: 9}) {
			t.Fatalf("wrong scope %+v", scope)
		}
		return fixtureBoardPage(fixtureObjectID).Board, nil
	}
	apply := func(_ *http.Request, scope visualboard.Scope, req visualboard.StructuralRequest) (visualboard.StructuralAck, error) {
		applyCalls++
		if scope != (visualboard.Scope{AccountID: 73, SpaceID: 9}) {
			t.Fatalf("wrong scope %+v", scope)
		}
		return fixtureMutationAck(req), nil
	}
	m := mutationFixtureMux(boardMutationHTTP(true, fixtureOrigin, boardOpenAction, auth, open, apply), boardMutationHTTP(true, fixtureOrigin, boardApplyAction, auth, open, apply))
	for _, c := range []struct {
		name, method, path string
		headers            [][2]string
		status             int
	}{
		{"GET", "GET", mutationOpenPath, mutationHeaders(), 405},
		{"HEAD", "HEAD", mutationOpsPath, mutationHeaders(), 405},
		{"missing origin", "POST", mutationOpenPath, [][2]string{{"Content-Type", "application/json"}}, 403},
		{"wrong origin", "POST", mutationOpsPath, [][2]string{{"Origin", "https://other.invalid"}, {"Content-Type", "application/json"}}, 403},
		{"duplicate origin", "POST", mutationOpsPath, append(mutationHeaders(), [2]string{"Origin", fixtureOrigin}), 403},
		{"authorization", "POST", mutationOpsPath, append(mutationHeaders(), [2]string{"Authorization", "Bearer synthetic"}), 401},
		{"query account", "POST", mutationOpenPath + "?account=74", mutationHeaders(), 400},
		{"query marker", "POST", mutationOpsPath + "?", mutationHeaders(), 400},
		{"noncanonical space", "POST", "/api/spaces/09/board/open", mutationHeaders(), 400},
		{"oversize space", "POST", "/api/spaces/9007199254740992/board/ops", mutationHeaders(), 400},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := testBoardRequest(m, c.method, c.path, "{}", c.headers...)
			if w.Code != c.status || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("got %d %s want %d", w.Code, w.Body.String(), c.status)
			}
		})
	}
	if authCalls != 0 || openCalls != 0 || applyCalls != 0 {
		t.Fatal("invalid CSRF/method/scope reached auth or storage")
	}
	w := testBoardRequest(m, "POST", mutationOpenPath, "{}", mutationHeaders()...)
	if w.Code != 200 || openCalls != 1 || authCalls != 1 || !strings.Contains(w.Body.String(), string(fixtureBoardID)) {
		t.Fatalf("authorized open %d %s", w.Code, w.Body.String())
	}
	w = testBoardRequest(m, "POST", mutationOpsPath, fixtureOperationJSON(), mutationHeaders()...)
	if w.Code != 200 || applyCalls != 1 || authCalls != 2 {
		t.Fatalf("authorized mutation %d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), fixtureOpID) || strings.Contains(w.Body.String(), "requestHash") || strings.Contains(w.Body.String(), "actorId") || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("wrong receipt or headers")
	}
	denied := func(w http.ResponseWriter, _ *http.Request) (browserSession, bool) {
		invalidCredentials(w)
		return browserSession{}, false
	}
	deniedMux := mutationFixtureMux(boardMutationHTTP(true, fixtureOrigin, boardOpenAction, denied, open, apply), boardMutationHTTP(true, fixtureOrigin, boardApplyAction, denied, open, apply))
	w = testBoardRequest(deniedMux, "POST", mutationOpsPath, fixtureOperationJSON(), mutationHeaders()...)
	if w.Code != 401 || applyCalls != 1 {
		t.Fatal("unauthenticated mutation reached storage")
	}
}

func TestBoardMutationStrictBoundedJSON(t *testing.T) {
	auth := func(http.ResponseWriter, *http.Request) (browserSession, bool) { return browserSession{ID: 73}, true }
	calls := 0
	open := func(*http.Request, visualboard.Scope) (visualboard.Board, error) {
		calls++
		return fixtureBoardPage(fixtureObjectID).Board, nil
	}
	apply := func(*http.Request, visualboard.Scope, visualboard.StructuralRequest) (visualboard.StructuralAck, error) {
		calls++
		return visualboard.StructuralAck{}, nil
	}
	m := mutationFixtureMux(boardMutationHTTP(true, fixtureOrigin, boardOpenAction, auth, open, apply), boardMutationHTTP(true, fixtureOrigin, boardApplyAction, auth, open, apply))
	valid := fixtureOperationJSON()
	for name, body := range map[string]string{
		"null": "null", "array": "[]", "missing": "{}", "trailing": valid + "{}", "duplicate key": strings.Replace(valid, `"protocol":1`, `"protocol":1,"protocol":1`, 1), "escaped duplicate": strings.Replace(valid, `"x":0`, `"x":0,"\u0078":0`, 1), "wrong casing": strings.Replace(valid, `"boardId"`, `"BoardId"`, 1), "unknown account": strings.Replace(valid, `"protocol":1`, `"accountId":74,"protocol":1`, 1), "unknown permission": strings.Replace(valid, `"protocol":1`, `"admin":true,"protocol":1`, 1), "raw link": strings.Replace(valid, `"kind":"frame"`, `"kind":"reference","sourceId":1`, 1), "reference kind": strings.Replace(valid, `"kind":"frame"`, `"kind":"reference"`, 1), "raw content": strings.Replace(valid, `"kind":"frame"`, `"kind":"frame","text":"secret"`, 1), "delete": strings.Replace(valid, `"action":"create"`, `"action":"delete"`, 1), "null expected": strings.Replace(valid, `"expectedRevision":0`, `"expectedRevision":null`, 1), "missing zero": strings.Replace(valid, `"baseSeq":0,`, ``, 1), "missing geometry x": strings.Replace(valid, `"x":0,`, ``, 1), "unsafe revision": strings.Replace(valid, `"expectedRevision":1`, `"expectedRevision":9007199254740991`, 1), "unsafe seq": strings.Replace(valid, `"baseSeq":0`, `"baseSeq":9007199254740992`, 1), "self parent": strings.Replace(valid, `"parentId":null`, `"parentId":"`+string(fixtureObjectID)+`"`, 1), "empty parent": strings.Replace(valid, `"parentId":null`, `"parentId":""`, 1), "bad width": strings.Replace(valid, `"width":100`, `"width":0`, 1), "wrong action revision": strings.Replace(valid, `"expectedRevision":0`, `"expectedRevision":1`, 1), "too many": `{"operations":[` + strings.Repeat(`{},`, 200) + `{}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			w := testBoardRequest(m, "POST", mutationOpsPath, body, mutationHeaders()...)
			if w.Code != 400 {
				t.Fatalf("got %d %s", w.Code, w.Body.String())
			}
		})
	}
	for _, body := range []string{"null", "[]", `{"boardId":"` + string(fixtureBoardID) + `"}`, `{"protocol":1,"protocol":1}`} {
		w := testBoardRequest(m, "POST", mutationOpenPath, body, mutationHeaders()...)
		if w.Code != 400 {
			t.Fatalf("open accepted invalid %s: %d", body, w.Code)
		}
	}
	for _, headers := range [][][2]string{{{"Origin", fixtureOrigin}}, {{"Origin", fixtureOrigin}, {"Content-Type", "text/plain"}}, append(mutationHeaders(), [2]string{"Content-Type", "application/json"}), {{"Origin", fixtureOrigin}, {"Content-Type", "application/json; charset=latin-1"}}} {
		w := testBoardRequest(m, "POST", mutationOpsPath, valid, headers...)
		if w.Code != 415 {
			t.Fatalf("unexpected MIME %d %s", w.Code, w.Body.String())
		}
	}
	w := testBoardRequest(m, "POST", mutationOpsPath, strings.Repeat(" ", maxBoardMutationBytes+1), mutationHeaders()...)
	if w.Code != 413 {
		t.Fatalf("oversize not rejected %d", w.Code)
	}
	w = testBoardRequest(m, "POST", mutationOpenPath, strings.Repeat(" ", maxBoardOpenBytes+1), mutationHeaders()...)
	if w.Code != 413 {
		t.Fatalf("oversize open not rejected %d", w.Code)
	}
	// Unknown/chunked length is still bounded by MaxBytesReader.
	r := httptest.NewRequest("POST", mutationOpsPath, strings.NewReader(strings.Repeat(" ", maxBoardMutationBytes+1)))
	r.ContentLength = -1
	for _, h := range mutationHeaders() {
		r.Header.Set(h[0], h[1])
	}
	w = httptest.NewRecorder()
	m.ServeHTTP(w, r)
	if w.Code != 413 {
		t.Fatalf("stream oversize not rejected %d", w.Code)
	}
	if calls != 0 {
		t.Fatal("bad JSON reached storage")
	}
}

func TestBoardMutationReceiptDenialAndRetryContract(t *testing.T) {
	auth := func(http.ResponseWriter, *http.Request) (browserSession, bool) { return browserSession{ID: 73}, true }
	open := func(*http.Request, visualboard.Scope) (visualboard.Board, error) {
		return fixtureBoardPage(fixtureObjectID).Board, nil
	}
	var previous visualboard.StructuralRequest
	calls := 0
	apply := func(_ *http.Request, scope visualboard.Scope, req visualboard.StructuralRequest) (visualboard.StructuralAck, error) {
		calls++
		if scope.AccountID != 73 || scope.SpaceID != 9 || req.Operation.OpID != visualboard.ID(fixtureOpID) || req.Operation.BaseSeq != 0 || len(req.Changes) != 2 || req.Changes[0].Action != visualboard.Created || req.Changes[0].ParentID != "" || req.Changes[1].Expected != 1 || req.Changes[1].ParentID != fixtureObjectID {
			t.Fatalf("wrong typed request %+v", req)
		}
		if calls == 1 {
			previous = req
		} else if !reflect.DeepEqual(previous, req) {
			t.Fatal("retry changed canonical request")
		}
		return fixtureMutationAck(req), nil
	}
	m := mutationFixtureMux(boardMutationHTTP(true, fixtureOrigin, boardOpenAction, auth, open, apply), boardMutationHTTP(true, fixtureOrigin, boardApplyAction, auth, open, apply))
	first := testBoardRequest(m, "POST", mutationOpsPath, fixtureOperationJSON(), mutationHeaders()...)
	second := testBoardRequest(m, "POST", mutationOpsPath, " "+fixtureOperationJSON()+"\n", mutationHeaders()...)
	if first.Code != 200 || second.Code != 200 || first.Body.String() != second.Body.String() || calls != 2 {
		t.Fatalf("receipt replay contract %d %d %s %s", first.Code, second.Code, first.Body.String(), second.Body.String())
	}
	var ack visualboard.StructuralAck
	if err := json.Unmarshal(first.Body.Bytes(), &ack); err != nil || ack.Seq != 3 || ack.Targets[1].Revision != 2 {
		t.Fatal("wrong ack")
	}
	for _, c := range []struct {
		err    error
		status int
		body   string
	}{{visualboard.ErrForbidden, 404, "board"}, {errBoardSession, 401, "credentials"}, {visualboard.ErrConflict, 409, "board-operation-conflict"}, {visualboard.ErrInvalid, 400, "board-request"}, {errors.New("PRIVATE-REPO-ERROR"), 500, "server"}} {
		deniedOpen := func(*http.Request, visualboard.Scope) (visualboard.Board, error) {
			return fixtureBoardPage(fixtureObjectID).Board, c.err
		}
		deniedApply := func(_ *http.Request, _ visualboard.Scope, req visualboard.StructuralRequest) (visualboard.StructuralAck, error) {
			return fixtureMutationAck(req), c.err
		}
		denied := mutationFixtureMux(boardMutationHTTP(true, fixtureOrigin, boardOpenAction, auth, deniedOpen, deniedApply), boardMutationHTTP(true, fixtureOrigin, boardApplyAction, auth, deniedOpen, deniedApply))
		for path, body := range map[string]string{mutationOpenPath: "{}", mutationOpsPath: fixtureOperationJSON()} {
			w := testBoardRequest(denied, "POST", path, body, mutationHeaders()...)
			if w.Code != c.status || !strings.Contains(w.Body.String(), c.body) || strings.Contains(w.Body.String(), string(fixtureBoardID)) || strings.Contains(w.Body.String(), fixtureOpID) || strings.Contains(w.Body.String(), "PRIVATE-REPO-ERROR") {
				t.Fatalf("denial leaked %d %s", w.Code, w.Body.String())
			}
		}
	}
	for name, change := range map[string]func(*visualboard.StructuralAck){"wrong op": func(a *visualboard.StructuralAck) { a.OpID = fixtureSecondID }, "wrong generation": func(a *visualboard.StructuralAck) { a.Generation++ }, "bad seq": func(a *visualboard.StructuralAck) { a.Seq = 0 }, "overflow seq": func(a *visualboard.StructuralAck) { a.Seq = visualboard.MaxWireInteger + 1 }, "wrong target": func(a *visualboard.StructuralAck) { a.Targets[0].ID = fixtureSecondID }, "wrong version": func(a *visualboard.StructuralAck) { a.Targets[0].Revision++ }, "wrong action": func(a *visualboard.StructuralAck) { a.Targets[0].Action = visualboard.Deleted }, "missing target": func(a *visualboard.StructuralAck) { a.Targets = nil }} {
		t.Run(name, func(t *testing.T) {
			bad := func(_ *http.Request, _ visualboard.Scope, req visualboard.StructuralRequest) (visualboard.StructuralAck, error) {
				ack := fixtureMutationAck(req)
				change(&ack)
				return ack, nil
			}
			handler := mutationFixtureMux(boardMutationHTTP(true, fixtureOrigin, boardOpenAction, auth, open, bad), boardMutationHTTP(true, fixtureOrigin, boardApplyAction, auth, open, bad))
			w := testBoardRequest(handler, "POST", mutationOpsPath, fixtureOperationJSON(), mutationHeaders()...)
			if w.Code != 500 || strings.Contains(w.Body.String(), fixtureOpID) {
				t.Fatalf("invalid ack escaped %d %s", w.Code, w.Body.String())
			}
		})
	}
}
