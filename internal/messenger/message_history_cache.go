package messenger

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"

	"phara/internal/platform"
)

// Only the fully authorized and decorated history representation can mint a
// validator. This is a private in-memory client optimization, not HTTP storage.
// A different membership incarnation or login produces a different validator
// even if the visible history happens to be empty or byte-identical.
func (s Server) writeHistoryPage(w http.ResponseWriter, r *http.Request, cap platform.Capability, channel string, before int64, limit int, page MessagePage) {
	if len(s.ReceiptKey) != 32 || page.MembershipID <= 0 {
		response(w, http.StatusOK, page)
		return
	}
	raw, err := json.Marshal(page)
	if err != nil {
		unavailable(w)
		return
	}
	raw = append(raw, '\n')
	binding, err := json.Marshal([]any{"phara-messenger-history-etag-v1", cap.ServerScope, cap.Subject, cap.SessionID, cap.SessionEpoch, cap.Permissions, page.MembershipID, channel, before, limit})
	if err != nil {
		unavailable(w)
		return
	}
	mac := hmac.New(sha256.New, s.ReceiptKey)
	mac.Write(binding)
	mac.Write([]byte{0})
	mac.Write(raw)
	tag := `"phara-history-v1-` + hex.EncodeToString(mac.Sum(nil)) + `"`
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("ETag", tag)
	// Only the exact strong validator, not a wildcard, list or weak match.
	if values := r.Header.Values("If-None-Match"); len(values) == 1 && values[0] == tag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}
