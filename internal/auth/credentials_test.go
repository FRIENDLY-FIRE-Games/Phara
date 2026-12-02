package auth

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTOTPKnownCodeAndReplay(t *testing.T) {
	secret := []byte("12345678901234567890")
	now := time.Unix(59, 0)
	step, ok := matchTOTP(secret, "287082", now, -1)
	if !ok || step != 1 {
		t.Fatalf("expected RFC 6238 SHA-1 value reduced to six digits, got %d (%v)", step, ok)
	}
	if _, ok := matchTOTP(secret, "287082", now.Add(30*time.Second), step); ok {
		t.Fatal("accepted a previously used time step")
	}
	if _, ok := matchTOTP(secret, "wrong!", now, -1); ok {
		t.Fatal("accepted an invalid code")
	}
}

func TestPasswordHasIndependentSalt(t *testing.T) {
	password := "пароль из нескольких слов"
	first, err := newPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	second, err := newPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(first, second) || !matchesPassword(first, password) || matchesPassword(first, "wrong password value") {
		t.Fatal("unexpected Argon2id salt or verification result")
	}
	if _, err := newPassword("короткий"); err == nil {
		t.Fatal("accepted a short password")
	}
}

func TestBrowserOriginAndCookie(t *testing.T) {
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	service, err := New(nil, "https://Phara.example.test:443/", key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := New(nil, "http://Phara.example.test/", key); err == nil {
		t.Fatal("accepted a public non-TLS origin")
	}
	handler := service.sameOrigin(func(w http.ResponseWriter, _ *http.Request) {
		service.setCookie(w, "phara_session", "value", time.Hour)
		w.WriteHeader(http.StatusNoContent)
	})
	request := httptest.NewRequest(http.MethodPost, "https://phara.example.test/", nil)
	request.Header.Set("Origin", "https://other.example.test")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("unexpected response to cross-origin request: %d", response.Code)
	}
	request.Header.Set("Origin", "https://phara.example.test")
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	cookie := response.Header().Get("Set-Cookie")
	if response.Code != http.StatusNoContent || !strings.HasPrefix(cookie, "__Host-phara_session=") ||
		!strings.Contains(cookie, "Secure") || !strings.Contains(cookie, "HttpOnly") || !strings.Contains(cookie, "SameSite=Strict") {
		t.Fatalf("unexpected session cookie: %s", cookie)
	}
}
