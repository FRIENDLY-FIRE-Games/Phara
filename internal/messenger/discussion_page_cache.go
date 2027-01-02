package messenger

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"

	"phara/internal/platform"
)

// Only the fully current, decorated, membership-rechecked page may be passed
// here. This opt-in first-page validator is never an authorization grant. It
// is not general HTTP storage; ordinary/older clients retain their original
// 200 response, and non-first pages are not persistent in this protocol.
func (s Server) writeDiscussionPage(w http.ResponseWriter, r *http.Request, cap platform.Capability, unread bool, offset int, page DiscussionPage) {
	const opt = "X-Phara-Discussion-Page-Cache"
	query := "unread=0&offset=0"
	if unread {
		query = "unread=1&offset=0"
	}
	if len(s.ReceiptKey) != 32 || r.Method != http.MethodGet || offset != 0 || r.URL.EscapedPath() != "/api/messenger/v1/discussions" || r.URL.RawQuery != query || len(r.Header.Values(opt)) != 1 || r.Header.Get(opt) != "1" {
		response(w, http.StatusOK, page)
		return
	}
	// Membership incarnation is deliberately included without exposing IDs. A
	// leave/rejoin or other session never reuses a validator merely because the
	// same visible text is returned. The handler already rechecked these IDs.
	memberships := make([]int64, len(page.Rows))
	for i, row := range page.Rows {
		if row.membershipID <= 0 {
			unavailable(w)
			return
		}
		memberships[i] = row.membershipID
	}
	raw, err := json.Marshal(page)
	if err != nil {
		unavailable(w)
		return
	}
	raw = append(raw, '\n')
	binding, err := json.Marshal([]any{"phara-messenger-discussion-page-etag-v1", cap.ServerScope, cap.Subject, cap.SessionID, cap.SessionEpoch, cap.Permissions, unread, offset, memberships})
	if err != nil {
		unavailable(w)
		return
	}
	mac := hmac.New(sha256.New, s.ReceiptKey)
	mac.Write(binding)
	mac.Write([]byte{0})
	mac.Write(raw)
	tag := `"phara-discussion-page-v1-` + hex.EncodeToString(mac.Sum(nil)) + `"`
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("ETag", tag)
	if tags := r.Header.Values("If-None-Match"); len(tags) == 1 && tags[0] == tag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}
