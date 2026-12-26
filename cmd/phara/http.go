package main

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"time"
)

func newHandler(webFiles fs.FS, readiness func(context.Context) error) (*http.ServeMux, error) {
	mux := http.NewServeMux()
	for _, asset := range []struct {
		route string
		file  string
	}{
		{"/{$}", "index.html"},
		{"/messenger/{$}", "messenger/index.html"},
		{"/messenger/app.js", "messenger/app.js"},
		{"/messenger/voice-shell.js", "messenger/voice-shell.js"},
		{"/messenger/voice-panel.css", "messenger/voice-panel.css"},
		{"/messenger/voice-social.css", "messenger/voice-social.css"},
		{"/messenger/messenger.css", "messenger/messenger.css"},
		{"/messenger/message-actions.css", "messenger/message-actions.css"},
		{"/app.css", "app.css"},
		{"/app.js", "app.js"},
		{"/emoji-catalog.json", "emoji-catalog.json"},
		{"/phara-icon.svg", "phara-icon.svg"},
		{"/workspace-shell-worker.js", "workspace-shell-worker.js"},
	} {
		info, err := fs.Stat(webFiles, asset.file)
		if err != nil {
			return nil, fmt.Errorf("web assets: %w", err)
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("web asset %s is not a file", asset.file)
		}
		mux.HandleFunc("GET "+asset.route, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Referrer-Policy", "no-referrer")
			w.Header().Set("Content-Security-Policy", "default-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
			http.ServeFileFS(w, r, webFiles, asset.file)
		})
	}
	// Locally bundled emoji font subsets are public static assets. Restrict the
	// path to the exact emitted subset names rather than expose the directory.
	mux.HandleFunc("GET /emoji-font/{subset}", func(w http.ResponseWriter, r *http.Request) {
		subset := r.PathValue("subset")
		switch subset {
		case "0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "10":
			w.Header().Set("Content-Type", "font/woff2")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			http.ServeFileFS(w, r, webFiles, "emoji-font-"+subset+".woff2")
		default:
			http.NotFound(w, r)
		}
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeStatus(w, http.StatusOK, "ok\n")
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := readiness(ctx); err != nil {
			writeStatus(w, http.StatusServiceUnavailable, "not ready\n")
			return
		}
		writeStatus(w, http.StatusOK, "ready\n")
	})
	return mux, nil
}

func writeStatus(w http.ResponseWriter, code int, message string) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(code)
	_, _ = io.WriteString(w, message)
}
