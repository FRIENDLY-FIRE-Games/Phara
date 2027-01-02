package messenger

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
	"phara/internal/platform"
)

const threadCacheOpt = "X-Phara-Thread-Body-Cache"
const threadCursorHeader = "X-Phara-Thread-Cursor"

func threadCacheRequested(r *http.Request, channel, root string, before int64, limit int) bool {
	return r.Method == http.MethodGet && before == 0 && limit == 50 && platform.ValidID(channel) && platform.ValidID(root) && r.URL.EscapedPath() == "/api/messenger/v1/channels/"+channel+"/threads/"+root+"/messages" && r.URL.RawQuery == "limit=50" && len(r.Header.Values(threadCacheOpt)) == 1 && r.Header.Get(threadCacheOpt) == "1"
}

// Unlike ordinary thread reads, even an empty or deleted-root cached page
// requires a final live session, current membership and visible root check.
func (s Store) recheckThreadCache(ctx context.Context, cap platform.Capability, channel string, page ThreadPage) error {
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if err := s.checkActionSession(ctx, tx, cap); err != nil {
			return err
		}
		access, err := messageChannelAccess(ctx, tx, cap.Subject, channel, false)
		if err != nil {
			return err
		}
		if access.MembershipID != page.MembershipID {
			return errChannelNotFound
		}
		root, err := actionVisible(ctx, tx, cap.Subject, channel, page.RootID, access, true)
		if err != nil {
			return err
		}
		if root.ThreadRootID != "" {
			return ErrMessageReference
		}
		var deleted bool
		if err = tx.QueryRow(ctx, `SELECT deleted_at IS NOT NULL FROM messenger_messages WHERE id=$1::uuid`, page.RootID).Scan(&deleted); err != nil {
			return err
		}
		if deleted != page.RootDeleted || !deleted && (page.Root == nil || root.Version != page.Root.Version) {
			return errChannelNotFound
		}
		return s.checkActionSession(ctx, tx, cap)
	})
}

// The representation binds exact root, membership incarnation and session.
// Cursor and receipt changes travel separately; no token participates in a
// persisted body or its validator. Old clients retain the ordinary response.
func (s Server) writeThreadCache(w http.ResponseWriter, r *http.Request, cap platform.Capability, channel string, page ThreadPage) {
	if len(s.ReceiptKey) != 32 || page.MembershipID <= 0 || page.ServerCursor < 0 || page.ServerCursor > maxSafeSequence {
		unavailable(w)
		return
	}
	rows := make([]Message, len(page.Messages))
	copy(rows, page.Messages)
	for i := range rows {
		rows[i].ReceiptToken = ""
		rows[i].ReceiptSummary = nil
	}
	var root *Message
	if page.Root != nil {
		m := *page.Root
		m.ReceiptToken = ""
		m.ReceiptSummary = nil
		root = &m
	}
	body, err := json.Marshal(struct {
		RootID      string    `json:"rootId"`
		RootDeleted bool      `json:"rootDeleted"`
		Root        *Message  `json:"root,omitempty"`
		Messages    []Message `json:"messages"`
		Before      int64     `json:"before,omitempty"`
		More        bool      `json:"more"`
	}{page.RootID, page.RootDeleted, root, rows, page.Before, page.More})
	if err != nil {
		unavailable(w)
		return
	}
	binding, err := json.Marshal([]any{"phara-thread-body-cache-v1", cap.ServerScope, cap.Subject, cap.SessionID, cap.SessionEpoch, cap.Permissions, page.MembershipID, channel, page.RootID, 50})
	if err != nil {
		unavailable(w)
		return
	}
	mac := hmac.New(sha256.New, s.ReceiptKey)
	mac.Write(binding)
	mac.Write([]byte{0})
	mac.Write(body)
	tag := `"phara-thread-body-v1-` + hex.EncodeToString(mac.Sum(nil)) + `"`
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("ETag", tag)
	w.Header().Set(threadCursorHeader, strconv.FormatInt(page.ServerCursor, 10))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if tags := r.Header.Values("If-None-Match"); len(tags) == 1 && tags[0] == tag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	response(w, http.StatusOK, page)
}
