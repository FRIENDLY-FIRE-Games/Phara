package messenger

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"

	"phara/internal/platform"
)

func messageError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrMessageReference), errors.Is(err, ErrReceiptProof), errors.Is(err, ErrMessageBody), errors.Is(err, ErrMessageMention), errors.Is(err, ErrMessageEmoji):
		response(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	case errors.Is(err, ErrMessageConflict), errors.Is(err, ErrMessageCursor):
		response(w, http.StatusConflict, map[string]string{"error": err.Error()})
	default:
		channelError(w, err)
	}
}
func messageQuery(r *http.Request, cursor string) (int64, int, bool) {
	q := r.URL.Query()
	limit := 50
	var position int64
	if values, exists := q["limit"]; exists {
		if len(values) != 1 {
			return 0, 0, false
		}
		parsed, err := strconv.Atoi(values[0])
		if err != nil {
			return 0, 0, false
		}
		limit = parsed
	}
	if values, exists := q[cursor]; exists {
		if len(values) != 1 {
			return 0, 0, false
		}
		parsed, err := strconv.ParseInt(values[0], 10, 64)
		if err != nil {
			return 0, 0, false
		}
		position = parsed
	}
	for key := range q {
		if key != "limit" && key != cursor {
			return 0, 0, false
		}
	}
	return position, limit, validPage(limit, position)
}
func (s Server) registerMessages(mux *http.ServeMux) {
	const base = "/api/messenger/v1"
	mux.HandleFunc("GET "+base+"/channels/{id}/messages", s.messageHistory)
	mux.HandleFunc("POST "+base+"/channels/{id}/messages", s.sendMessage)
	mux.HandleFunc("GET "+base+"/channels/{id}/events", s.messageEvents)
	mux.HandleFunc("GET "+base+"/ws", s.messageSocket)
}
func (s Server) messageHistory(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.channelRequest(w, r)
	if !ok {
		return
	}
	before, limit, ok := messageQuery(r, "before")
	if !ok {
		messageError(w, ErrMessageCursor)
		return
	}
	page, err := s.Store.MessageHistory(r.Context(), cap.Subject, r.PathValue("id"), before, limit)
	if err == nil {
		err = s.decorateMessages(r.Context(), cap, r.PathValue("id"), page.MembershipID, page.Messages)
	}
	if err != nil {
		messageError(w, err)
		return
	}
	response(w, http.StatusOK, page)
}
func (s Server) messageEvents(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.channelRequest(w, r)
	if !ok {
		return
	}
	after, limit, ok := messageQuery(r, "after")
	if !ok {
		messageError(w, ErrMessageCursor)
		return
	}
	page, err := s.Store.MessageReplay(r.Context(), cap.Subject, r.PathValue("id"), after, limit, 0)
	if err == nil {
		err = s.decorateEvents(r.Context(), cap, r.PathValue("id"), &page)
	}
	if err != nil {
		messageError(w, err)
		return
	}
	response(w, http.StatusOK, page)
}
func (s Server) sendMessage(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.channelRequest(w, r)
	if !ok {
		return
	}
	if !s.Hub.AllowSend(cap.Subject, s.now()) {
		w.Header().Set("Retry-After", "1")
		response(w, http.StatusTooManyRequests, map[string]string{"error": "message-rate"})
		return
	}
	contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if contentType != "application/json" {
		response(w, http.StatusUnsupportedMediaType, map[string]string{"error": "json"})
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxMessageJSON+2048))
	if err != nil {
		response(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "message-limit"})
		return
	}
	var input MessageInput
	if !platform.DecodeStrictJSON(raw, &input) {
		messageError(w, ErrMessageBody)
		return
	}
	result, err := s.Store.SendMessage(r.Context(), cap, r.Header.Get("X-Phara-Capability"), r.PathValue("id"), input, s.channelIdentity(), s.Identity)
	if err != nil {
		messageError(w, err)
		return
	}
	messages := []Message{result.Message}
	if err = s.decorateMessages(r.Context(), cap, result.Message.ChannelID, 0, messages); err != nil {
		messageError(w, err)
		return
	}
	result.Message = messages[0]
	if !result.Duplicate {
		s.Hub.Wake(result.Message.ChannelID)
		response(w, http.StatusCreated, result)
		return
	}
	response(w, http.StatusOK, result)
}
