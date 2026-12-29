package auth

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"phara/internal/visualboard"
)

type boardReferenceRead func(*http.Request, visualboard.Scope, visualboard.ReferenceReadRequest) (visualboard.LinkedReferenceView, error)

// Draft-only factory; nowhere registered in Service.Register.
func (s *Service) boardReferenceHandler(enabled bool) http.HandlerFunc {
	return boardReferenceHTTP(enabled, s.origin, s.requireAccount, s.readBoardLinkedReference)
}
func parseBoardReferenceQuery(raw string) (visualboard.ReferenceReadRequest, bool) {
	var q visualboard.ReferenceReadRequest
	if len(raw) > 512 {
		return q, false
	}
	v, e := url.ParseQuery(raw)
	if e != nil {
		return q, false
	}
	for k, vs := range v {
		if len(vs) != 1 || vs[0] == "" {
			return q, false
		}
		value := vs[0]
		switch k {
		case "boardId":
			q.BoardID = visualboard.ID(value)
		case "objectId":
			q.ObjectID = visualboard.ID(value)
		case "generation", "boardRevision", "objectRevision":
			n, ok := boardSnapshotInteger(value, 1)
			if !ok {
				return q, false
			}
			switch k {
			case "generation":
				q.Generation = n
			case "boardRevision":
				q.BoardRevision = n
			case "objectRevision":
				q.ObjectRevision = n
			}
		default:
			return q, false
		}
	}
	return q, q.Validate() == nil
}
func boardReferenceHTTP(enabled bool, origin string, authorize boardSnapshotAuth, read boardReferenceRead) http.HandlerFunc {
	unavailable := func(w http.ResponseWriter) { respond(w, http.StatusNotFound, map[string]string{"error": "board"}) }
	invalid := func(w http.ResponseWriter) {
		respond(w, http.StatusBadRequest, map[string]string{"error": "board-request"})
	}
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !enabled || origin == "" || authorize == nil || read == nil {
			unavailable(w)
			return
		}
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			respond(w, http.StatusMethodNotAllowed, map[string]string{"error": "method"})
			return
		}
		if o := r.Header.Values("Origin"); len(o) > 1 || len(o) == 1 && o[0] != origin {
			respond(w, http.StatusForbidden, map[string]string{"error": "origin"})
			return
		}
		if len(r.Header.Values("Authorization")) != 0 {
			invalidCredentials(w)
			return
		}
		if r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
			invalid(w)
			return
		}
		space, ok := boardSnapshotInteger(r.PathValue("space"), 1)
		if !ok {
			invalid(w)
			return
		}
		q, ok := parseBoardReferenceQuery(r.URL.RawQuery)
		if !ok {
			invalid(w)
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
		v, e := read(r, visualboard.Scope{AccountID: account.ID, SpaceID: space}, q)
		switch {
		case errors.Is(e, errBoardSession):
			invalidCredentials(w)
			return
		case errors.Is(e, visualboard.ErrForbidden):
			unavailable(w)
			return
		case errors.Is(e, visualboard.ErrConflict):
			respond(w, http.StatusConflict, map[string]string{"error": "board-reference-stale"})
			return
		case e != nil:
			internalError(w, e)
			return
		}
		if v.Validate(q, space) != nil {
			internalError(w, visualboard.ErrInvalid)
			return
		}
		raw, e := json.Marshal(v)
		if e != nil || len(raw)+1 > 8192 {
			internalError(w, visualboard.ErrInvalid)
			return
		}
		respond(w, http.StatusOK, json.RawMessage(raw))
	}
}
