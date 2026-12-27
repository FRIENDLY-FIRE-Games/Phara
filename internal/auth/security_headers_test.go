package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestUnambiguousAuthenticationHeaders(t *testing.T) {
	s := &Service{origin: "https://phara.example", secure: true}
	token, _ := newToken()
	for _, tc := range []struct {
		name    string
		origins []string
		want    int
	}{
		{"same", []string{s.origin}, http.StatusNoContent},
		{"absent", nil, http.StatusForbidden},
		{"foreign", []string{"https://other.example"}, http.StatusForbidden},
		{"duplicates", []string{s.origin, "https://other.example"}, http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, s.origin, nil)
			r.Header["Origin"] = tc.origins
			w := httptest.NewRecorder()
			s.sameOrigin(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })(w, r)
			if w.Code != tc.want {
				t.Fatalf("origin status %d, want %d", w.Code, tc.want)
			}
		})
	}
	r := httptest.NewRequest(http.MethodGet, s.origin, nil)
	r.AddCookie(&http.Cookie{Name: "__Host-phara_session", Value: token})
	if s.cookieToken(r, "phara_session") != token {
		t.Fatal("valid session rejected")
	}
	r.AddCookie(&http.Cookie{Name: "__Host-phara_session", Value: token})
	if s.cookieToken(r, "phara_session") != "" {
		t.Fatal("ambiguous cookies accepted")
	}
	r.Header.Set("Authorization", "Bearer "+token)
	if _, ok := cliBearer(r); !ok {
		t.Fatal("valid bearer rejected")
	}
	r.Header.Add("Authorization", "Bearer "+token)
	if _, ok := cliBearer(r); ok {
		t.Fatal("ambiguous bearer accepted")
	}
}
