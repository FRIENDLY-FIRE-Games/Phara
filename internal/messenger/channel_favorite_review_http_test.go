//go:build channelpreferencesreview

package messenger

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"phara/internal/platform"
)

func TestChannelFavoriteReviewEndpointDisabled(t *testing.T) {
	for _, handler := range []http.HandlerFunc{(Server{}).channelFavoriteReviewHTTP(make([]byte, 32), false), (Server{}).channelFavoriteReviewHTTP(nil, true)} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/messenger/v1/channels/synthetic/personal-preferences", nil))
		if w.Code != http.StatusNotFound {
			t.Fatal("disabled endpoint exposed", w.Code)
		}
	}
}

// Called only by the explicit isolated PG review fixture, never normal startup.
func verifyChannelFavoriteReviewHTTP(t *testing.T, store Store, signer platform.Signer, verifier platform.Verifier, cap platform.Capability, key []byte, channel string) {
	t.Helper()
	const origin = "http://127.0.0.1:8080"
	ticket, err := signer.Issue(cap, time.Now(), store.Scope, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	identity := &socialFixtureIdentity{tickets: map[string]bool{ticket: true}}
	server := Server{Store: store, Identity: identity, Tickets: verifier, PublicOrigin: origin}
	route := "/api/messenger/v1/channels/" + channel + "/personal-preferences"
	request := func(handler http.Handler, method, path, actor, site string, body []byte) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, bytes.NewReader(body))
		r.Header.Set("X-Phara-Capability", ticket)
		r.Header.Set("X-Phara-Account", actor)
		if site != "" {
			r.Header.Set("Origin", site)
		}
		if body != nil {
			r.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	account := strconv.FormatInt(cap.Subject, 10)
	normal := server.Handler()
	if w := request(normal, http.MethodGet, route, account, "", nil); w.Code != http.StatusNotFound {
		t.Fatal("ordinary route activated", w.Code)
	}
	if w := request(normal, http.MethodGet, "/api/messenger/v1/session", account, "", nil); w.Code != http.StatusOK || strings.Contains(w.Body.String(), "channel-favorites-v1") {
		t.Fatal("ordinary capability activated", w.Code)
	}
	mux := http.NewServeMux()
	const pattern = "/api/messenger/v1/channels/{id}/personal-preferences"
	mux.HandleFunc("GET "+pattern, server.channelFavoriteReviewHTTP(key, true))
	mux.HandleFunc("PUT "+pattern, server.channelFavoriteReviewHTTP(key, true))
	get := func() channelPreferenceReviewValue {
		w := request(mux, http.MethodGet, route, account, "", nil)
		var out channelPreferenceReviewValue
		if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatal("review favorite read", w.Code)
		}
		return out
	}
	before := get()
	if !before.Favorite || before.Version != 1 {
		t.Fatal("expected actual rejoin favorite", before.Version)
	}
	no := false
	body, _ := json.Marshal(channelFavoriteReviewInput{MembershipProof: before.MembershipProof, Version: &before.Version, Favorite: &no})
	if w := request(mux, http.MethodPut, route, "999", origin, body); w.Code != http.StatusUnauthorized {
		t.Fatal("foreign account", w.Code)
	}
	if w := request(mux, http.MethodPut, route, account, "https://foreign.invalid", body); w.Code != http.StatusForbidden {
		t.Fatal("foreign origin", w.Code)
	}
	invalid, _ := json.Marshal(map[string]any{"membershipProof": before.MembershipProof, "version": before.Version, "favorite": false, "muteRequested": true})
	if w := request(mux, http.MethodPut, route, account, origin, invalid); w.Code != http.StatusBadRequest {
		t.Fatal("mute input accepted", w.Code)
	}
	if get() != before {
		t.Fatal("denied HTTP write changed preference")
	}
	w := request(mux, http.MethodPut, route, account, origin, body)
	var after channelPreferenceReviewValue
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &after) != nil || after.Version != 2 || after.Favorite || after.MembershipProof != before.MembershipProof || after.MuteRequested != before.MuteRequested {
		t.Fatal("durable favorite HTTP ACK", w.Code)
	}
	if w = request(mux, http.MethodPut, route, account, origin, body); w.Code != http.StatusConflict {
		t.Fatal("stale HTTP preference CAS", w.Code)
	}
	if get() != after {
		t.Fatal("stale HTTP write changed preference")
	}
}
