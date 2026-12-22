package auth

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
)

var (
	errTaskBulkPending = errors.New("a confirmed task operation is still pending")
	errTaskBulkPreview = errors.New("the task operation needs a new preview")
)

type taskBulkAction struct {
	Kind  string  `json:"kind"`
	ID    int64   `json:"id,omitempty"`
	Value *string `json:"value,omitempty"`
	IDs   []int64 `json:"ids,omitempty"`
	Mode  string  `json:"mode,omitempty"`
}

func (action taskBulkAction) valid() bool {
	if action.Kind == "list" || action.Kind == "employee" {
		return action.ID > 0 && action.Value == nil && validTaskChoiceIDs(action.IDs) &&
			(action.Mode == "replace" || ((action.Mode == "add" || action.Mode == "remove") && len(action.IDs) > 0))
	}
	if len(action.IDs) != 0 || action.Mode != "" {
		return false
	}
	switch action.Kind {
	case "status", "assignee-add", "assignee-remove", "assignee-replace":
		return action.ID > 0 && action.Value == nil
	case "archive":
		return action.ID == 0 && action.Value == nil
	case "date", "text", "number", "checkbox":
		return action.ID > 0
	}
	return false
}

type taskBulkCandidate struct {
	ID         int64
	Version    int64
	StatusID   int64
	AssigneeID int64
	Archived   bool
}

const taskBulkCandidates = `SELECT t.id, t.version, t.status_id, COALESCE(t.assignee_id,0), t.archived`

type taskBulkItem struct {
	ID      int64   `json:"id"`
	Number  string  `json:"number"`
	Outcome *string `json:"outcome"`
}

type taskBulkRun struct {
	ID       int64          `json:"id"`
	Revision string         `json:"revision,omitempty"`
	Action   taskBulkAction `json:"action"`
	Items    []taskBulkItem `json:"items"`
}

func (s *Service) registerTaskBulk(mux *http.ServeMux) {
	const route = "/api/spaces/{space}/tasks/bulk"
	mux.HandleFunc("GET "+route, s.libraryRoute(s.readTaskBulk))
	mux.HandleFunc("POST "+route+"/preview", s.sameOrigin(s.libraryRoute(s.previewTaskBulk)))
	mux.HandleFunc("POST "+route+"/{run}/confirm", s.sameOrigin(s.libraryRoute(s.confirmTaskBulk)))
	mux.HandleFunc("POST "+route+"/{run}/next", s.sameOrigin(s.libraryRoute(s.stepTaskBulk)))
}

func (s *Service) readTaskBulk(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	result := struct {
		Run       *taskBulkRun   `json:"run"`
		Assignees []taskAssignee `json:"assignees"`
	}{Assignees: []taskAssignee{}}
	ctx := r.Context()
	err := s.withLibraryRole(ctx, accountID, spaceID, false, func(tx pgx.Tx, role string) error {
		run := taskBulkRun{}
		err := tx.QueryRow(ctx, `SELECT id, action FROM phara_task_bulk_runs
			WHERE space_id=$1 AND account_id=$2 AND confirmed FOR SHARE`, spaceID, accountID).Scan(&run.ID, &run.Action)
		if err == nil {
			run.Items, err = readTaskBulkItems(ctx, tx, run.ID, false)
			result.Run = &run
		} else if errors.Is(err, pgx.ErrNoRows) {
			err = nil
		}
		if err == nil && role == "editor" {
			result.Assignees, err = listTaskAssignees(ctx, tx, spaceID)
		}
		return err
	})
	writeTaskBulk(w, result, err)
}

func readTaskBulkItems(ctx context.Context, tx pgx.Tx, runID int64, preview bool) ([]taskBulkItem, error) {
	rows, err := tx.Query(ctx, `SELECT t.id, p.code || '-' || t.number,
			CASE WHEN $2 THEN i.preview_error ELSE i.outcome END
		FROM phara_task_bulk_items i JOIN phara_tasks t ON t.id=i.task_id
		JOIN phara_task_spaces p ON p.space_id=t.space_id
		WHERE i.run_id=$1 AND (NOT $2 OR i.outcome IS NULL) ORDER BY t.number DESC`, runID, preview)
	if err != nil {
		return nil, err
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[taskBulkItem])
	if items == nil {
		items = []taskBulkItem{}
	}
	return items, err
}

