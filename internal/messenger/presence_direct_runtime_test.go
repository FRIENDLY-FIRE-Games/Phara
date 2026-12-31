package messenger

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOrdinaryDirectPresenceDefaultOff(t *testing.T) {
	s := &Server{}
	if e := s.ConfigureOrdinaryDirectPresence(context.Background(), "0", OrdinaryDirectPresenceConfig{}); e != nil {
		t.Fatal(e)
	}
	if s.ordinaryDirectPresenceReady(context.Background()) || s.ordinaryMembersPresenceReady(context.Background()) {
		t.Fatal("OFF readiness")
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/api/messenger/v1/channels/00000000-0000-4000-8000-000000000001/presence-review", nil))
	if w.Code != http.StatusNotFound {
		t.Fatal("OFF DM route", w.Code)
	}
	w = httptest.NewRecorder()
	s.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/api/messenger/v1/channels/00000000-0000-4000-8000-000000000001/members-presence-review", nil))
	if w.Code != 404 {
		t.Fatal("OFF member route", w.Code)
	}
	if e := s.ConfigureOrdinaryDirectPresence(context.Background(), "0", OrdinaryDirectPresenceConfig{Members: true}); e == nil {
		t.Fatal("group requested without direct runtime")
	}
	if e := s.ConfigureOrdinaryDirectPresence(context.Background(), "1", OrdinaryDirectPresenceConfig{}); e == nil {
		t.Fatal("unconfigured direct runtime")
	}
}
