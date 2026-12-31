package messenger

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPresenceLocalReadyOnlyExactLoopback(t *testing.T) {
	for _, v := range []struct {
		host, remote, method, path, forward string
		ok                                  bool
	}{
		{"127.0.0.1:8080", "127.0.0.1:1234", "GET", ordinaryMembersLocalReadyPath, "", true},
		{"app:8080", "127.0.0.1:1234", "GET", ordinaryMembersLocalReadyPath, "", false},
		{"127.0.0.1:8080", "172.29.244.3:1234", "GET", ordinaryMembersLocalReadyPath, "", false},
		{"127.0.0.1:8080", "[::1]:1234", "GET", ordinaryMembersLocalReadyPath, "", false},
		{"127.0.0.1:8080", "127.0.0.1:1234", "POST", ordinaryMembersLocalReadyPath, "", false},
		{"127.0.0.1:8080", "127.0.0.1:1234", "GET", ordinaryMembersLocalReadyPath + "?x=1", "", false},
		{"127.0.0.1:8080", "127.0.0.1:1234", "GET", ordinaryMembersLocalReadyPath, "127.0.0.1", false},
	} {
		r := httptest.NewRequest(v.method, "http://"+v.host+v.path, nil)
		r.RemoteAddr = v.remote
		if v.forward != "" {
			r.Header.Set("X-Forwarded-For", v.forward)
		}
		if localPresenceReadyRequest(r) != v.ok {
			t.Fatalf("incorrect local readiness admission: %+v", v)
		}
		w := httptest.NewRecorder()
		Server{}.Handler().ServeHTTP(w, r)
		if w.Code != http.StatusNotFound && w.Code != http.StatusMethodNotAllowed {
			t.Fatalf("OFF unexpectedly registered readiness: %d", w.Code)
		}
	}
}
