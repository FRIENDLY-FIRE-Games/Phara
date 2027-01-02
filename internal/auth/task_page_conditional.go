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
	respondAuthorizedScopedPage(w, r, accountID, spaceID, role, page, "X-Phara-Task-Page-Cache", "phara-task-page-v1")
}

// Folder listing is separately opt-in and accepts only its existing exact
// root/folder selector; no task tag or arbitrary query can be reused.
func respondAuthorizedFolderPage(w http.ResponseWriter, r *http.Request, accountID, spaceID int64, role string, folderID *int64, page any) {
	query := ""
	if folderID != nil {
		query = fmt.Sprintf("folder=%d", *folderID)
	}
	if r.URL.RawQuery != query {
		respond(w, http.StatusOK, page)
		return
	}
	respondAuthorizedScopedPage(w, r, accountID, spaceID, role, page, "X-Phara-Folder-Page-Cache", "phara-folder-page-v1")
}

// The original published reader policy remains unchanged. A separate opt-in
// permits only an exact current nonconflicting manual editor DTO.
func respondAuthorizedDocumentPage(w http.ResponseWriter, r *http.Request, accountID, spaceID int64, role string, page documentDetail) {
	// The editable lane is explicit and distinct from the existing reader
	// protocol. documentState selected only the current actor's own draft.
	if len(r.Header.Values("X-Phara-Editable-Document-Page-Cache")) != 0 {
		if len(r.Header.Values("X-Phara-Document-Page-Cache")) != 0 || !eligibleEditableDocument(r, role, page) {
			respond(w, http.StatusOK, page)
			return
		}
		respondAuthorizedScopedPage(w, r, accountID, spaceID, role, page, "X-Phara-Editable-Document-Page-Cache", "phara-editable-document-page-v1")
		return
	}
	if r.URL.RawQuery != "" || role != "reader" || page.CanEdit || page.ID < 1 || page.Version < 1 || page.Generation < 1 || page.Mode != manualDocument || page.SyncRevision != 0 || page.Published == nil || page.Draft != nil || len(page.Retained) != 0 || page.Merged {
		respond(w, http.StatusOK, page)
		return
	}
	respondAuthorizedScopedPage(w, r, accountID, spaceID, role, page, "X-Phara-Document-Page-Cache", "phara-document-page-v1")
}

// A conflict or retained generation must follow the ordinary editor recovery
// path. No collaborative state and no local unsaved edits participate.
func eligibleEditableDocument(r *http.Request, role string, page documentDetail) bool {
	if r.URL.RawQuery != "" || role != "editor" || !page.CanEdit || page.ID < 1 || page.Version < 0 || page.Generation < 1 || page.Mode != manualDocument || page.SyncRevision != 0 || len(page.Retained) != 0 || page.Merged || (page.Version > 0) != (page.Published != nil) {
		return false
	}
	if page.Draft == nil {
		return page.Published != nil
	}
	return page.Draft.Revision > 0 && page.Draft.BaseVersion == page.Version
}

// Already-published version body only, after current authorization and read
// audit. Never treat a client validator as an entitlement or cache a query.
func respondAuthorizedDocumentVersion(w http.ResponseWriter, r *http.Request, accountID, spaceID, documentID, version int64, role string, page any) {
	expected := fmt.Sprintf("/api/spaces/%d/documents/%d/versions/%d", spaceID, documentID, version)
	if documentID < 1 || version < 1 || r.URL.EscapedPath() != expected || r.URL.RawQuery != "" {
		respond(w, http.StatusOK, page)
		return
	}
	respondAuthorizedScopedPage(w, r, accountID, spaceID, role, page, "X-Phara-Document-Version-Cache", "phara-document-version-v1")
}

// A detached task card must revalidate the exact full current representation,
// including related objects, history, field values, attachment metadata and ACL.
func respondAuthorizedTaskDetail(w http.ResponseWriter, r *http.Request, accountID, spaceID, taskID int64, role string, page any) {
	expected := fmt.Sprintf("/api/spaces/%d/tasks/%d", spaceID, taskID)
	if taskID < 1 || r.URL.EscapedPath() != expected || r.URL.RawQuery != "" {
		respond(w, http.StatusOK, page)
		return
	}
	respondAuthorizedScopedPage(w, r, accountID, spaceID, role, page, "X-Phara-Task-Detail-Cache", "phara-task-detail-v1")
}

// Only the fixed authorized page handlers above may use this writer.
func respondAuthorizedScopedPage(w http.ResponseWriter, r *http.Request, accountID, spaceID int64, role string, page any, header, namespace string) {
	if r.Method != http.MethodGet || len(r.Header.Values(header)) != 1 || r.Header.Get(header) != "1" || accountID < 1 || spaceID < 1 || role != "reader" && role != "editor" {
		respond(w, http.StatusOK, page)
		return
	}
	raw, err := json.Marshal(page)
	if err != nil || len(raw) > 1<<20 {
		respond(w, http.StatusOK, page)
		return
	}
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%d\x00%d\x00%s\x00%s\x00%s\x00", namespace, accountID, spaceID, role, r.URL.EscapedPath(), r.URL.RawQuery)
	_, _ = h.Write(raw)
	tag := `"` + namespace + `-` + hex.EncodeToString(h.Sum(nil)) + `"`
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
	if namespace == "phara-task-page-v1" && r.URL.EscapedPath() == fmt.Sprintf("/api/spaces/%d/tasks", spaceID) && respondAuthorizedTaskPageDelta(w, r, raw) {
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(append(raw, '\n'))
}