func (s *Service) previewTaskBulk(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	var input struct {
		IDs    []int64
		All    bool
		Resume int64
		Action taskBulkAction
	}
	if !readJSON(w, r, &input, taskMutationJSONLimit) {
		return
	}
	if input.Resume < 0 || (input.Resume > 0 && (input.All || len(input.IDs) != 0)) ||
		(input.Resume == 0 && (input.All == (len(input.IDs) != 0) || !input.Action.valid())) {
		writeTaskBulk(w, nil, taskInputError("task-bulk-selection"))
		return
	}
	filter, err := parseTaskListFilter(r.URL.Query())
	if err != nil {
		writeTaskBulk(w, nil, err)
		return
	}
	ctx := r.Context()
	var run taskBulkRun
	err = s.withLibraryRole(ctx, accountID, spaceID, true, func(tx pgx.Tx, _ string) error {
		if err := lockTaskBulk(ctx, tx, accountID, spaceID); err != nil {
			return err
		}
		var rows pgx.Rows
		var err error
		if input.Resume > 0 {
			err = tx.QueryRow(ctx, `UPDATE phara_task_bulk_runs SET revision=gen_random_uuid(), running=false
				WHERE id=$1 AND space_id=$2 AND account_id=$3 AND confirmed
				RETURNING id, revision::text, action`, input.Resume, spaceID, accountID).Scan(&run.ID, &run.Revision, &run.Action)
			if err != nil {
				return err
			}
			rows, err = tx.Query(ctx, taskBulkCandidates+` FROM phara_task_bulk_items i JOIN phara_tasks t ON t.id=i.task_id
				WHERE i.run_id=$1 AND i.outcome IS NULL`, run.ID)
		} else {
			run.Action = input.Action
			var pending bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM phara_task_bulk_runs r
				JOIN phara_task_bulk_items i ON i.run_id=r.id
				WHERE r.space_id=$1 AND r.account_id=$2 AND r.confirmed AND i.outcome IS NULL)`, spaceID, accountID).Scan(&pending); err != nil {
				return err
			}
			if pending {
				return errTaskBulkPending
			}
			if err := tx.QueryRow(ctx, `INSERT INTO phara_task_bulk_runs (space_id,account_id,action) VALUES ($1,$2,$3)
				ON CONFLICT (space_id,account_id,confirmed) DO UPDATE SET action=EXCLUDED.action, revision=gen_random_uuid()
				RETURNING id, revision::text`, spaceID, accountID, run.Action).Scan(&run.ID, &run.Revision); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM phara_task_bulk_items WHERE run_id=$1`, run.ID); err != nil {
				return err
			}
			if input.All {
				problems, err := checkTaskFieldFilters(ctx, tx, spaceID, filter.fields)
				if err != nil {
					return err
				}
				if len(problems) != 0 {
					return taskInputError("task-field-filter-unavailable")
				}
				rows, err = tx.Query(ctx, taskBulkCandidates+taskCardTables+taskListSelection, filter.args(spaceID, accountID, nil, nil)...)
			} else {
				rows, err = tx.Query(ctx, taskBulkCandidates+` FROM phara_tasks t WHERE t.space_id=$1 AND t.id=ANY($2)`, spaceID, input.IDs)
			}
		}
		if err != nil {
			return err
		}
		cards, err := pgx.CollectRows(rows, pgx.RowToStructByPos[taskBulkCandidate])
		if err != nil {
			return err
		}
		if len(cards) == 0 {
			if input.Resume > 0 {
				return errTaskBulkPreview
			}
			return taskInputError("task-bulk-empty")
		}
		ids := make([]int64, 0, len(cards))
		versions := make([]int64, 0, len(cards))
		reasons := make([]*string, 0, len(cards))
		for _, card := range cards {
			reason, err := s.applyTaskBulk(ctx, tx, accountID, spaceID, run.Action, card, true)
			if err != nil {
				return err
			}
			ids = append(ids, card.ID)
			versions = append(versions, card.Version)
			var skipped *string
			if reason != "changed" {
				skipped = &reason
			}
			reasons = append(reasons, skipped)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO phara_task_bulk_items (run_id,task_id,expected_version,preview_error)
			SELECT $1, i.id, i.version, i.reason FROM unnest($2::bigint[],$3::bigint[],$4::text[]) i(id,version,reason)
			ON CONFLICT (run_id,task_id) DO UPDATE SET expected_version=EXCLUDED.expected_version, preview_error=EXCLUDED.preview_error`,
			run.ID, ids, versions, reasons); err != nil {
			return err
		}
		run.Items, err = readTaskBulkItems(ctx, tx, run.ID, true)
		return err
	})
	writeTaskBulk(w, run, err)
}

func lockTaskBulk(ctx context.Context, tx pgx.Tx, accountID, spaceID int64) error {
	// Serialize previews and execution for this initiator without blocking other editors.
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('task-bulk:' || $1::bigint || ':' || $2::bigint,0))`, spaceID, accountID)
	return err
}

