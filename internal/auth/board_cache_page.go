package auth

import (
	"encoding/json"
	"errors"
	"net/http"
	"reflect"

	"phara/internal/visualboard"
)

// One small complete read-only scene. No cursors or renderer supplied board
// identity, no operation/history/comment/lease state. Larger boards use the
// existing authorized pagination. Each read checks the live account/session,
// and the final structural recheck rejects mixed generation/revision/ACL.
type boardCacheBundle struct {
	Snapshot visualboard.SnapshotPage     `json:"snapshot"`
	Labels   visualboard.PresentationPage `json:"labels"`
	Lines    visualboard.PresentationPage `json:"lines"`
}

const boardCacheLimit = 384 << 10

func readBoardCacheBundle(r *http.Request, scope visualboard.Scope, read boardSnapshotRead, present boardPresentationRead) (boardCacheBundle, error) {
	var out boardCacheBundle
	first := visualboard.SnapshotRequest{Limit: visualboard.MaxSnapshotPage}
	var e error
	out.Snapshot, e = read(r, scope, first)
	if e != nil {
		return out, e
	}
	if out.Snapshot.Validate(scope.SpaceID, first) != nil || out.Snapshot.NextAfter != "" {
		return out, visualboard.ErrConflict
	}
	b := out.Snapshot.Board
	for _, lane := range []struct {
		kind   string
		target *visualboard.PresentationPage
	}{{"labels", &out.Labels}, {"lines", &out.Lines}} {
		q := visualboard.PresentationPageRequest{BoardID: b.ID, Generation: b.Generation, Revision: b.Revision, Kind: lane.kind, Limit: visualboard.MaxPresentationPage}
		*lane.target, e = present(r, scope, q)
		if e != nil {
			return out, e
		}
		if lane.target.Validate(scope.SpaceID, q) != nil || lane.target.NextAfter != "" {
			return out, visualboard.ErrConflict
		}
	}
	final, e := read(r, scope, first)
	if e != nil {
		return out, e
	}
	if !reflect.DeepEqual(final, out.Snapshot) {
		return out, visualboard.ErrConflict
	}
	raw, e := json.Marshal(out)
	if e != nil || len(raw) > boardCacheLimit {
		return out, visualboard.ErrConflict
	}
	return out, nil
}

func (s *Service) boardCacheHandler() http.HandlerFunc {
	return boardCacheHTTP(s.origin, s.requireAccount, func(r *http.Request, scope visualboard.Scope, q visualboard.SnapshotRequest) (visualboard.SnapshotPage, error) {
		repo, e := s.boardRepository(r, scope)
		if e != nil {
			return visualboard.SnapshotPage{}, e
		}
		return repo.ReadSnapshot(r.Context(), scope, q)
	}, func(r *http.Request, scope visualboard.Scope, q visualboard.PresentationPageRequest) (visualboard.PresentationPage, error) {
		repo, e := s.boardRepository(r, scope)
		if e != nil {
			return visualboard.PresentationPage{}, e
		}
		return repo.ReadPresentationPage(r.Context(), scope, q)
	})
}
func boardCacheHTTP(origin string, auth boardSnapshotAuth, read boardSnapshotRead, present boardPresentationRead) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		absent := func() { respond(w, http.StatusNotFound, map[string]string{"error": "board"}) }
		if r.Method != http.MethodGet || r.URL.RawQuery != "" || r.URL.ForceQuery || r.ContentLength != 0 || len(r.TransferEncoding) != 0 || len(r.Header.Values("Authorization")) != 0 || len(r.Header.Values("X-Phara-Board-Page-Cache")) != 1 || r.Header.Get("X-Phara-Board-Page-Cache") != "1" {
			absent()
			return
		}
		if origins := r.Header.Values("Origin"); len(origins) > 1 || len(origins) == 1 && origins[0] != origin {
			absent()
			return
		}
		space, ok := boardSnapshotInteger(r.PathValue("space"), 1)
		if !ok {
			absent()
			return
		}
		account, ok := auth(w, r)
		if !ok {
			return
		}
		if account.ID < 1 {
			invalidCredentials(w)
			return
		}
		page, e := readBoardCacheBundle(r, visualboard.Scope{AccountID: account.ID, SpaceID: space}, read, present)
		switch {
		case errors.Is(e, errBoardSession):
			invalidCredentials(w)
			return
		case errors.Is(e, visualboard.ErrForbidden):
			absent()
			return
		case errors.Is(e, visualboard.ErrConflict):
			respond(w, http.StatusConflict, map[string]string{"error": "board-cache-fallback"})
			return
		case e != nil:
			internalError(w, e)
			return
		}
		// The tag role selects the actual effective editing projection (not a grant);
		// full current access flags and all scene bytes participate in the hash.
		role := "reader"
		if page.Snapshot.Access.CanEdit {
			role = "editor"
		}
		respondAuthorizedScopedPage(w, r, account.ID, space, role, page, "X-Phara-Board-Page-Cache", "phara-board-page-v1")
	}
}
