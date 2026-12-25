package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

func TestBootstrapHTTP(t *testing.T) {
	webFiles := fstest.MapFS{
		"index.html":                    {Data: []byte("<h1>Phara</h1>")},
		"messenger/index.html":          {Data: []byte("<h1>Messenger</h1>")},
		"messenger/app.js":              {Data: []byte("export {};")},
		"messenger/voice-shell.js":      {Data: []byte("voice")},
		"messenger/voice-panel.css":     {Data: []byte("voice css")},
		"messenger/voice-social.css":    {Data: []byte("social css")},
		"messenger/messenger.css":       {Data: []byte("body {}")},
		"messenger/message-actions.css": {Data: []byte("body {}")},
		"app.js":                        {Data: []byte("export {};")},
		"app.css":                       {Data: []byte("body {}")},
		"emoji-catalog.json":            {Data: []byte("{}")},
		"emoji-font-5.woff2":            {Data: []byte("font fixture")},
		"phara-icon.svg":                {Data: []byte("<svg/>")},
		"workspace-shell-worker.js":     {Data: []byte("/* shell worker */")},
	}
	dependencyError := errors.New("database is unavailable")
	handler, err := newHandler(webFiles, func(context.Context) error {
		return dependencyError
	})
	if err != nil {
		t.Fatal(err)
	}
	assertResponse := func(path string, code int, body string) {
		t.Helper()
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != code || response.Body.String() != body {
			t.Fatalf("%s: got %d %q, want %d %q", path, response.Code, response.Body.String(), code, body)
		}
	}
	assertResponse("/", http.StatusOK, "<h1>Phara</h1>")
	assertResponse("/messenger/", http.StatusOK, "<h1>Messenger</h1>")
	assertResponse("/messenger/app.js", http.StatusOK, "export {};")
	assertResponse("/messenger/messenger.css", http.StatusOK, "body {}")
	assertResponse("/messenger/message-actions.css", http.StatusOK, "body {}")
	assertResponse("/messenger/voice-shell.js", http.StatusOK, "voice")
	assertResponse("/messenger/voice-panel.css", http.StatusOK, "voice css")
	assertResponse("/messenger/voice-social.css", http.StatusOK, "social css")
	assertResponse("/messenger/private.json", http.StatusNotFound, "404 page not found\n")
	assertResponse("/app.js", http.StatusOK, "export {};")
	assertResponse("/emoji-catalog.json", http.StatusOK, "{}")
	assertResponse("/emoji-font/5", http.StatusOK, "font fixture")
	assertResponse("/emoji-font/12", http.StatusNotFound, "404 page not found\n")
	assertResponse("/phara-icon.svg", http.StatusOK, "<svg/>")
	icon := httptest.NewRecorder()
	handler.ServeHTTP(icon, httptest.NewRequest(http.MethodGet, "/phara-icon.svg", nil))
	if got := icon.Header().Get("Content-Type"); got != "image/svg+xml" {
		t.Fatalf("icon content type: %s", got)
	}
	assertResponse("/healthz", http.StatusOK, "ok\n")
	assertResponse("/readyz", http.StatusServiceUnavailable, "not ready\n")
	dependencyError = nil
	assertResponse("/readyz", http.StatusOK, "ready\n")
}
