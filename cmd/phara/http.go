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
		{"/app.css", "app.css"},
		{"/app.js", "app.js"},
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
