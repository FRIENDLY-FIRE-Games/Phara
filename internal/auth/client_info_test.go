package auth

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestNativeClientInformation(t *testing.T) {
	s, err := New(nil, "https://server.example.test:8443", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	s.Register(mux)
	read := func(name string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "https://server.example.test:8443/api/client-info", nil)
		req.Host = "not-the-configured-host.example.test"
		req.Header.Set("Origin", "https://foreign.example.test")
		req.AddCookie(&http.Cookie{Name: "__Host-phara_session", Value: "not-a-real-session"})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Fatalf("unexpected public response: %d %v", w.Code, w.Header())
		}
		var info map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &info); err != nil {
			t.Fatal(err)
		}
		expected := map[string]any{"product": "phara", "protocolVersion": float64(1), "serverName": name, "capabilities": []any{"native-tabs-v1", "native-prepare-leave-v1", "native-session-v1"}}
		if !reflect.DeepEqual(info, expected) {
			t.Fatalf("unexpected discovery payload: %#v", info)
		}
	}
	read("server.example.test")
	if err := s.SetServerName("  Studio Phara  "); err != nil {
		t.Fatal(err)
	}
	read("Studio Phara")
	for _, bad := range []string{"first\nsecond", strings.Repeat("a", 101)} {
		if s.SetServerName(bad) == nil {
			t.Errorf("invalid server label accepted: %q", bad)
		}
	}
	if err := s.SetServerName(""); err != nil {
		t.Fatal(err)
	}
	read("server.example.test")
}
