package auth

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"phara/internal/visualboard"
)

// Narrow read projection of the same workspace task/published-document
// visibility used by libraryRole, loadTaskDetail and documentState. Board
// repository admission already locks current same-space policy and session;
// source access is independently re-read here in THAT transaction. Never
// resolve a private draft, description, attachment, assignee, email or body.
func boardReferenceSource(ctx context.Context, tx pgx.Tx, viewer visualboard.Viewer, source visualboard.SourceBinding) (visualboard.LinkedSource, error) {
	if !viewer.Active || !viewer.Human || viewer.AccountID < 1 || source.SpaceID != viewer.SpaceID || source.TargetID < 1 {
		return visualboard.LinkedSource{}, visualboard.ErrForbidden
	}
	role, e := libraryRole(ctx, tx, viewer.AccountID, source.SpaceID)
	if errors.Is(e, pgx.ErrNoRows) {
		return visualboard.LinkedSource{}, visualboard.ErrForbidden
	}
	if e != nil {
		return visualboard.LinkedSource{}, e
	}
	if role != "reader" && role != "editor" {
		return visualboard.LinkedSource{}, visualboard.ErrForbidden
	}
	out := visualboard.LinkedSource{Binding: source}
	switch source.Kind {
	case visualboard.TaskSource:
		var task visualboard.LinkedTask
		e = tx.QueryRow(ctx, `SELECT t.title,t.version,p.code || '-' || t.number,st.name,t.archived,st.is_completed FROM phara_tasks t JOIN phara_task_spaces p ON p.space_id=t.space_id JOIN phara_task_statuses st ON st.space_id=t.space_id AND st.id=t.status_id WHERE t.id=$1 AND t.space_id=$2 FOR SHARE OF t,p,st`, source.TargetID, source.SpaceID).Scan(&out.Title, &out.Version, &task.Number, &task.Status, &task.Archived, &task.Completed)
		out.Task = &task
		out.CanEditSource = role == "editor" && !task.Archived
	case visualboard.DocumentSource:
		e = tx.QueryRow(ctx, `SELECT p.title,d.version FROM phara_documents d JOIN phara_document_versions p ON p.document_id=d.id AND p.version=d.version WHERE d.id=$1 AND d.space_id=$2 AND d.version>0 FOR SHARE OF d,p`, source.TargetID, source.SpaceID).Scan(&out.Title, &out.Version)
	default:
		return visualboard.LinkedSource{}, visualboard.ErrForbidden
	}
	if e != nil {
		return visualboard.LinkedSource{}, e
	}
	return out, nil
}

// Private service adapter only; no route or enable flag. Current cookie and
// workspace locks are supplied by the existing boardRepository factory.
func (s *Service) readBoardLinkedReference(r *http.Request, scope visualboard.Scope, q visualboard.ReferenceReadRequest) (visualboard.LinkedReferenceView, error) {
	repo, e := s.boardRepository(r, scope)
	if e != nil {
		return visualboard.LinkedReferenceView{}, e
	}
	return repo.ReadLinkedReference(r.Context(), scope, q, boardReferenceSource)
}
