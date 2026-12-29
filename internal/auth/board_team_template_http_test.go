package auth

import (
	"net/http"
	"net/http/httptest"
	"phara/internal/visualboard"
	"strings"
	"testing"
)

func TestBoardTeamTemplateHTTPDraft(t *testing.T) {
	base := "boardId=" + string(fixtureBoardID) + "&generation=1&teamId=1"
	if _, ok := parseBoardTeamQuery(base, false); !ok {
		t.Fatal("valid catalog rejected")
	}
	for _, bad := range []string{base + "&teamId=1", base + "&accountId=7", base + "&templateId=" + string(fixtureObjectID), base + "&unknown=1"} {
		if _, ok := parseBoardTeamQuery(bad, false); ok {
			t.Fatal("bad catalog query accepted")
		}
	}
	if _, ok := parseBoardTeamQuery(base+"&templateId="+string(fixtureObjectID), true); !ok {
		t.Fatal("valid read rejected")
	}
	for _, action := range []boardTeamAction{teamCatalog, teamRead, teamTransfer, teamWithdraw} {
		w := httptest.NewRecorder()
		(&Service{}).boardTeamTemplateHandler(false, action)(w, httptest.NewRequest(http.MethodGet, "/fixture", nil))
		if w.Code != 404 {
			t.Fatal(w.Code)
		}
	}
	q := visualboard.TeamTemplateTransfer{Operation: visualboard.OperationIdentity{OpID: fixtureBoardID, Generation: 1, BaseSeq: 2}, FreshIDs: []visualboard.ID{fixtureObjectID}}
	ack := visualboard.StructuralAck{OpID: fixtureBoardID, Generation: 1, Seq: 3, Targets: []visualboard.TargetResult{{ID: fixtureObjectID, Revision: 1, Action: visualboard.Created}}}
	if !validTeamTransferAck(ack, q) {
		t.Fatal("valid receipt rejected")
	}
	ack.Targets[0].ID = fixtureBoardID
	if validTeamTransferAck(ack, q) {
		t.Fatal("wrong receipt accepted")
	}
	// Decode strict duplicate/unknown fields through shared bounded scanner.
	for _, raw := range []string{`{"teamId":1,"teamId":2}`, `{"sourceId":1}`} {
		r := httptest.NewRequest("POST", "/fixture", strings.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		var wire boardTeamTransferWire
		if readBoardTypedJSON(w, r, &wire, 16<<10, teamTransferKeys) || w.Code != 400 {
			t.Fatal("bad wire accepted", w.Code)
		}
	}
}
