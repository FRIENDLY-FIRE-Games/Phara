package auth

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"phara/internal/visualboard"
)

type boardVersionQuery struct {
	board, version visualboard.ID
	generation     int64
}
type boardVersionList func(*http.Request, visualboard.Scope, boardVersionQuery) ([]visualboard.NamedVersionMeta, error)
type boardVersionRead func(*http.Request, visualboard.Scope, boardVersionQuery) (visualboard.NamedVersion, error)

// Read-only factory, deliberately absent from Service.Register; no save or
// restore endpoint and no production migration/config enable.
func (s *Service) boardVersionsHandler(enabled bool) http.HandlerFunc {
	return boardVersionsHTTP(enabled, s.origin, s.requireAccount, func(r *http.Request, scope visualboard.Scope, q boardVersionQuery) ([]visualboard.NamedVersionMeta, error) {
		repo, e := s.boardRepository(r, scope)
		if e != nil {
			return nil, e
		}
		return repo.ListNamedVersions(r.Context(), scope, q.board, q.generation)
	}, func(r *http.Request, scope visualboard.Scope, q boardVersionQuery) (visualboard.NamedVersion, error) {
		repo, e := s.boardRepository(r, scope)
		if e != nil {
			return visualboard.NamedVersion{}, e
		}
		return repo.ReadNamedVersion(r.Context(), scope, q.board, q.generation, q.version)
	})
}
func parseBoardVersionQuery(raw string) (boardVersionQuery, bool) {
	var q boardVersionQuery
	if len(raw) > 256 {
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
			q.board = visualboard.ID(v[0])
		case "versionId":
			q.version = visualboard.ID(v[0])
		case "generation":
			n, ok := boardSnapshotInteger(v[0], 1)
			if !ok {
				return q, false
			}
			q.generation = n
		default:
			return q, false
		}
	}
	return q, q.board.Valid() && q.generation > 0 && (q.version == "" || q.version.Valid())
}
func boardVersionsHTTP(enabled bool, origin string, authorize boardSnapshotAuth, list boardVersionList, read boardVersionRead) http.HandlerFunc {
	unavailable := func(w http.ResponseWriter) { respond(w, http.StatusNotFound, map[string]string{"error": "board"}) }
	invalid := func(w http.ResponseWriter) {
		respond(w, http.StatusBadRequest, map[string]string{"error": "board-request"})
	}
	failure := func(w http.ResponseWriter, e error) {
		switch {
		case errors.Is(e, errBoardSession):
			invalidCredentials(w)
		case errors.Is(e, visualboard.ErrForbidden):
			unavailable(w)
		case errors.Is(e, visualboard.ErrConflict):
			respond(w, http.StatusConflict, map[string]string{"error": "board-version-stale"})
		default:
			internalError(w, e)
		}
	}
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if !enabled || origin == "" || authorize == nil || list == nil || read == nil {
			unavailable(w)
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
			invalid(w)
			return
		}
		space, ok := boardSnapshotInteger(r.PathValue("space"), 1)
		if !ok {
			invalid(w)
			return
		}
		q, ok := parseBoardVersionQuery(r.URL.RawQuery)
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
		scope := visualboard.Scope{AccountID: account.ID, SpaceID: space}
		var output any
		if q.version == "" {
			items, e := list(r, scope, q)
			if e != nil {
				failure(w, e)
				return
			}
			if items == nil || len(items) > visualboard.MaxNamedVersions {
				internalError(w, visualboard.ErrInvalid)
				return
			}
			seen := map[visualboard.ID]bool{}
			for i, m := range items {
				if m.Validate(q.board, q.generation) != nil || seen[m.ID] || i > 0 && (m.CreatedAt.Before(items[i-1].CreatedAt) || m.CreatedAt.Equal(items[i-1].CreatedAt) && m.ID <= items[i-1].ID) {
					internalError(w, visualboard.ErrInvalid)
					return
				}
				seen[m.ID] = true
			}
			output = struct {
				BoardID    visualboard.ID                 `json:"boardId"`
				Generation int64                          `json:"generation"`
				Kind       string                         `json:"kind"`
				Versions   []visualboard.NamedVersionMeta `json:"versions"`
			}{q.board, q.generation, "native-geometry", items}
		} else {
			item, e := read(r, scope, q)
			if e != nil {
				failure(w, e)
				return
			}
			if item.Validate(space, q.board, q.generation, q.version) != nil {
				internalError(w, visualboard.ErrInvalid)
				return
			}
			output = struct {
				BoardID    visualboard.ID           `json:"boardId"`
				Generation int64                    `json:"generation"`
				Kind       string                   `json:"kind"`
				Version    visualboard.NamedVersion `json:"version"`
			}{q.board, q.generation, "native-geometry", item}
		}
		raw, e := json.Marshal(output)
		if e != nil || len(raw)+1 > visualboard.MaxNamedVersionBytes+4096 {
			internalError(w, visualboard.ErrInvalid)
			return
		}
		respond(w, http.StatusOK, json.RawMessage(raw))
	}
}
