package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"phara/internal/auth"
)

func verifyClientReleaseDelivery(t *testing.T, ctx context.Context, app *auth.Service, mux *http.ServeMux, token string) {
	t.Helper()
	root := t.TempDir()
	build := filepath.Join(root, "builds", "1.0.7")
	if err := os.MkdirAll(build, 0750); err != nil {
		t.Fatal(err)
	}
	windows := []byte("synthetic signed Windows package")
	android := []byte("synthetic signed Android package")
	for name, data := range map[string][]byte{"Phara-Setup.exe": windows, "Phara.apk": android} {
		if err := os.WriteFile(filepath.Join(build, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	manifest := func(platform string, data []byte) map[string]any {
		return map[string]any{"platform": platform, "version": "1.0.7", "build": 7, "size": len(data),
			"sha256":    fmt.Sprintf("%x", sha256.Sum256(data)),
			"signature": base64.StdEncoding.EncodeToString(make([]byte, 256))}
	}
	windowsMeta, androidMeta := manifest("windows", windows), manifest("android", android)
	// Optional map is forwarded only for Windows; the unchanged v1 manifest
	// and existing authenticated Range endpoint remain compatible.
	block := make([]byte, 36)
	binary.BigEndian.PutUint32(block, uint32(len(windows)))
	digest := sha256.Sum256(windows)
	copy(block[4:], digest[:])
	fakeDelta := map[string]any{"version": 1, "map": base64.StdEncoding.EncodeToString(block), "signature": base64.StdEncoding.EncodeToString(make([]byte, 256))}
	windowsMeta["delta"] = fakeDelta
	androidMeta["delta"] = fakeDelta
	catalog, err := json.Marshal(map[string]any{"windows": windowsMeta, "android": androidMeta})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "latest.json"), catalog, 0600); err != nil {
		t.Fatal(err)
	}
	app.RegisterClientReleases(mux, os.DirFS(root))
	request := func(path, cookie, rangeHeader string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:8080"+path, nil)
		if cookie != "" {
			req.AddCookie(&http.Cookie{Name: "phara_session", Value: cookie})
		}
		if rangeHeader != "" {
			req.Header.Set("Range", rangeHeader)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	const route = "/api/client-releases/"
	for _, path := range []string{"windows", "android", "windows/1.0.7/download", "android/1.0.7/download"} {
		if got := request(route+path, "", "").Code; got != http.StatusUnauthorized {
			t.Fatalf("anonymous %s: %d", path, got)
		}
		if got := request(route+path, strings.Repeat("Z", 43), "").Code; got != http.StatusUnauthorized {
			t.Fatalf("invalid session %s: %d", path, got)
		}
	}
	for platform, expected := range map[string][]byte{"windows": windows, "android": android} {
		rec := request(route+platform, token, "")
		if rec.Code != 200 {
			t.Fatalf("metadata %s: %d", platform, rec.Code)
		}
		var meta struct {
			Version, DownloadPath, SHA256 string
			Size                          int64
			Delta                         json.RawMessage
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &meta); err != nil {
			t.Fatal(err)
		}
		if meta.Version != "1.0.7" || meta.DownloadPath != route+platform+"/1.0.7/download" ||
			meta.Size != int64(len(expected)) || meta.SHA256 != fmt.Sprintf("%x", sha256.Sum256(expected)) {
			t.Fatalf("unexpected metadata: %#v", meta)
		}
		if platform == "windows" && !strings.Contains(string(meta.Delta), `"version":1`) || platform == "android" && len(meta.Delta) != 0 {
			t.Fatalf("unexpected delta metadata for %s", platform)
		}
		rec = request(meta.DownloadPath, token, "")
		if rec.Code != 200 || rec.Body.String() != string(expected) || rec.Header().Get("Cache-Control") != "private, no-store" ||
			rec.Header().Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment;") {
			t.Fatalf("download %s: %d %q", platform, rec.Code, rec.Body.String())
		}
		rec = request(meta.DownloadPath, token, "bytes=0-3")
		if rec.Code != 206 || rec.Body.String() != string(expected[:4]) {
			t.Fatalf("range %s: %d", platform, rec.Code)
		}
		rec = request(meta.DownloadPath, token, "bytes=4-")
		if rec.Code != 206 || rec.Body.String() != string(expected[4:]) || rec.Header().Get("Content-Range") != fmt.Sprintf("bytes 4-%d/%d", len(expected)-1, len(expected)) || rec.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("resume %s: %d %q %q", platform, rec.Code, rec.Body.String(), rec.Header().Get("Content-Range"))
		}
		if got := request(meta.DownloadPath, "", "bytes=4-").Code; got != http.StatusUnauthorized {
			t.Fatalf("anonymous resume %s: %d", platform, got)
		}
	}
	for _, path := range []string{"linux", "windows/1.0.6/download", "windows/invalid/download", "android/1.0.8/download"} {
		if got := request(route+path, token, "").Code; got != 404 {
			t.Fatalf("unexpected %s: %d", path, got)
		}
	}
	if err := os.WriteFile(filepath.Join(build, "Phara.apk"), []byte("wrong size"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := request(route+"android", token, "").Code; got != 404 {
		t.Fatalf("truncated release exposed: %d", got)
	}

	// The production reader must accept the same legacy wire format when
	// the release mirror moves either platform independently.
	windowsNext := []byte("independent Windows release 15602")
	androidNext := []byte("independent Android release 15603")
	for _, fixture := range []struct {
		platform, filename, version string
		build                       int
		data                        []byte
	}{
		{"windows", "Phara-Setup.exe", "1.0.15602", 15602, windowsNext},
		{"android", "Phara.apk", "1.0.15603", 15603, androidNext},
	} {
		dir := filepath.Join(root, "builds", fixture.version)
		if err := os.MkdirAll(dir, 0750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, fixture.filename), fixture.data, 0600); err != nil {
			t.Fatal(err)
		}
		meta := manifest(fixture.platform, fixture.data)
		meta["version"], meta["build"] = fixture.version, fixture.build
		if fixture.platform == "windows" {
			windowsMeta = meta
			// Restore the old Android file: a Windows-only update must keep
			// the original signed Android metadata and download path usable.
			if err := os.WriteFile(filepath.Join(build, "Phara.apk"), android, 0600); err != nil {
				t.Fatal(err)
			}
		} else {
			androidMeta = meta
		}
		mixed, err := json.Marshal(map[string]any{"windows": windowsMeta, "android": androidMeta})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "latest.json"), mixed, 0600); err != nil {
			t.Fatal(err)
		}
		for platform, expected := range map[string]map[string]any{"windows": windowsMeta, "android": androidMeta} {
			rec := request(route+platform, token, "")
			var received map[string]any
			if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &received) != nil ||
				received["version"] != expected["version"] || received["sha256"] != expected["sha256"] ||
				received["downloadPath"] != route+platform+"/"+expected["version"].(string)+"/download" {
				t.Fatalf("split metadata %s: %d %q", platform, rec.Code, rec.Body.String())
			}
			url := received["downloadPath"].(string)
			rec = request(url, token, "bytes=0-3")
			if rec.Code != 206 || rec.Body.Len() != 4 {
				t.Fatalf("split range %s: %d", platform, rec.Code)
			}
			if got := request(url, "", "").Code; got != 401 {
				t.Fatalf("split anonymous download %s: %d", platform, got)
			}
		}
	}
	for _, path := range []string{"windows/1.0.15603/download", "android/1.0.15602/download", "windows/1.0.7/download", "android/1.0.7/download"} {
		if got := request(route+path, token, "").Code; got != 404 {
			t.Fatalf("split wrong or superseded path %s: %d", path, got)
		}
	}
}
