package auth

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	taskBlocks    = "blocks"
	taskBlockedBy = "blockedBy"
)

var (
	errTaskDependency      = errors.New("invalid or unavailable dependency target")
	errTaskDependencyCycle = errors.New("dependency would create a cycle")
)

type taskDependencyChange struct {
	taskReference
	Direction string `json:"direction"`
	Linked    bool   `json:"linked"`
}

type taskDependencyEdit struct {
	Version   int64
	TaskID    int64
	Direction string
	Linked    *bool
}

const taskDependenciesColumns = `,
	COALESCE((SELECT jsonb_agg(` + relatedTaskJSON + ` ORDER BY r.number)` + relatedTaskTables + `
		JOIN phara_task_dependencies d ON d.space_id=r.space_id AND d.blocker_id=r.id
		WHERE d.space_id=t.space_id AND d.blocked_id=t.id), '[]'::jsonb),
	COALESCE((SELECT jsonb_agg(` + relatedTaskJSON + ` ORDER BY r.number)` + relatedTaskTables + `
		JOIN phara_task_dependencies d ON d.space_id=r.space_id AND d.blocked_id=r.id
		WHERE d.space_id=t.space_id AND d.blocker_id=t.id), '[]'::jsonb)`

func (s *Service) listTaskDependencyTargets(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	id, err := positiveID(r.URL.Query().Get("exclude"))
	if err != nil {
		invalidLibraryInput(w, "task-dependency")
		return
	}
	s.listTaskTargets(w, r, accountID, spaceID, "", id)
}

func (s *Service) editTaskDependency(w http.ResponseWriter, r *http.Request, accountID, spaceID int64) {
	id, err := positiveID(r.PathValue("task"))
	if err != nil {
		taskError(w, err)
		return
	}
	var input taskDependencyEdit
	if !readRequest(w, r, &input) {
		return
	}
	ctx := r.Context()
	var card taskCard
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var err error
		card, err = s.updateTaskDependency(ctx, tx, accountID, spaceID, id, input)
		return err
	})
	if err != nil {
		taskError(w, err)
		return
	}
	respond(w, http.StatusOK, card)
}

func (s *Service) updateTaskDependency(ctx context.Context, tx pgx.Tx, accountID, spaceID, id int64, input taskDependencyEdit) (taskCard, error) {
	var card taskCard
	if input.Version < 1 || input.TaskID < 1 || input.TaskID == id || input.Linked == nil ||
		(input.Direction != taskBlocks && input.Direction != taskBlockedBy) {
		return card, errTaskDependency
	}
	// Serialize changes to the space graph with card edits and archive operations.
	var lockedSpace int64
	if err := tx.QueryRow(ctx, `SELECT id FROM phara_spaces WHERE id=$1 FOR UPDATE`, spaceID).Scan(&lockedSpace); err != nil {
		return card, err
	}
	if err := lockSpaceTeams(ctx, tx, spaceID); err != nil {
		return card, err
	}
	role, err := libraryRole(ctx, tx, accountID, spaceID)
	if err != nil {
		return card, err
	}
	if role != "editor" {
		return card, errLibraryReadOnly
	}
	card, err = loadTaskCard(ctx, tx, spaceID, id, accountID)
	if err != nil {
		return card, err
	}
	if card.Version != input.Version {
		return card, errTaskConflict
	}
	if card.Archived {
		return card, errTaskArchived
	}
	other, err := loadTaskCard(ctx, tx, spaceID, input.TaskID, accountID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && *input.Linked && other.Archived) {
		return card, errTaskDependency
	}
	if err != nil {
		return card, err
	}
	blocker, blocked := card.ID, other.ID
	reverse := taskBlockedBy
	if input.Direction == taskBlockedBy {
		blocker, blocked = blocked, blocker
		reverse = taskBlocks
	}
	changed, err := setTaskDependency(ctx, tx, spaceID, blocker, blocked, *input.Linked)
	if err != nil || !changed {
		return card, err
	}
	if _, err := tx.Exec(ctx, `UPDATE phara_tasks SET version=version+1 WHERE space_id=$1 AND id IN ($2,$3)`,
		spaceID, card.ID, other.ID); err != nil {
		return card, err
	}
	card.Version++
	other.Version++
	change := taskDependencyChange{taskReference: taskReference{other.ID, other.Number, other.Title},
		Direction: input.Direction, Linked: *input.Linked}
	if err := s.recordTaskVersion(ctx, tx, card, accountID, taskVersionChange{dependency: &change}); err != nil {
		return card, err
	}
	change.taskReference = taskReference{card.ID, card.Number, card.Title}
	change.Direction = reverse
	return card, s.recordTaskVersion(ctx, tx, other, accountID, taskVersionChange{dependency: &change})
}

func setTaskDependency(ctx context.Context, tx pgx.Tx, spaceID, blocker, blocked int64, linked bool) (bool, error) {
	var result pgconn.CommandTag
	var err error
	if linked {
		var cycle bool
		err = tx.QueryRow(ctx, `WITH RECURSIVE downstream(id) AS (
			SELECT $3::bigint
			UNION
			SELECT d.blocked_id FROM phara_task_dependencies d JOIN downstream n ON n.id=d.blocker_id
			WHERE d.space_id=$1
		)
		SELECT EXISTS (SELECT 1 FROM downstream WHERE id=$2)`, spaceID, blocker, blocked).Scan(&cycle)
		if err != nil {
			return false, err
		}
		if cycle {
			return false, errTaskDependencyCycle
		}
		result, err = tx.Exec(ctx, `INSERT INTO phara_task_dependencies (space_id,blocker_id,blocked_id)
			VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, spaceID, blocker, blocked)
	} else {
		result, err = tx.Exec(ctx, `DELETE FROM phara_task_dependencies WHERE space_id=$1 AND blocker_id=$2 AND blocked_id=$3`,
			spaceID, blocker, blocked)
	}
	return result.RowsAffected() > 0, err
}
