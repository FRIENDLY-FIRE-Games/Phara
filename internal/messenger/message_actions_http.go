package messenger

import (
	"net/http"
	"strconv"
	"strings"
)

func (s Server) registerMessageActions(mux *http.ServeMux) {
	const base = "/api/messenger/v1/channels/{id}"
	mux.HandleFunc("GET "+base+"/message-contexts", s.messageContexts)
	mux.HandleFunc("GET "+base+"/threads/{root}/messages", s.threadHistory)
	mux.HandleFunc("GET "+base+"/pins", s.channelPins)
	mux.HandleFunc("PUT "+base+"/pins/{messageId}", s.changePin)
	mux.HandleFunc("DELETE "+base+"/pins/{messageId}", s.changePin)
	mux.HandleFunc("GET "+base+"/messages/{messageId}", s.messageByID)
	mux.HandleFunc("POST "+base+"/messages/{messageId}/hide", s.hideMessage)
	mux.HandleFunc("DELETE "+base+"/messages/{messageId}", s.deleteMessage)
}
func (s Server) messageContexts(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.channelRequest(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	if len(q) != 1 || len(q["ids"]) != 1 || len(q.Get("ids")) > 3700 {
		messageError(w, ErrMessageReference)
		return
	}
	revision, err := s.Store.ContextRevision(r.Context(), cap.Subject)
	if err != nil {
		messageError(w, err)
		return
	}
	contexts, err := s.Store.MessageContexts(r.Context(), cap.Subject, r.PathValue("id"), strings.Split(q.Get("ids"), ","))
	if err != nil {
		messageError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	response(w, http.StatusOK, map[string]any{"contexts": contexts, "revision": revision})
}
func (s Server) threadHistory(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.channelRequest(w, r)
	if !ok {
		return
	}
	before, limit, ok := messageQuery(r, "before")
	if !ok {
		messageError(w, ErrMessageCursor)
		return
	}
	page, err := s.Store.ThreadHistory(r.Context(), cap.Subject, r.PathValue("id"), r.PathValue("root"), before, limit)
	if err == nil {
		err = s.decorateMessages(r.Context(), cap, r.PathValue("id"), page.MembershipID, page.Messages)
	}
	if err != nil {
		messageError(w, err)
		return
	}
	if threadCacheRequested(r, r.PathValue("id"), r.PathValue("root"), before, limit) {
		if err = s.Store.recheckThreadCache(r.Context(), cap, r.PathValue("id"), page); err != nil {
			messageError(w, err)
			return
		}
		s.writeThreadCache(w, r, cap, r.PathValue("id"), page)
		return
	}
	response(w, http.StatusOK, page)
}
func (s Server) channelPins(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.channelRequest(w, r)
	if !ok {
		return
	}
	pins, err := s.Store.ChannelPins(r.Context(), cap.Subject, r.PathValue("id"))
	if err != nil {
		messageError(w, err)
		return
	}
	response(w, http.StatusOK, map[string]any{"pins": pins})
}
func (s Server) changePin(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.channelRequest(w, r)
	if !ok {
		return
	}
	if err := s.Store.SetMessagePin(r.Context(), cap, r.PathValue("id"), r.PathValue("messageId"), r.Method == http.MethodPut); err != nil {
		messageError(w, err)
		return
	}
	s.Hub.Wake(r.PathValue("id"))
	w.WriteHeader(http.StatusNoContent)
}
func (s Server) hideMessage(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.channelRequest(w, r)
	if !ok {
		return
	}
	if err := s.Store.HideMessage(r.Context(), cap, r.PathValue("id"), r.PathValue("messageId")); err != nil {
		messageError(w, err)
		return
	}
	s.Hub.Wake(r.PathValue("id"))
	w.WriteHeader(http.StatusNoContent)
}
func (s Server) deleteMessage(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.channelRequest(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	if len(q) != 1 || len(q["version"]) != 1 {
		messageError(w, ErrMessageReference)
		return
	}
	version, err := strconv.ParseInt(q.Get("version"), 10, 64)
	if err != nil {
		messageError(w, ErrMessageReference)
		return
	}
	if err = s.Store.DeleteMessage(r.Context(), cap, r.PathValue("id"), r.PathValue("messageId"), version); err != nil {
		messageError(w, err)
		return
	}
	s.Hub.Wake(r.PathValue("id"))
	w.WriteHeader(http.StatusNoContent)
}

func (s Server) messageByID(w http.ResponseWriter, r *http.Request) {
	cap, ok := s.channelRequest(w, r)
	if !ok {
		return
	}
	m, err := s.Store.MessageByID(r.Context(), cap.Subject, r.PathValue("id"), r.PathValue("messageId"))
	if err == nil {
		messages := []Message{m}
		err = s.decorateMessages(r.Context(), cap, r.PathValue("id"), 0, messages)
		m = messages[0]
	}
	if err != nil {
		messageError(w, err)
		return
	}
	response(w, http.StatusOK, map[string]any{"message": m})
}
