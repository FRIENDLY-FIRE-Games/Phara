package auth

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

var (
	errTaskTransitionForbidden = errors.New("task transition is not allowed")
	errTaskWorkflowConflict    = errors.New("task transition rules changed")
	errTaskWorkflowInput       = errors.New("invalid task transition rules")
	errTaskStatusSettings      = errors.New("invalid task status settings")
	errTaskStatusList          = errors.New("invalid task status list")
)

// Keep the transition matrix manageable in the workspace settings.
const maxTaskStatuses = 16

const taskStatusOptions = `SELECT st.id, st.name, st.is_start, st.is_completed
	FROM phara_task_statuses st JOIN phara_task_spaces p ON p.space_id=st.space_id
	WHERE st.space_id=$1 AND st.archived_at IS NULL`

type taskTransition struct {
	From int64 `json:"from"`
	To   int64 `json:"to"`
}

type taskStatusName struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type taskWorkflowRules struct {
	Version     int64            `json:"version"`
	Restricted  bool             `json:"restricted"`
	Statuses    []taskStatus     `json:"statuses"`
	Transitions []taskTransition `json:"transitions"`
}

type taskTransitionPolicy struct {
	taskWorkflowRules
	MaxStatuses int             `json:"maxStatuses"`
	Usage       map[int64]int64 `json:"usage"`
}

func canManageTasks(account browserSession, ownerID int64) bool {
	return account.Admin || (account.MFA && ownerID == account.ID)
}

func taskSettingsAccess(ctx context.Context, tx pgx.Tx, account browserSession, spaceID int64, write bool) error {
	query := "SELECT owner_id FROM phara_spaces WHERE id=$1"
	if write {
		// Card writes take a shared lock on this space before checking its transition rules.
		query += " FOR UPDATE"
	}
	var ownerID int64
	if err := tx.QueryRow(ctx, query, spaceID).Scan(&ownerID); err != nil {
		return err
	}
	if !canManageTasks(account, ownerID) {
		return errLibraryReadOnly
	}
	return nil
}

func (s *Service) taskWorkflow(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	spaceID, err := positiveID(r.PathValue("space"))
	if err != nil {
		taskError(w, err)
		return
	}
	write := r.Method == http.MethodPut
	var input struct {
		Version            int64
		Restricted         *bool
		Transitions        []taskTransition
		StartStatusID      *int64
		CompletedStatusIDs []int64
		StatusOrder        []taskStatusName
		NewStatus          *string
	}
	options := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	if write {
		if !readJSON(w, r, &input, 64<<10) {
			return
		}
		if input.Version < 1 || input.Restricted == nil || input.Transitions == nil ||
			(!*input.Restricted && len(input.Transitions) != 0) {
			invalidLibraryInput(w, "task-transition-rules")
			return
		}
		options = pgx.TxOptions{}
	}
	ctx := r.Context()
	var policy taskTransitionPolicy
	err = pgx.BeginTxFunc(ctx, s.db, options, func(tx pgx.Tx) error {
		if err := taskSettingsAccess(ctx, tx, account, spaceID, write); err != nil {
			return err
		}
		var err error
		policy, err = loadTaskWorkflow(ctx, tx, spaceID)
		if err != nil || !write {
			return err
		}
		if input.Version != policy.Version {
			return errTaskWorkflowConflict
		}
		if err := writeTaskStatusList(ctx, tx, spaceID, policy.Statuses, input.StatusOrder, input.NewStatus); err != nil {
			return err
		}
		if err := writeTaskStatusSettings(ctx, tx, spaceID, policy.Statuses, input.StartStatusID, input.CompletedStatusIDs); err != nil {
			return err
		}
		if err := writeTaskWorkflow(ctx, tx, spaceID, policy.Statuses, *input.Restricted, input.Transitions); err != nil {
			return err
		}
		policy, err = loadTaskWorkflow(ctx, tx, spaceID)
		return err
	})
	switch {
	case errors.Is(err, errTaskWorkflowConflict):
		respond(w, http.StatusConflict, map[string]string{"error": "task-transition-rules-changed"})
	case errors.Is(err, errTaskWorkflowInput):
		invalidLibraryInput(w, "task-transition-rules")
	case errors.Is(err, errTaskStatusSettings):
		invalidLibraryInput(w, "task-status-settings")
	case errors.Is(err, errTaskStatusList):
		invalidLibraryInput(w, "task-status-list")
	case err != nil:
		taskError(w, err)
	default:
		respond(w, http.StatusOK, policy)
	}
}

