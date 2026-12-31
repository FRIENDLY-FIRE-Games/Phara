package messenger

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"phara/internal/platform"
)

func TestChannelPreferenceReviewProofAndCAS(t *testing.T) {
	scope := "00000000-0000-4000-8000-000000000001"
	session := "00000000-0000-4000-8000-000000000002"
	channel := "00000000-0000-4000-8000-000000000003"
	cap := platform.Capability{ServerScope: scope, Subject: 7, SessionID: session, SessionEpoch: 1}
	key := channelPreferenceReviewKey(make([]byte, 32))
	proof := channelPreferenceReviewProof(key, cap, 21, channel)
	if len(proof) != 43 || channelPreferenceReviewMatches(proof, channelPreferenceReviewProof(key, cap, 22, channel)) {
		t.Fatal("rejoin proof reused")
	}
	for _, other := range []platform.Capability{{ServerScope: scope, Subject: 8, SessionID: session, SessionEpoch: 1}, {ServerScope: scope, Subject: 7, SessionID: session, SessionEpoch: 2}, {ServerScope: channel, Subject: 7, SessionID: session, SessionEpoch: 1}, {ServerScope: scope, Subject: 7, SessionID: channel, SessionEpoch: 1}} {
		if channelPreferenceReviewMatches(proof, channelPreferenceReviewProof(key, other, 21, channel)) {
			t.Fatal("cross-scope proof")
		}
	}
	if channelPreferenceReviewMatches(proof, channelPreferenceReviewProof(key, cap, 21, scope)) {
		t.Fatal("cross-channel proof")
	}
	yes, no := true, false
	zero, one := int64(0), int64(1)
	current := channelPreferenceReviewValue{AccountID: 7, ServerScope: scope, ChannelID: channel, MembershipProof: proof}
	next, changed, e := channelPreferenceReviewChange(current, channelPreferenceReviewInput{MembershipProof: proof, Version: &zero, Favorite: &yes})
	if e != nil || !changed || !next.Favorite || next.Version != 1 || next.MuteRequested {
		t.Fatal("favorite CAS", next, e)
	}
	if _, _, e = channelPreferenceReviewChange(next, channelPreferenceReviewInput{MembershipProof: proof, Version: &zero, Favorite: &no}); !errors.Is(e, errChannelConflict) {
		t.Fatal("stale version", e)
	}
	if _, _, e = channelPreferenceReviewChange(next, channelPreferenceReviewInput{MembershipProof: proof, Version: &one, MuteRequested: &yes}); !errors.Is(e, errChannelForbidden) {
		t.Fatal("unimplemented mute rejected", e)
	}
	if same, changed, e := channelPreferenceReviewChange(next, channelPreferenceReviewInput{MembershipProof: proof, Version: &one, Favorite: &yes}); e != nil || changed || same != next {
		t.Fatal("no-op CAS")
	}
	if reverted, changed, e := channelPreferenceReviewChange(next, channelPreferenceReviewInput{MembershipProof: proof, Version: &one, Favorite: &no}); e != nil || !changed || reverted.Version != 2 || reverted.Favorite {
		t.Fatal("version ABA")
	}
}

func TestChannelFavoriteDormantRouteAbsent(t *testing.T) {
	handler := (Server{}).Handler()
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(method, "/api/messenger/v1/channels/00000000-0000-4000-8000-000000000001/personal-preferences", nil))
		if w.Code != http.StatusNotFound {
			t.Fatal("ordinary dormant route exposed", method, w.Code)
		}
	}
}
