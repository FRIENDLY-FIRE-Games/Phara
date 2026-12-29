package auth

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
	"phara/internal/visualboard"
)

// Only the existing canonical task update service performs the source write.
// Recheck source editor in the same transaction holding current workspace,
// account/session, board policy, board and reference binding locks. Never load
// private task detail into the Board response or bypass task transition rules.
func (s *Service) updateBoardSourceStatus(ctx context.Context, tx pgx.Tx, v visualboard.Viewer, b visualboard.SourceBinding, version, status int64) (int64, error) {
	if !v.Active || !v.Human || v.Role != visualboard.Editor || b.Kind != visualboard.TaskSource || b.SpaceID != v.SpaceID {
		return 0, visualboard.ErrForbidden
	}
	role, e := libraryRole(ctx, tx, v.AccountID, b.SpaceID)
	if errors.Is(e, pgx.ErrNoRows) || e == nil && role != "editor" {
		return 0, visualboard.ErrForbidden
	}
	if e != nil {
		return 0, e
	}
	card, e := s.updateTaskRecord(ctx, tx, v.AccountID, b.SpaceID, b.TargetID, taskUpdateInput{Version: version, StatusID: &status})
	if errors.Is(e, errTaskConflict) || errors.Is(e, errTaskArchived) {
		return 0, visualboard.ErrConflict
	}
	if errors.Is(e, errTaskStatus) || errors.Is(e, errTaskTransitionForbidden) {
		return 0, visualboard.ErrInvalid
	}
	var field *taskFieldValidationError
	var input taskInputError
	if errors.As(e, &field) || errors.As(e, &input) {
		return 0, visualboard.ErrInvalid
	}
	if e != nil {
		return 0, e
	}
	return card.Version, nil
}

type boardStatusWrite func(*http.Request, visualboard.Scope, visualboard.TaskStatusRequest) (int64, error)

// Draft only; deliberately not installed on Service.Register.
func (s *Service) boardReferenceStatusHandler(enabled bool) http.HandlerFunc {
	return boardReferenceStatusHTTP(enabled && !s.tasksDisabled, s.origin, s.requireAccount, func(r *http.Request, scope visualboard.Scope, q visualboard.TaskStatusRequest) (int64, error) {
		repo, e := s.boardRepository(r, scope)
		if e != nil {
			return 0, e
		}
		return repo.UpdateLinkedTaskStatus(r.Context(), scope, q, s.updateBoardSourceStatus)
	})
}

var boardStatusKeys = map[string]bool{"boardId": true, "generation": true, "boardRevision": true, "objectId": true, "objectRevision": true, "sourceVersion": true, "statusId": true}

type boardStatusWire struct {
	BoardID        visualboard.ID `json:"boardId"`
	Generation     int64          `json:"generation"`
	BoardRevision  int64          `json:"boardRevision"`
	ObjectID       visualboard.ID `json:"objectId"`
	ObjectRevision int64          `json:"objectRevision"`
	SourceVersion  int64          `json:"sourceVersion"`
	StatusID       int64          `json:"statusId"`
}

func boardReferenceStatusHTTP(enabled bool, origin string, authorize boardSnapshotAuth, write boardStatusWrite) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		deny := func() { respond(w, 404, map[string]string{"error": "board"}) }
		invalid := func() { respond(w, 400, map[string]string{"error": "board-request"}) }
		if !enabled || origin == "" || authorize == nil || write == nil {
			deny()
			return
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			respond(w, 405, map[string]string{"error": "method"})
			return
		}
		if o := r.Header.Values("Origin"); len(o) != 1 || o[0] != origin {
			respond(w, 403, map[string]string{"error": "origin"})
			return
		}
		if len(r.Header.Values("Authorization")) != 0 {
			invalidCredentials(w)
			return
		}
		if r.URL.RawQuery != "" {
			invalid()
			return
		}
		space, ok := boardSnapshotInteger(r.PathValue("space"), 1)
		if !ok {
			invalid()
			return
		}
		var body boardStatusWire
		if !readBoardTypedJSON(w, r, &body, 1024, boardStatusKeys) {
			return
		}
		q := visualboard.TaskStatusRequest{Reference: visualboard.ReferenceReadRequest{BoardID: body.BoardID, Generation: body.Generation, BoardRevision: body.BoardRevision, ObjectID: body.ObjectID, ObjectRevision: body.ObjectRevision}, SourceVersion: body.SourceVersion, StatusID: body.StatusID}
		if q.Validate() != nil {
			invalid()
			return
		}
		account, ok := authorize(w, r)
		if !ok {
			return
		}
		if bound := r.Header.Values("X-Phara-Account"); account.ID < 1 || account.ID > visualboard.MaxWireInteger || len(bound) != 1 || bound[0] != strconv.FormatInt(account.ID, 10) {
			invalidCredentials(w)
			return
		}
		version, e := write(r, visualboard.Scope{AccountID: account.ID, SpaceID: space}, q)
		switch {
		case errors.Is(e, errBoardSession):
			invalidCredentials(w)
		case errors.Is(e, visualboard.ErrForbidden):
			deny()
		case errors.Is(e, visualboard.ErrConflict):
			respond(w, 409, map[string]string{"error": "board-reference-stale"})
		case errors.Is(e, visualboard.ErrInvalid):
			invalid()
		case e != nil:
			internalError(w, e)
		case version != q.SourceVersion+1:
			internalError(w, visualboard.ErrInvalid)
		default:
			respond(w, 200, map[string]int64{"sourceVersion": version})
		}
	}
}
