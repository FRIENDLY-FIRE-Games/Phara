package auth

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
)

// Called only after the current account and full page ACL/filter query have
// succeeded. This validator is not an entitlement to any old representation.
// Ordinary non-opt-in callers, manager-only settings, and oversized pages
// keep the existing response behavior; no shared HTTP storage is permitted.
func respondAuthorizedTaskPage(w http.ResponseWriter, r *http.Request, accountID, spaceID int64, role string, page any) {
	if r.Method != http.MethodGet || len(r.Header.Values("X-Phara-Task-Page-Cache")) != 1 || r.Header.Get("X-Phara-Task-Page-Cache") != "1" || accountID < 1 || spaceID < 1 || role != "reader" && role != "editor" {
		respond(w, http.StatusOK, page)
		return
	}
	raw, err := json.Marshal(page)
	if err != nil || len(raw) > 1<<20 {
		respond(w, http.StatusOK, page)
		return
	}
	h := sha256.New()
	fmt.Fprintf(h, "phara-task-page-v1\x00%d\x00%d\x00%s\x00%s\x00%s\x00", accountID, spaceID, role, r.URL.EscapedPath(), r.URL.RawQuery)
	_, _ = h.Write(raw)
	tag := `"phara-task-page-v1-` + hex.EncodeToString(h.Sum(nil)) + `"`
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("ETag", tag)
	// The client sent a single opaque validator from this exact scoped page.
	// No wildcard, weak, duplicate or generic browser cache matching.
	if candidates := r.Header.Values("If-None-Match"); len(candidates) == 1 && candidates[0] == tag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(append(raw, '\n'))
}
