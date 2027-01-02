package messenger

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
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
	// This explicit older-body protocol has its own validator and current
	// cursor header. Ordinary callers retain the original full-page ETag.
	if s.writeOlderHistoryBody(w, r, cap, channel, before, limit, page) {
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

// Only called after the ordinary history query and current receipt decoration
// have both succeeded. The body-only tag is an application-specific no-store
// validator, never a grant. Cursor and receipt changes must not resend old text;
// the native caller always fetches separate current receipt/access metadata.
func (s Server) writeOlderHistoryBody(w http.ResponseWriter, r *http.Request, cap platform.Capability, channel string, before int64, limit int, page MessagePage) bool {
	const opt = "X-Phara-History-Body-Cache"
	const cursorHeader = "X-Phara-History-Cursor"
	const maxSafe = int64(9007199254740991)
	if r.Method != http.MethodGet || before <= 0 || before > maxSafe || limit != 50 ||
		r.URL.EscapedPath() != "/api/messenger/v1/channels/"+channel+"/messages" ||
		r.URL.RawQuery != fmt.Sprintf("before=%d&limit=50", before) ||
		len(r.Header.Values(opt)) != 1 || r.Header.Get(opt) != "1" ||
		page.ServerCursor < 0 || page.ServerCursor > maxSafe {
		return false
	}
	rows := make([]Message, len(page.Messages))
	copy(rows, page.Messages)
	for i := range rows {
		rows[i].ReceiptToken = ""
		rows[i].ReceiptSummary = nil
	}
	body, err := json.Marshal(struct {
		Messages []Message `json:"messages"`
		Before int64 `json:"before,omitempty"`
		More bool `json:"more"`
	}{rows, page.Before, page.More})
	if err != nil {
		return false
	}
	binding, err := json.Marshal([]any{"phara-messenger-history-body-etag-v1", cap.ServerScope, cap.Subject, cap.SessionID, cap.SessionEpoch, cap.Permissions, page.MembershipID, channel, before, limit})
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, s.ReceiptKey)
	mac.Write(binding)
	mac.Write([]byte{0})
	mac.Write(body)
	tag := `"phara-history-body-v1-` + hex.EncodeToString(mac.Sum(nil)) + `"`
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("ETag", tag)
	w.Header().Set(cursorHeader, strconv.FormatInt(page.ServerCursor, 10))
	if tags := r.Header.Values("If-None-Match"); len(tags) == 1 && tags[0] == tag {
		w.WriteHeader(http.StatusNotModified)
		return true
	}
	response(w, http.StatusOK, page)
	return true
}
