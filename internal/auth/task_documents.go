package auth

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var errTaskDocument = errors.New("linked document is unavailable in this space")

type taskDocument struct {
	DocumentID int64  `json:"documentId"`
	Title      string `json:"title"`
}

type taskDocumentChange struct {
	taskDocument
	Linked bool `json:"linked"`
}

type taskDocumentEdit struct {
	DocumentID int64
	Linked     *bool
}

type documentTask struct {
	ID       int64  `json:"id"`
	Number   string `json:"number"`
	Title    string `json:"title"`
	Status   string `json:"status"`
	Archived bool   `json:"archived"`
}

const taskDocumentsColumn = `, COALESCE((
	SELECT jsonb_agg(jsonb_build_object('documentId', d.id, 'title', v.title) ORDER BY v.title, d.id)
	FROM phara_task_documents link
	JOIN phara_documents d ON d.id=link.document_id
	JOIN phara_document_versions v ON v.document_id=d.id AND v.version=d.version
	WHERE link.task_id=t.id
), '[]'::jsonb)`

func changeTaskDocument(ctx context.Context, tx pgx.Tx, spaceID, taskID int64, edit taskDocumentEdit) (*taskDocumentChange, error) {
	change := taskDocumentChange{taskDocument: taskDocument{DocumentID: edit.DocumentID}, Linked: *edit.Linked}
	err := tx.QueryRow(ctx, `SELECT v.title FROM phara_documents d
		JOIN phara_document_versions v ON v.document_id=d.id AND v.version=d.version
		WHERE d.space_id=$1 AND d.id=$2 FOR KEY SHARE OF d`, spaceID, edit.DocumentID).Scan(&change.Title)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errTaskDocument
	}
	if err != nil {
		return nil, err
	}
	var result pgconn.CommandTag
	if change.Linked {
		result, err = tx.Exec(ctx, `INSERT INTO phara_task_documents (space_id,task_id,document_id)
			VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, spaceID, taskID, edit.DocumentID)
	} else {
		result, err = tx.Exec(ctx, `DELETE FROM phara_task_documents WHERE task_id=$1 AND document_id=$2`, taskID, edit.DocumentID)
	}
	if err != nil || result.RowsAffected() == 0 {
		return nil, err
	}
	return &change, nil
}

func (s *Service) listDocumentTasks(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	id, err := positiveID(r.PathValue("document"))
	if err != nil {
		libraryError(w, err)
		return
	}
	ctx := r.Context()
	var tasks []documentTask
	err = s.withLibraryRole(ctx, accountID, spaceID, false, func(tx pgx.Tx, _ string) error {
		var publishedID int64
		if err := tx.QueryRow(ctx, `SELECT id FROM phara_documents WHERE id=$1 AND space_id=$2 AND version>0`,
			id, spaceID).Scan(&publishedID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT t.id, p.code || '-' || t.number, t.title, st.name, t.archived
			FROM phara_task_documents link
			JOIN phara_tasks t ON t.id=link.task_id
			JOIN phara_task_spaces p ON p.space_id=link.space_id
			JOIN phara_task_statuses st ON st.id=t.status_id
			WHERE link.document_id=$1 AND link.space_id=$2 ORDER BY t.number`, id, spaceID)
		if err != nil {
			return err
		}
		tasks, err = pgx.CollectRows(rows, pgx.RowToStructByPos[documentTask])
		return err
	})
	if err != nil {
		libraryError(w, err)
		return
	}
	respond(w, http.StatusOK, tasks)
}