func writeTaskStatusList(ctx context.Context, tx pgx.Tx, spaceID int64, current []taskStatus, order []taskStatusName, added *string) error {
	if order == nil && added == nil {
		return nil
	}
	if order == nil {
		for _, status := range current {
			order = append(order, taskStatusName{ID: status.ID, Name: status.Name})
		}
	}
	if len(order) != len(current) || (added != nil && len(current) >= maxTaskStatuses) {
		return errTaskStatusList
	}
	remaining := make(map[int64]bool, len(current))
	for _, status := range current {
		remaining[status.ID] = true
	}
	names := make(map[string]bool, len(order))
	ids, labels := make([]int64, 0, len(order)), make([]string, 0, len(order))
	for _, status := range order {
		name := strings.TrimSpace(status.Name)
		key := strings.ToLower(name)
		if !remaining[status.ID] || !validGroupName(name) || names[key] {
			return errTaskStatusList
		}
		delete(remaining, status.ID)
		names[key] = true
		ids, labels = append(ids, status.ID), append(labels, name)
	}
	if added != nil {
		name := strings.TrimSpace(*added)
		if !validGroupName(name) || names[strings.ToLower(name)] {
			return errTaskStatusList
		}
		*added = name
	}
	if _, err := tx.Exec(ctx, `UPDATE phara_task_statuses st
		SET name = proposed.name, position = proposed.position
		FROM unnest($2::bigint[], $3::text[]) WITH ORDINALITY AS proposed(id, name, position)
		WHERE st.space_id=$1 AND st.id=proposed.id
		AND (st.name, st.position) IS DISTINCT FROM (proposed.name, proposed.position)`, spaceID, ids, labels); err != nil {
		return err
	}
	if added == nil {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO phara_task_statuses (space_id, name, position)
		VALUES ($1,$2,$3)`, spaceID, *added, len(order)+1)
	return err
}

func writeTaskStatusSettings(ctx context.Context, tx pgx.Tx, spaceID int64, statuses []taskStatus, start *int64, completed []int64) error {
	valid := func(id int64) bool {
		return slices.ContainsFunc(statuses, func(status taskStatus) bool { return status.ID == id })
	}
	if start != nil {
		if !valid(*start) {
			return errTaskStatusSettings
		}
		// Clear the previous flag before assigning the only start status.
		if _, err := tx.Exec(ctx, `UPDATE phara_task_statuses SET is_start=false
			WHERE space_id=$1 AND is_start AND id<>$2`, spaceID, *start); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE phara_task_statuses SET is_start=true
			WHERE space_id=$1 AND id=$2 AND NOT is_start`, spaceID, *start); err != nil {
			return err
		}
	}
	if completed == nil {
		return nil
	}
	if len(completed) == 0 {
		return errTaskStatusSettings
	}
	for _, id := range completed {
		if !valid(id) {
			return errTaskStatusSettings
		}
	}
	_, err := tx.Exec(ctx, `UPDATE phara_task_statuses SET is_completed=(id=ANY($2::bigint[]))
		WHERE space_id=$1 AND is_completed IS DISTINCT FROM (id=ANY($2::bigint[]))`, spaceID, completed)
	return err
}

