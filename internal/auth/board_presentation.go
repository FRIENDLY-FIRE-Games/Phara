package auth

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"phara/internal/visualboard"
)

type boardPresentationRead func(*http.Request, visualboard.Scope, visualboard.PresentationPageRequest) (visualboard.PresentationPage, error)

func parseBoardPresentationQuery(raw string) (visualboard.PresentationPageRequest, bool) {
	q := visualboard.PresentationPageRequest{Limit: visualboard.MaxPresentationPage}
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
		case "kind":
			q.Kind = v[0]
		case "after":
			q.After = visualboard.ID(v[0])
		case "limit":
			n, ok := boardSnapshotInteger(v[0], 1)
			if !ok || n > visualboard.MaxPresentationPage {
				return q, false
			}
			q.Limit = int(n)
		default:
			return q, false
		}
	}
	return q, values.Has("revision") && q.Validate() == nil
}

// Unregistered, default off. Exact cookie account and current transaction
// authorization dependency, same-origin GET only, no source metadata.
func (s *Service) boardPresentationHandler(enabled bool) http.HandlerFunc {
	return boardPresentationHTTP(enabled, s.origin, s.requireAccount, func(r *http.Request, scope visualboard.Scope, q visualboard.PresentationPageRequest) (visualboard.PresentationPage, error) {
		repo, e := s.boardRepository(r, scope)
		if e != nil {
			return visualboard.PresentationPage{}, e
		}
		return repo.ReadPresentationPage(r.Context(), scope, q)
	})
}
func boardPresentationHTTP(enabled bool, origin string, authorize boardSnapshotAuth, read boardPresentationRead) http.HandlerFunc {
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
		q, ok := parseBoardPresentationQuery(r.URL.RawQuery)
		if !ok {
			invalid()
			return
		}
		account, ok := authorize(w, r)
		if !ok {
			return
		}
		if account.ID < 1 || account.ID > visualboard.MaxWireInteger {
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
			respond(w, http.StatusConflict, map[string]string{"error": "board-presentation-stale"})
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
