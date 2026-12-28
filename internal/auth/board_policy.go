package auth

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
	"phara/internal/visualboard"
)

type boardPolicyWire struct {
	ExpectedRevision *int64 `json:"expectedRevision"`
	Enabled          *bool  `json:"enabled"`
	AllowView        *bool  `json:"allowView"`
	AllowComment     *bool  `json:"allowComment"`
	AllowEdit        *bool  `json:"allowEdit"`
	Confirm          *bool  `json:"confirm"`
}

var boardPolicyKeys = map[string]bool{"expectedRevision": true, "enabled": true, "allowView": true, "allowComment": true, "allowEdit": true, "confirm": true}

func (w boardPolicyWire) domain() (visualboard.PolicyChange, error) {
	if w.ExpectedRevision == nil || w.Enabled == nil || w.AllowView == nil || w.AllowComment == nil || w.AllowEdit == nil || w.Confirm == nil {
		return visualboard.PolicyChange{}, visualboard.ErrInvalid
	}
	q := visualboard.PolicyChange{ExpectedRevision: *w.ExpectedRevision, Enabled: *w.Enabled, AllowView: *w.AllowView, AllowComment: *w.AllowComment, AllowEdit: *w.AllowEdit, Confirm: *w.Confirm}
	return q, q.Validate()
}

// Unregistered manager-only policy lifecycle. Read runtime flag does NOT
// enable this or any structural/comment mutation. Separate activation review.
func (s *Service) boardPolicyHandler(enabled bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		deny := func() { respond(w, 404, map[string]string{"error": "board"}) }
		invalid := func() { respond(w, 400, map[string]string{"error": "board-request"}) }
		fail := func(e error) {
			switch {
			case errors.Is(e, errBoardSession):
				invalidCredentials(w)
			case errors.Is(e, visualboard.ErrForbidden):
				deny()
			case errors.Is(e, visualboard.ErrConflict):
				respond(w, 409, map[string]string{"error": "board-policy-conflict"})
			case errors.Is(e, visualboard.ErrInvalid):
				invalid()
			default:
				internalError(w, e)
			}
		}
		if !enabled || s.origin == "" {
			deny()
			return
		}
		if r.Method != "GET" && r.Method != "PUT" {
			w.Header().Set("Allow", "GET, PUT")
			respond(w, 405, map[string]string{"error": "method"})
			return
		}
		origins := r.Header.Values("Origin")
		if len(origins) > 1 || len(origins) == 1 && origins[0] != s.origin || r.Method == "PUT" && len(origins) != 1 {
			respond(w, 403, map[string]string{"error": "origin"})
			return
		}
		if len(r.Header.Values("Authorization")) != 0 {
			invalidCredentials(w)
			return
		}
		if r.URL.RawQuery != "" || r.URL.ForceQuery || r.Method == "GET" && (r.ContentLength != 0 || len(r.TransferEncoding) != 0) {
			invalid()
			return
		}
		space, ok := boardSnapshotInteger(r.PathValue("space"), 1)
		if !ok {
			invalid()
			return
		}
		a, ok := s.requireAccount(w, r)
		if !ok {
			return
		}
		actors := r.Header.Values("X-Phara-Account")
		if a.ID < 1 || a.ID > visualboard.MaxWireInteger || len(actors) != 1 || actors[0] != strconv.FormatInt(a.ID, 10) {
			invalidCredentials(w)
			return
		}
		scope := visualboard.Scope{AccountID: a.ID, SpaceID: space}
		repo, e := s.boardRepository(r, scope)
		if e != nil {
			fail(e)
			return
		}
		var result visualboard.PolicyState
		if r.Method == "GET" {
			result, e = repo.ReadBoardPolicy(r.Context(), scope)
		} else {
			var wire boardPolicyWire
			if !readBoardTypedJSON(w, r, &wire, 1024, boardPolicyKeys) {
				return
			}
			q, e := wire.domain()
			if e != nil {
				invalid()
				return
			}
			result, e = repo.ChangeBoardPolicy(r.Context(), scope, q, func(ctx context.Context, tx pgx.Tx, current visualboard.Scope, before, after visualboard.PolicyState) error {
				return recordAudit(ctx, tx, s.now(), auditEvent{actor: current.AccountID, space: current.SpaceID, object: current.SpaceID, related: after.Revision, kind: "space", action: "board.policy.set", origin: "web"})
			})
			if e != nil {
				fail(e)
				return
			}
			respond(w, 200, result)
			return
		}
		if e != nil {
			fail(e)
			return
		}
		respond(w, 200, result)
	}
}
