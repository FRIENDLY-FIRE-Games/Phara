package auth

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
 "strconv"
	"phara/internal/visualboard"
)

type boardHistoryRead func(*http.Request, visualboard.Scope, visualboard.HistoryRequest) (visualboard.HistoryPage, error)

func parseBoardHistoryQuery(raw string) (visualboard.HistoryRequest, bool) {
	q := visualboard.HistoryRequest{Limit: visualboard.MaxHistoryPage}
	if len(raw) > 512 {
		return q, false
	}
	values, e := url.ParseQuery(raw)
	if e != nil {
		return q, false
	}
	for k, v := range values {
		if len(v) != 1 || v[0] == "" {
			return q, false
		}
		switch k {
		case "boardId":
			q.BoardID = visualboard.ID(v[0])
		case "generation":
			n, ok := boardSnapshotInteger(v[0], 1)
			if !ok {
				return q, false
			}
			q.Generation = n
		case "revision":
			n, ok := boardSnapshotInteger(v[0], 0)
			if !ok {
				return q, false
			}
			q.Revision = n
		case "before":
			n,ok:=boardSnapshotInteger(v[0],1);if !ok{return q,false};q.Before=n
		case "limit":
			n, ok := boardSnapshotInteger(v[0], 1)
			if !ok || n > visualboard.MaxHistoryPage {
				return q, false
			}
			q.Limit = int(n)
		default:
			return q, false
		}
	}
	return q, values.Has("revision") && q.Validate() == nil
}

// Default-off Board read runtime only. Exact cookie and bound account, current transaction
// authorization, same-origin GET only, no operation/client/source metadata.
func (s *Service) boardHistoryHandler(enabled bool) http.HandlerFunc {
	return boardHistoryHTTP(enabled, s.origin, s.requireAccount, func(r *http.Request, scope visualboard.Scope, q visualboard.HistoryRequest) (visualboard.HistoryPage, error) {
		repo, e := s.boardRepository(r, scope)
		if e != nil {
			return visualboard.HistoryPage{}, e
		}
		return repo.ReadHistoryPage(r.Context(), scope, q)
	})
}
func boardHistoryHTTP(enabled bool, origin string, authorize boardSnapshotAuth, read boardHistoryRead) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		unavailable := func() { respond(w, http.StatusNotFound, map[string]string{"error": "board"}) }
		invalid := func() { respond(w, http.StatusBadRequest, map[string]string{"error": "board-request"}) }
		if !enabled || origin == "" || authorize == nil || read == nil {
			unavailable()
			return
		}
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			respond(w, http.StatusMethodNotAllowed, map[string]string{"error": "method"})
			return
		}
		if origins := r.Header.Values("Origin"); len(origins) > 1 || len(origins) == 1 && origins[0] != origin {
			respond(w, http.StatusForbidden, map[string]string{"error": "origin"})
			return
		}
		if len(r.Header.Values("Authorization")) != 0 {
			invalidCredentials(w)
			return
		}
		if r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
			invalid()
			return
		}
		space, ok := boardSnapshotInteger(r.PathValue("space"), 1)
		if !ok {
			invalid()
			return
		}
		q, ok := parseBoardHistoryQuery(r.URL.RawQuery)
		if !ok {
			invalid()
			return
		}
		account, ok := authorize(w, r)
		if !ok {
			return
		}
		actors:=r.Header.Values("X-Phara-Account")
		if account.ID < 1 || account.ID > visualboard.MaxWireInteger || len(actors)!=1 || actors[0]!=strconv.FormatInt(account.ID,10) {
			invalidCredentials(w)
			return
		}
		p, e := read(r, visualboard.Scope{AccountID: account.ID, SpaceID: space}, q)
		switch {
		case errors.Is(e, errBoardSession):
			invalidCredentials(w)
			return
		case errors.Is(e, visualboard.ErrForbidden):
			unavailable()
			return
		case errors.Is(e, visualboard.ErrConflict):
			respond(w, http.StatusConflict, map[string]string{"error": "board-history-stale"})
			return
		case e != nil:
			internalError(w, e)
			return
		}
		if p.Validate(space, q) != nil {
			internalError(w, visualboard.ErrInvalid)
			return
		}
		raw, e := json.Marshal(p)
		if e != nil || len(raw)+1 > visualboard.MaxSnapshotBytes {
			internalError(w, visualboard.ErrInvalid)
			return
		}
		respond(w, http.StatusOK, json.RawMessage(raw))
	}
}