func (s *Service) confirmTaskBulk(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	ctx := r.Context()
	var result taskBulkProgress
	err, ok := s.withTaskBulkRun(w, r, accountID, spaceID, func(tx pgx.Tx, id int64, _ taskBulkAction, confirmed, running bool, _ int64) error {
		if !running {
			if !confirmed {
				if _, err := tx.Exec(ctx, `DELETE FROM phara_task_bulk_runs
					WHERE space_id=$1 AND account_id=$2 AND confirmed`, spaceID, accountID); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE phara_task_bulk_runs SET confirmed=true, running=true WHERE id=$1`, id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE phara_task_bulk_items SET outcome=preview_error
				WHERE run_id=$1 AND outcome IS NULL AND preview_error IS NOT NULL`, id); err != nil {
				return err
			}
		}
		return result.loadNext(ctx, tx, id)
	})
	if ok {
		writeTaskBulk(w, result, err)
	}
}

type taskBulkProgress struct {
	Next    *int64  `json:"next"`
	Outcome *string `json:"outcome,omitempty"`
}

func (progress *taskBulkProgress) loadNext(ctx context.Context, tx pgx.Tx, runID int64) error {
	return tx.QueryRow(ctx, `SELECT (SELECT task_id FROM phara_task_bulk_items
		WHERE run_id=$1 AND outcome IS NULL ORDER BY task_id LIMIT 1)`, runID).Scan(&progress.Next)
}

