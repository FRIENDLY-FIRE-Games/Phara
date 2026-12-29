package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/jackc/pgx/v5"
	"phara/internal/visualboard"
)

// Read and lock exact source task, then use the existing workflow candidate
// query and canonical task mutation preview, with no writes or private detail
// returned. Preview checks required field validity as well as transition rules.
func (s *Service) boardSourceStatusOptions(ctx context.Context, tx pgx.Tx, v visualboard.Viewer, b visualboard.SourceBinding, version int64) ([]visualboard.TaskStatusOption, error) {
	if !v.Active || !v.Human || v.Role != visualboard.Editor || b.Kind != visualboard.TaskSource || b.SpaceID != v.SpaceID {
		return nil, visualboard.ErrForbidden
	}
	role, e := libraryRole(ctx, tx, v.AccountID, b.SpaceID)
	if errors.Is(e, pgx.ErrNoRows) || e == nil && role != "editor" {
		return nil, visualboard.ErrForbidden
	}
	if e != nil {
		return nil, e
	}
	var current, status int64
	var archived bool
	e = tx.QueryRow(ctx, `SELECT version,status_id,archived FROM phara_tasks WHERE id=$1 AND space_id=$2 FOR SHARE`, b.TargetID, b.SpaceID).Scan(&current, &status, &archived)
	if e != nil {
		return nil, e
	}
	if current != version || archived {
		return nil, visualboard.ErrConflict
	}
	rows, e := tx.Query(ctx, taskStatusOptions+` ORDER BY st.position,st.id LIMIT 17`, b.SpaceID)
	if e != nil {
		return nil, e
	}
	candidates := []visualboard.TaskStatusOption{}
	for rows.Next() {
		var o visualboard.TaskStatusOption
		var start, completed bool
		if e = rows.Scan(&o.ID, &o.Name, &start, &completed); e != nil {
			rows.Close()
			return nil, e
		}
		candidates = append(candidates, o)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, e
	}
	if len(candidates) > maxTaskStatuses {
		return nil, visualboard.ErrInvalid
	}
	out := []visualboard.TaskStatusOption{}
	for _, o := range candidates {
		if o.ID == status {
			continue
		}
		card, e := s.updateTaskRecord(ctx, tx, v.AccountID, b.SpaceID, b.TargetID, taskUpdateInput{Version: version, StatusID: &o.ID, preview: true})
		if errors.Is(e, errTaskTransitionForbidden) || errors.Is(e, errTaskStatus) {
			continue
		}
		var field *taskFieldValidationError
		var input taskInputError
		if errors.As(e, &field) || errors.As(e, &input) {
			return []visualboard.TaskStatusOption{}, nil
		}
		if e != nil {
			return nil, e
		}
		if card.Version != version+1 {
			return nil, visualboard.ErrInvalid
		}
		out = append(out, o)
	}
	return out, nil
}

type boardStatusOptionsRead func(*http.Request, visualboard.Scope, visualboard.TaskStatusOptionsRequest) (visualboard.TaskStatusOptions, error)

func (s *Service) boardReferenceStatusOptionsHandler(enabled bool) http.HandlerFunc {
	return boardReferenceStatusOptionsHTTP(enabled && !s.tasksDisabled, s.origin, s.requireAccount, func(r *http.Request, scope visualboard.Scope, q visualboard.TaskStatusOptionsRequest) (visualboard.TaskStatusOptions, error) {
		repo, e := s.boardRepository(r, scope)
		if e != nil {
			return visualboard.TaskStatusOptions{}, e
		}
		return repo.ReadLinkedTaskStatusOptions(r.Context(), scope, q, s.boardSourceStatusOptions)
	})
}
func parseBoardStatusOptionsQuery(raw string) (visualboard.TaskStatusOptionsRequest, bool) {
	var out visualboard.TaskStatusOptionsRequest
	if len(raw) > 512 {
		return out, false
	}
	v, e := url.ParseQuery(raw)
	if e != nil || len(v["sourceVersion"]) != 1 {
		return out, false
	}
	n, ok := boardSnapshotInteger(v["sourceVersion"][0], 1)
	if !ok {
		return out, false
	}
	v.Del("sourceVersion")
	q, ok := parseBoardReferenceQuery(v.Encode())
	out = visualboard.TaskStatusOptionsRequest{Reference: q, SourceVersion: n}
	return out, ok && out.Validate() == nil
}
func boardReferenceStatusOptionsHTTP(enabled bool, origin string, authorize boardSnapshotAuth, read boardStatusOptionsRead) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		deny := func() { respond(w, 404, map[string]string{"error": "board"}) }
		invalid := func() { respond(w, 400, map[string]string{"error": "board-request"}) }
		if !enabled || origin == "" || authorize == nil || read == nil {
			deny()
			return
		}
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", "GET")
			respond(w, 405, map[string]string{"error": "method"})
			return
		}
		if o := r.Header.Values("Origin"); len(o) > 1 || len(o) == 1 && o[0] != origin {
			respond(w, 403, map[string]string{"error": "origin"})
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
		q, ok := parseBoardStatusOptionsQuery(r.URL.RawQuery)
		if !ok {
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
		v, e := read(r, visualboard.Scope{AccountID: account.ID, SpaceID: space}, q)
		switch {
		case errors.Is(e, errBoardSession):
			invalidCredentials(w)
			return
		case errors.Is(e, visualboard.ErrForbidden):
			deny()
			return
		case errors.Is(e, visualboard.ErrConflict):
			respond(w, 409, map[string]string{"error": "board-reference-stale"})
			return
		case e != nil:
			internalError(w, e)
			return
		}
		raw, e := json.Marshal(v)
		if e != nil || v.Validate(q) != nil || len(raw)+1 > 8192 {
			internalError(w, visualboard.ErrInvalid)
			return
		}
		respond(w, 200, json.RawMessage(raw))
	}
}
