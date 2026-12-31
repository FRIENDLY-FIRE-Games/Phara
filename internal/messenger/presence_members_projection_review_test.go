package messenger

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"phara/internal/presence"
	"testing"
)

func TestMembersPresencePublicScopeAndAbsentProvider(t *testing.T) {
	s := Server{}
	mux := http.NewServeMux()
	mux.HandleFunc(membersPresenceReviewPattern, s.membersPresenceReviewHTTP(presence.DirectKeys{}, "", nil))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/messenger/v1/channels/10000000-0000-4000-8000-000000000001/members-presence-review", nil))
	if w.Code != 404 {
		t.Fatal(w.Code)
	}
	result := visibleMemberPresence([]presence.MembersPresenceEntry{{Account: 7, Membership: 21, Status: presence.Online}, {Account: 8, Membership: 22, Status: presence.Offline}, {Account: 9, Membership: 23}}, map[int64]Person{7: {AccountID: 7}, 9: {AccountID: 9}, 10: {AccountID: 10}})
	if len(result) != 2 || result[0].AccountID != 7 || result[1].AccountID != 9 || result[1].Status != "" {
		t.Fatal("hidden identity or fake status")
	}
	raw, _ := json.Marshal(result)
	if bytes.Contains(raw, []byte("membership")) || bytes.Contains(raw, []byte("lastConfirmedOnline")) {
		t.Fatal("private fields leaked")
	}
}
