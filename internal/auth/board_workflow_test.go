package auth

import (
	"encoding/json"
	"net/http"
	"phara/internal/visualboard"
	"testing"
)

func TestBoardWorkflowStrictReceipt(t *testing.T) {
	path := "/api/spaces/9/board/snapshot"
	if w := testBoardRequest(fixtureMux((&Service{}).boardWorkflowHandler(false)), http.MethodPost, path, "{}"); w.Code != 404 {
		t.Fatal(w.Code)
	}
	id := func(s string) visualboard.ID { return visualboard.ID("10000000-0000-4000-8000-000000000" + s) }
	body := map[string]any{"template": "workflow-v1", "protocol": 1, "boardId": fixtureBoardID, "generation": 1, "baseSeq": 2, "clientId": id("710"), "opId": id("711"), "x": 300, "y": 300, "frameId": id("712"), "firstId": id("713"), "secondId": id("714"), "arrowId": id("715")}
	send := func(h http.Handler, b map[string]any) *httpResponse {
		raw, _ := json.Marshal(b)
		w := testBoardRequest(h, "POST", path, string(raw), [2]string{"Origin", fixtureOrigin}, [2]string{"Content-Type", "application/json"})
		return &httpResponse{w.Code, w.Body.String()}
	}
	calls := 0
	badReceipt := false
	m := fixtureMux(boardWorkflowHTTP(true, fixtureOrigin, func(http.ResponseWriter, *http.Request) (browserSession, bool) { return browserSession{ID: 73}, true }, func(_ *http.Request, s visualboard.Scope, q visualboard.WorkflowTemplateRequest) (visualboard.StructuralAck, error) {
		calls++
		if s.AccountID != 73 || s.SpaceID != 9 || q.Operation.BaseSeq != 2 || q.FrameID != id("712") || q.X != 300 {
			t.Fatal(s, q)
		}
		targets := []visualboard.TargetResult{}
		for _, id := range []visualboard.ID{q.FrameID, q.FirstID, q.SecondID, q.ArrowID} {
			targets = append(targets, visualboard.TargetResult{ID: id, Revision: 1, Action: visualboard.Created})
		}
		if badReceipt {
			targets = targets[:3]
		}
		return visualboard.StructuralAck{OpID: q.Operation.OpID, Generation: 1, Seq: 3, Targets: targets}, nil
	}))
	for key, bad := range map[string]any{"template": "arbitrary", "sourceId": 7, "arrowId": id("712"), "baseSeq": -1, "x": "300"} {
		copy := map[string]any{}
		for k, v := range body {
			copy[k] = v
		}
		copy[key] = bad
		if w := send(m, copy); w.code != 400 {
			t.Fatalf("bad %s accepted %d", key, w.code)
		}
	}
	if calls != 0 {
		t.Fatal("invalid request reached writer")
	}
	if w := send(m, body); w.code != 200 {
		t.Fatal(w.code, w.body)
	}
	badReceipt = true
	if w := send(m, body); w.code != 500 {
		t.Fatal(w.code)
	}
}

type httpResponse struct {
	code int
	body string
}
