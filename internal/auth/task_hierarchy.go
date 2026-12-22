package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const (
	taskKindEpic    = "epic"
	taskKindTask    = "task"
	taskKindSubtask = "subtask"
)

var errTaskParent = errors.New("invalid or unavailable parent card")

type taskReference struct {
	ID     int64  `json:"id"`
	Number string `json:"number"`
	Title  string `json:"title"`
}

type taskParentChange struct {
	From *taskReference `json:"from"`
	To   *taskReference `json:"to"`
}

type relatedTask struct {
	taskReference
	Status    string `json:"status"`
	Completed bool   `json:"completed"`
	Archived  bool   `json:"archived"`
}

const relatedTaskJSON = `jsonb_build_object('id', r.id, 'number', p.code || '-' || r.number,
	'title', r.title, 'status', rs.name, 'completed', rs.is_completed, 'archived', r.archived)`
const relatedTaskTables = ` FROM phara_tasks r JOIN phara_task_statuses rs ON rs.space_id=r.space_id AND rs.id=r.status_id`
const taskHierarchyColumns = `, (SELECT ` + relatedTaskJSON + relatedTaskTables + `
		WHERE r.space_id=t.space_id AND r.id=t.parent_id),
	COALESCE((SELECT jsonb_agg(` + relatedTaskJSON + ` ORDER BY r.number)` + relatedTaskTables + `
		WHERE r.space_id=t.space_id AND r.parent_id=t.id), '[]'::jsonb)`

func parentKind(kind string) string {
	switch kind {
	case taskKindTask:
		return taskKindEpic
	case taskKindSubtask:
		return taskKindTask
	default:
		return ""
	}
}

const taskReferenceQuery = `SELECT t.id, p.code || '-' || t.number, t.title
	FROM phara_tasks t JOIN phara_task_spaces p ON p.space_id=t.space_id WHERE t.space_id=$1`

func requireTaskParent(ctx context.Context, tx pgx.Tx, spaceID int64, kind string, id int64) (*taskReference, error) {
	if id == 0 && kind != taskKindSubtask {
		return nil, nil
	}
	if id < 1 || parentKind(kind) == "" {
		return nil, errTaskParent
	}
	var parent taskReference
	// Hold the parent open until commit so an archive cannot overtake the link.
	err := tx.QueryRow(ctx, taskReferenceQuery+` AND t.id=$2 AND t.kind=$3 AND NOT t.archived FOR SHARE OF t`,
		spaceID, id, parentKind(kind)).Scan(&parent.ID, &parent.Number, &parent.Title)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errTaskParent
	}
	return &parent, err
}

func changeTaskParent(ctx context.Context, tx pgx.Tx, spaceID int64, kind string, before *int64, after int64) (*taskParentChange, error) {
	if (before == nil && after == 0) || (before != nil && *before == after) {
		return nil, nil
	}
	parent, err := requireTaskParent(ctx, tx, spaceID, kind, after)
	if err != nil {
		return nil, err
	}
	change := taskParentChange{To: parent}
	if before != nil {
		change.From = &taskReference{}
		err = tx.QueryRow(ctx, taskReferenceQuery+` AND t.id=$2`, spaceID, *before).
			Scan(&change.From.ID, &change.From.Number, &change.From.Title)
	}
	return &change, err
}

func (s *Service) listTaskParents(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	kind := parentKind(r.URL.Query().Get("kind"))
	if kind == "" {
		invalidLibraryInput(w, "task-parent-search")
		return
	}
	s.listTaskTargets(w, r, accountID, spaceID, kind, 0)
}

func (s *Service) listTaskTargets(w http.ResponseWriter, r *http.Request, accountID, spaceID int64, kind string, excludeID int64) {
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if !utf8.ValidString(query) || utf8.RuneCountInString(query) > 100 || strings.ContainsRune(query, 0) {
		code := "task-dependency-search"
		if kind != "" {
			code = "task-parent-search"
		}
		invalidLibraryInput(w, code)
		return
	}
	ctx := r.Context()
	var targets []taskReference
	err := s.withLibraryRole(ctx, accountID, spaceID, false, func(tx pgx.Tx, role string) error {
		if role != "editor" {
			return errLibraryReadOnly
		}
		rows, err := tx.Query(ctx, taskReferenceQuery+` AND ($2='' OR t.kind=$2) AND NOT t.archived AND t.id<>$4
			AND (strpos(lower(t.title),lower($3))>0 OR strpos(p.code || '-' || t.number,upper($3))>0)
			ORDER BY (p.code || '-' || t.number=upper($3)) DESC, t.number DESC LIMIT 25`, spaceID, kind, query, excludeID)
		if err != nil {
			return err
		}
		targets, err = pgx.CollectRows(rows, pgx.RowToStructByPos[taskReference])
		return err
	})
	if err != nil {
		taskError(w, err)
		return
	}
	respond(w, http.StatusOK, targets)
}