func loadTaskWorkflowRules(ctx context.Context, tx pgx.Tx, spaceID int64) (taskWorkflowRules, error) {
	var policy taskWorkflowRules
	err := tx.QueryRow(ctx, `SELECT transitions_version, restrict_transitions
		FROM phara_task_spaces WHERE space_id=$1`, spaceID).Scan(&policy.Version, &policy.Restricted)
	if errors.Is(err, pgx.ErrNoRows) {
		return policy, errTaskNotConfigured
	}
	if err != nil {
		return policy, err
	}
	statuses, err := tx.Query(ctx, taskStatusOptions+" ORDER BY st.position", spaceID)
	if err != nil {
		return policy, err
	}
	policy.Statuses, err = pgx.CollectRows(statuses, pgx.RowToStructByPos[taskStatus])
	if err != nil {
		return policy, err
	}
	rows, err := tx.Query(ctx, `SELECT from_status_id, to_status_id
		FROM phara_task_transitions WHERE space_id=$1 ORDER BY from_status_id, to_status_id`, spaceID)
	if err != nil {
		return policy, err
	}
	policy.Transitions, err = pgx.CollectRows(rows, pgx.RowToStructByPos[taskTransition])
	return policy, err
}

func loadTaskWorkflow(ctx context.Context, tx pgx.Tx, spaceID int64) (taskTransitionPolicy, error) {
	rules, err := loadTaskWorkflowRules(ctx, tx, spaceID)
	policy := taskTransitionPolicy{taskWorkflowRules: rules, MaxStatuses: maxTaskStatuses}
	if err != nil {
		return policy, err
	}
	counts, err := tx.Query(ctx, `SELECT status_id, count(*) FROM phara_tasks WHERE space_id=$1 GROUP BY status_id`, spaceID)
	if err != nil {
		return policy, err
	}
	defer counts.Close()
	policy.Usage = make(map[int64]int64)
	for counts.Next() {
		var id, count int64
		if err := counts.Scan(&id, &count); err != nil {
			return policy, err
		}
		policy.Usage[id] = count
	}
	return policy, counts.Err()
}

func writeTaskWorkflow(ctx context.Context, tx pgx.Tx, spaceID int64, statuses []taskStatus, restricted bool, transitions []taskTransition) error {
	valid := make(map[int64]bool, len(statuses))
	for _, status := range statuses {
		valid[status.ID] = true
	}
	seen := make(map[taskTransition]bool, len(transitions))
	fromIDs, toIDs := make([]int64, 0, len(transitions)), make([]int64, 0, len(transitions))
	for _, tr := range transitions {
		if !valid[tr.From] || !valid[tr.To] || tr.From == tr.To || seen[tr] {
			return errTaskWorkflowInput
		}
		seen[tr] = true
		fromIDs, toIDs = append(fromIDs, tr.From), append(toIDs, tr.To)
	}
	if _, err := tx.Exec(ctx, "DELETE FROM phara_task_transitions WHERE space_id=$1", spaceID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO phara_task_transitions (space_id, from_status_id, to_status_id)
		SELECT $1, edge.source, edge.target FROM unnest($2::bigint[], $3::bigint[]) AS edge(source, target)`,
		spaceID, fromIDs, toIDs); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE phara_task_spaces SET restrict_transitions=$2,
		transitions_version=transitions_version+1 WHERE space_id=$1`, spaceID, restricted)
	return err
}

func requireTaskTransition(ctx context.Context, tx pgx.Tx, spaceID, from, to int64) error {
	var allowed bool
	err := tx.QueryRow(ctx, `SELECT NOT p.restrict_transitions OR EXISTS (
			SELECT 1 FROM phara_task_transitions
			WHERE space_id=$1 AND from_status_id=$2 AND to_status_id=$3
		)
		FROM phara_task_spaces p JOIN phara_task_statuses st ON st.space_id=p.space_id AND st.id=$3
		WHERE p.space_id=$1 AND st.archived_at IS NULL`, spaceID, from, to).Scan(&allowed)
	if errors.Is(err, pgx.ErrNoRows) {
		return errTaskStatus
	}
	if err != nil {
		return err
	}
	if !allowed {
		return errTaskTransitionForbidden
	}
	return nil
}
