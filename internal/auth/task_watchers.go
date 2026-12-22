package auth

import (
	"net/http"

	"github.com/jackc/pgx/v5"
)

func validTaskMineFilter(filter string) bool {
	switch filter {
	case "", "assigned", "created", "watching":
		return true
	default:
		return false
	}
}

func (s *Service) watchTask(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	id, err := positiveID(r.PathValue("task"))
	if err != nil {
		taskError(w, err)
		return
	}
	var input struct{ Watching *bool }
	if !readRequest(w, r, &input) {
		return
	}
	if input.Watching == nil {
		invalidLibraryInput(w, "task-watching")
		return
	}
	ctx := r.Context()
	var following bool
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// Watching is a personal preference available to readers and editors.
		if _, err := lockLibraryPolicy(ctx, tx, spaceID); err != nil {
			return err
		}
		if _, err := libraryRole(ctx, tx, accountID, spaceID); err != nil {
			return err
		}
		var taskID int64
		if err := tx.QueryRow(ctx, `SELECT id FROM phara_tasks WHERE id=$1 AND space_id=$2`,
			id, spaceID).Scan(&taskID); err != nil {
			return err
		}
		if *input.Watching {
			_, err := tx.Exec(ctx, `INSERT INTO phara_task_watchers (task_id, account_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`,
				taskID, accountID)
			following = err == nil
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM phara_task_watchers WHERE task_id=$1 AND account_id=$2`, taskID, accountID)
		if err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM phara_task_field_watchers WHERE task_id=$1 AND account_id=$2)`, taskID, accountID).Scan(&following)
	})
	if err != nil {
		taskError(w, err)
		return
	}
	respond(w, http.StatusOK, map[string]bool{"watching": following, "watchingManually": *input.Watching})
}
