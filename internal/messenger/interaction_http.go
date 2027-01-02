package messenger

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"phara/internal/platform"
)

func (s Server) registerInteractions(mux *http.ServeMux) {
	const base = "/api/messenger/v1"
	mux.HandleFunc("POST "+base+"/channels/{id}/delivery", s.recordReceipt)
	mux.HandleFunc("POST "+base+"/channels/{id}/read", s.recordReceipt)
	mux.HandleFunc("GET "+base+"/channels/{id}/message-status", s.messageStatus)
	mux.HandleFunc("GET "+base+"/channels/{id}/cache-access", s.messageCacheAccess)
	mux.HandleFunc("GET "+base+"/messages/{id}/details", s.messageDetails)
	mux.HandleFunc("PUT "+base+"/messages/{id}/reactions/{emoji}", s.changeReaction)
	mux.HandleFunc("DELETE "+base+"/messages/{id}/reactions/{emoji}", s.changeReaction)
	mux.HandleFunc("GET "+base+"/channels/{id}/search", s.searchMessages)
	mux.HandleFunc("GET "+base+"/unread", s.unread)
	mux.HandleFunc("GET "+base+"/unread/summary", s.unreadSummary)
}
func (s Server) interactionRequest(w http.ResponseWriter, r *http.Request) (platform.Capability, bool) {
	cap, ok := s.channelRequest(w, r)
	if !ok {
		return cap, false
	}
	if !s.Hub.AllowInteraction(cap.Subject, s.now()) {
		w.Header().Set("Retry-After", "1")
		response(w, http.StatusTooManyRequests, map[string]string{"error": "interaction-rate"})
		return cap, false
	}
	return cap, true
}
func (s Server) recordReceipt(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.interactionRequest(w, r)
	if !ok {
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 20*1024))
	if err != nil {
		response(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "receipt-limit"})
		return
	}
	var in receiptInput
	if !platform.DecodeStrictJSON(raw, &in) {
		messageError(w, ErrReceiptProof)
		return
	}
	channel := r.PathValue("id")
	changed, err := s.Store.RecordReceipts(r.Context(), cap, s.ReceiptKey, channel, in.Receipts, strings.HasSuffix(r.URL.Path, "/read"))
	if err != nil {
		messageError(w, err)
		return
	}
	if changed {
		s.Hub.Wake(channel)
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}
func (s Server) messageStatus(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.interactionRequest(w, r)
	if !ok {
		return
	}
	query := r.URL.Query()
	if len(query) != 1 || len(query["ids"]) != 1 {
		channelError(w, errChannelInput)
		return
	}
	ids := strings.Split(query.Get("ids"), ",")
	if !validMessageIDs(ids) {
		channelError(w, errChannelInput)
		return
	}
	out, _, err := s.Store.ReceiptStatus(r.Context(), cap.Subject, r.PathValue("id"), ids, 0)
	if err != nil {
		channelError(w, err)
		return
	}
	response(w, http.StatusOK, map[string]any{"statuses": out})
}
func (s Server) messageDetails(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.interactionRequest(w, r)
	if !ok {
		return
	}
	query := r.URL.Query()
	var cursor int64
	var err error
	if len(query) > 1 || (len(query) == 1 && len(query["cursor"]) != 1) {
		channelError(w, errChannelInput)
		return
	}
	if len(query) == 1 {
		cursor, err = strconv.ParseInt(query.Get("cursor"), 10, 64)
		if err != nil || cursor < 0 || cursor > maxSafeSequence {
			channelError(w, errChannelInput)
			return
		}
	}
	result, err := s.MessageDetails(r.Context(), cap, r.Header.Get("X-Phara-Capability"), r.PathValue("id"), cursor)
	if err != nil {
		channelError(w, err)
		return
	}
	response(w, http.StatusOK, result)
}
func (s Server) changeReaction(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.interactionRequest(w, r)
	if !ok {
		return
	}
	emoji := r.PathValue("emoji")
	add := r.Method == http.MethodPut
	if strings.TrimSpace(emoji) != emoji || emoji == "" {
		channelError(w, errChannelInput)
		return
	}
	if add {
		var empty struct{}
		if !readChannelJSON(w, r, &empty, 256) {
			return
		}
		if err := validateChannelEmoji(r.Context(), s.channelIdentity(), emoji); err != nil {
			channelError(w, err)
			return
		}
	}
	channel, changed, err := s.Store.ChangeReaction(r.Context(), cap.Subject, r.PathValue("id"), emoji, add)
	if err != nil {
		channelError(w, err)
		return
	}
	if changed {
		s.Hub.Wake(channel)
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}
func (s Server) searchMessages(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.interactionRequest(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	if len(q["q"]) != 1 {
		channelError(w, errChannelInput)
		return
	}
	limit := 50
	var cursor int64
	var err error
	for key, values := range q {
		if len(values) != 1 {
			channelError(w, errChannelInput)
			return
		}
		switch key {
		case "q":
		case "cursor":
			cursor, err = strconv.ParseInt(values[0], 10, 64)
		case "limit":
			limit, err = strconv.Atoi(values[0])
		default:
			err = errors.New("bad search parameter")
		}
		if err != nil {
			channelError(w, errChannelInput)
			return
		}
	}
	channel := r.PathValue("id")
	page, err := s.Store.SearchMessages(r.Context(), cap.Subject, channel, q.Get("q"), cursor, limit)
	if err == nil {
		err = s.decorateMessages(r.Context(), cap, channel, page.MembershipID, page.Messages)
	}
	if err != nil {
		messageError(w, err)
		return
	}
	response(w, http.StatusOK, page)
}
func (s Server) unread(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.interactionRequest(w, r)
	if !ok {
		return
	}
	out, err := s.Store.UnreadCounts(r.Context(), cap.Subject)
	if err != nil {
		channelError(w, err)
		return
	}
	response(w, http.StatusOK, out)
}

// A shell needs only a scoped total, never channel IDs or message data.
func (s Server) unreadSummary(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.interactionRequest(w, r)
	if !ok {
		return
	}
	out, err := s.Store.UnreadCounts(r.Context(), cap.Subject)
	if err != nil {
		channelError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	response(w, http.StatusOK, map[string]any{"accountId": cap.Subject, "serverScope": cap.ServerScope, "serviceId": "messenger", "unread": out.Unread, "asOf": s.now().UTC()})
}
func (s Server) decorateEvents(ctx context.Context, cap platform.Capability, channel string, page *EventPage) error {
	messages := make([]Message, 0, len(page.Events))
	positions := make([]int, 0, len(page.Events))
	for i, event := range page.Events {
		if event.Type == "message.created" && event.Message != nil {
			messages = append(messages, *event.Message)
			positions = append(positions, i)
		}
	}
	if err := s.decorateMessages(ctx, cap, channel, page.MembershipID, messages); err != nil {
		return err
	}
	for i, pos := range positions {
		page.Events[pos].Message = &messages[i]
	}
	return nil
}
