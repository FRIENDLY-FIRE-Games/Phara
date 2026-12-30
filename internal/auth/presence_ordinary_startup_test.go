package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"phara/internal/presence"
	"testing"
)

func TestOrdinaryPresenceDefaultOffAndDNDUnavailable(t *testing.T) {
	s := &Service{}
	if e := s.ConfigureOrdinaryPresence(context.Background(), "0"); e != nil {
		t.Fatal(e)
	}
	mux := http.NewServeMux()
	s.registerOrdinaryPresence(mux)
	for _, path := range []string{ownPresenceReviewRoute, presenceCatalogueReviewRoute, presenceConnectReviewRoute, presenceHeartbeatReviewRoute, presenceCloseReviewRoute} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 404 {
			t.Fatal("OFF route", path, w.Code)
		}
	}
	if s.currentOrdinaryPresenceCapability(httptest.NewRequest("GET", "/api/auth/session", nil), 1) != nil {
		t.Fatal("OFF capability")
	}
	for _, flag := range []string{"1", "invalid"} {
		if e := s.ConfigureOrdinaryPresence(context.Background(), flag); !errors.Is(e, errOrdinaryPresenceStartup) {
			t.Fatal("missing approved schema", e)
		}
	}
	if _, e := s.selectPresenceReviewModeBound(context.Background(), 1, make([]byte, 32), "", 1, presence.DoNotDisturb); !errors.Is(e, presence.ErrInvalid) {
		t.Fatal("DND without actual consumers", e)
	}
}
