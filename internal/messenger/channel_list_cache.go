package messenger

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"phara/internal/platform"
)

// Only the fully authorized current member list, after peer decoration and
// unread resolution, may be revalidated. The exact serialized response binds
// channel versions (including membership changes), current counts and names.
func (s Server) writeCurrentChannelList(w http.ResponseWriter, r *http.Request, cap platform.Capability, channels []Channel) {
	value := map[string]any{"channels": channels}
	if len(s.ReceiptKey) != 32 {
		response(w, http.StatusOK, value)
		return
	}
	raw, err := json.Marshal(value)
	if err != nil {
		unavailable(w)
		return
	}
	raw = append(raw, '\n')
	binding, err := json.Marshal([]any{"phara-messenger-member-list-etag-v1", cap.ServerScope, cap.Subject, cap.SessionID, cap.SessionEpoch, cap.Permissions})
	if err != nil {
		unavailable(w)
		return
	}
	mac := hmac.New(sha256.New, s.ReceiptKey)
	mac.Write(binding)
	mac.Write([]byte{0})
	mac.Write(raw)
	tag := `"phara-member-list-v1-` + hex.EncodeToString(mac.Sum(nil)) + `"`
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("ETag", tag)
	if values := r.Header.Values("If-None-Match"); len(values) == 1 && values[0] == tag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}