func (s *Service) stepTaskBulk(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	ctx := r.Context()
	var result taskBulkProgress
	err, ok := s.withTaskBulkRun(w, r, accountID, spaceID, func(tx pgx.Tx, id int64, action taskBulkAction, confirmed, running bool, taskID int64) error {
		if !confirmed || !running || taskID < 1 {
			return errTaskBulkPreview
		}
		var expectedVersion int64
		err := tx.QueryRow(ctx, `SELECT expected_version, outcome FROM phara_task_bulk_items WHERE run_id=$1 AND task_id=$2`,
			id, taskID).Scan(&expectedVersion, &result.Outcome)
		if err != nil {
			return err
		}
		if result.Outcome == nil {
			var reason string
			rows, err := tx.Query(ctx, taskBulkCandidates+
				` FROM phara_tasks t WHERE t.id=$1 AND t.space_id=$2 FOR UPDATE`, taskID, spaceID)
			if err != nil {
				return err
			}
			card, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[taskBulkCandidate])
			if err != nil {
				return err
			}
			if card.Version != expectedVersion {
				reason = "task-version-conflict"
			} else {
				// A rejected edit may already have written a field before discovering a required field is missing.
				change, err := tx.Begin(ctx)
				if err != nil {
					return err
				}
				reason, err = s.applyTaskBulk(ctx, change, accountID, spaceID, action, card, false)
				if err != nil || reason != "changed" {
					rollbackErr := change.Rollback(ctx)
					if err != nil {
						return err
					}
					if rollbackErr != nil {
						return rollbackErr
					}
				} else if err := change.Commit(ctx); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE phara_task_bulk_items SET outcome=$3 WHERE run_id=$1 AND task_id=$2`, id, taskID, reason); err != nil {
				return err
			}
			result.Outcome = &reason
		}
		return result.loadNext(ctx, tx, id)
	})
	if ok {
		writeTaskBulk(w, result, err)
	}
}

func (s *Service) withTaskBulkRun(w http.ResponseWriter, r *http.Request, accountID, spaceID int64,
	operation func(pgx.Tx, int64, taskBulkAction, bool, bool, int64) error) (error, bool) {
	var input struct {
		Revision string
		TaskID   int64
	}
	id, err := positiveID(r.PathValue("run"))
	if err != nil {
		return err, true
	}
	if !readJSON(w, r, &input, 4096) {
		return nil, false
	}
	ctx := r.Context()
	err = s.withLibraryRole(ctx, accountID, spaceID, true, func(tx pgx.Tx, _ string) error {
		if err := lockTaskBulk(ctx, tx, accountID, spaceID); err != nil {
			return err
		}
		var action taskBulkAction
		var confirmed, running bool
		err := tx.QueryRow(ctx, `SELECT action, confirmed, running FROM phara_task_bulk_runs
			WHERE id=$1 AND space_id=$2 AND account_id=$3 AND revision::text=$4`,
			id, spaceID, accountID, input.Revision).Scan(&action, &confirmed, &running)
		if errors.Is(err, pgx.ErrNoRows) {
			return errTaskBulkPreview
		}
		if err != nil {
			return err
		}
		return operation(tx, id, action, confirmed, running, input.TaskID)
	})
	return err, true
}

func (s *Service) applyTaskBulk(ctx context.Context, tx pgx.Tx, accountID, spaceID int64, action taskBulkAction, card taskBulkCandidate, preview bool) (string, error) {
	input := taskUpdateInput{Version: card.Version, preview: preview}
	if card.Archived && action.Kind != "archive" {
		return "task-archived", nil
	}
	switch action.Kind {
	case "status":
		if card.StatusID == action.ID {
			return "unchanged", nil
		}
		input.StatusID = &action.ID
	case "assignee-add", "assignee-remove", "assignee-replace":
		next := action.ID
		if action.Kind == "assignee-remove" {
			if card.AssigneeID != next {
				return "unchanged", nil
			}
			next = 0
		}
		if card.AssigneeID == next {
			return "unchanged", nil
		}
		if action.Kind == "assignee-add" && card.AssigneeID != 0 {
			return "task-assignee-limit", nil
		}
		input.AssigneeID = &next
	case "archive":
		if card.Archived {
			return "unchanged", nil
		}
		archived := true
		input.Archived = &archived
	case "date":
		input.DateValues = []taskFieldInput{{ID: action.ID, Value: action.Value}}
	case "text":
		input.TextValues = []taskFieldInput{{ID: action.ID, Value: action.Value}}
	case "number":
		input.NumberValues = []taskFieldInput{{ID: action.ID, Value: action.Value}}
	case "checkbox":
		input.CheckboxValues = []taskFieldInput{{ID: action.ID, Value: action.Value}}
	case "list":
		input.ListValues = []taskChoiceInput{{ID: action.ID, Value: action.IDs, mode: action.Mode}}
	case "employee":
		input.EmployeeValues = []taskChoiceInput{{ID: action.ID, Value: action.IDs, mode: action.Mode}}
	}
	updated, err := s.updateTaskRecord(ctx, tx, accountID, spaceID, card.ID, input)
	var fieldError *taskFieldValidationError
	switch {
	case errors.As(err, &fieldError):
		return fieldError.code, nil
	case errors.Is(err, errTaskConflict):
		return "task-version-conflict", nil
	case errors.Is(err, errTaskArchived):
		return "task-archived", nil
	case errors.Is(err, errTaskTransitionForbidden):
		return "task-transition-forbidden", nil
	case errors.Is(err, errTaskStatus):
		return "task-status", nil
	case errors.Is(err, errTaskAssignee):
		return "task-assignee", nil
	case errors.Is(err, pgx.ErrNoRows):
		return "library-access", nil
	case err != nil:
		return "", err
	case updated.Version == card.Version:
		return "unchanged", nil
	default:
		return "changed", nil
	}
}

func writeTaskBulk(w http.ResponseWriter, result any, err error) {
	switch {
	case errors.Is(err, errTaskBulkPending):
		respond(w, http.StatusConflict, map[string]string{"error": "task-bulk-pending"})
	case errors.Is(err, errTaskBulkPreview):
		respond(w, http.StatusConflict, map[string]string{"error": "task-bulk-preview"})
	case err != nil:
		taskError(w, err)
	default:
		respond(w, http.StatusOK, result)
	}
}
