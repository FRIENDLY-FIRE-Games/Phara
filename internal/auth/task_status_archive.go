package auth

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

var (
	errTaskArchiveChanged   = errors.New("status archive preview changed")
	errTaskArchiveCompleted = errors.New("cannot archive the only completed status")
)

type taskStatusArchive struct {
	Version       int64
	StatusID      int64
	ReplacementID int64
	ExpectedCount *int64
}

func (s *Service) archiveTaskStatus(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	spaceID, err := positiveID(r.PathValue("space"))
	if err != nil {
		taskError(w, err)
		return
	}
	var input taskStatusArchive
	if !readRequest(w, r, &input) {
		return
	}
	if input.Version < 1 || input.StatusID < 1 || input.ReplacementID < 1 ||
		input.StatusID == input.ReplacementID || input.ExpectedCount == nil || *input.ExpectedCount < 0 {
		invalidLibraryInput(w, "task-status-archive")
		return
	}
	ctx := r.Context()
	var policy taskTransitionPolicy
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := taskSettingsAccess(ctx, tx, account, spaceID, true); err != nil {
			return err
		}
		if err := lockSpaceTeams(ctx, tx, spaceID); err != nil {
			return err
		}
		current, err := loadTaskWorkflow(ctx, tx, spaceID)
		if err != nil {
			return err
		}
		if input.Version != current.Version || *input.ExpectedCount != current.Usage[input.StatusID] {
			return errTaskArchiveChanged
		}
		if err := moveArchivedStatus(ctx, tx, spaceID, account.ID, s.now(), current, input); err != nil {
			return err
		}
		policy, err = loadTaskWorkflow(ctx, tx, spaceID)
		return err
	})
	switch {
	case errors.Is(err, errTaskArchiveChanged):
		respond(w, http.StatusConflict, map[string]string{"error": "task-status-archive-changed"})
	case errors.Is(err, errTaskArchiveCompleted):
		invalidLibraryInput(w, "task-status-archive-completed")
	case errors.Is(err, errTaskStatusSettings):
		invalidLibraryInput(w, "task-status-archive")
	case err != nil:
		taskError(w, err)
	default:
		respond(w, http.StatusOK, policy)
	}
}

func moveArchivedStatus(ctx context.Context, tx pgx.Tx, spaceID, actorID int64, now time.Time, policy taskTransitionPolicy, input taskStatusArchive) error {
	source := slices.IndexFunc(policy.Statuses, func(status taskStatus) bool { return status.ID == input.StatusID })
	target := slices.IndexFunc(policy.Statuses, func(status taskStatus) bool { return status.ID == input.ReplacementID })
	if source < 0 || target < 0 {
		return errTaskStatusSettings
	}
	if !slices.ContainsFunc(policy.Statuses, func(status taskStatus) bool {
		return status.ID != input.StatusID && status.Completed
	}) {
		return errTaskArchiveCompleted
	}
	if _, err := tx.Exec(ctx, `WITH moved AS (
		UPDATE phara_tasks SET status_id=$3, version=version+1
		WHERE space_id=$1 AND status_id=$2 RETURNING id, version, title, status_id, assignee_id
	)
	INSERT INTO phara_task_versions (task_id, version, title, status_id, status, author_id, created_at, assignee_email)
	SELECT m.id, m.version, m.title, m.status_id, $4, $5, $6, a.email
	FROM moved m LEFT JOIN phara_accounts a ON a.id=m.assignee_id`,
		spaceID, input.StatusID, input.ReplacementID, policy.Statuses[target].Name, actorID, now); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE phara_task_statuses SET archived_at=$3, position=NULL, is_start=false, is_completed=false
		WHERE space_id=$1 AND id=$2`, spaceID, input.StatusID, now); err != nil {
		return err
	}
	if policy.Statuses[source].Start {
		if _, err := tx.Exec(ctx, "UPDATE phara_task_statuses SET is_start=true WHERE space_id=$1 AND id=$2",
			spaceID, input.ReplacementID); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM phara_task_transitions WHERE space_id=$1 AND (from_status_id=$2 OR to_status_id=$2)`,
		spaceID, input.StatusID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, "UPDATE phara_task_spaces SET transitions_version=transitions_version+1 WHERE space_id=$1", spaceID)
	return err
}
