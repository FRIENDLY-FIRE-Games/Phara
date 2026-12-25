package auth

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

type taskAssignee struct {
	ID     int64      `json:"id"`
	Email  string     `json:"email"`
	Person *PersonRef `json:"person"`
}

const taskAssignees = ` FROM phara_space_member_access access JOIN phara_accounts a ON a.id=access.account_id
	WHERE access.space_id=$1 AND access.role='editor'
	AND NOT EXISTS (SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id)`

func listTaskAssignees(ctx context.Context, tx pgx.Tx, spaceID int64) ([]taskAssignee, error) {
	rows, err := tx.Query(ctx, `SELECT a.id, a.email, phara_space_person_json($1,a.id)`+taskAssignees+` ORDER BY a.email`, spaceID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[taskAssignee])
}

func requireTaskAssignee(ctx context.Context, tx pgx.Tx, spaceID, accountID int64) error {
	var allowed bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1`+taskAssignees+` AND a.id=$2)`, spaceID, accountID).Scan(&allowed); err != nil {
		return err
	}
	if !allowed {
		return errTaskAssignee
	}
	return nil
}

// A space policy change supplies spaceID. A roster removal supplies teamID and accountID.
func clearInvalidTaskAssignees(ctx context.Context, tx pgx.Tx, at time.Time, actorID int64, spaceID, teamID, accountID *int64) error {
	_, err := tx.Exec(ctx, `WITH cleared AS (
		UPDATE phara_tasks t SET assignee_id=NULL, version=t.version+1
		WHERE t.assignee_id IS NOT NULL AND ($3::bigint IS NULL OR t.space_id=$3)
		AND ($4::bigint IS NULL OR t.space_id IN (
			SELECT space_id FROM phara_space_teams WHERE team_id=$4 AND role='editor'
		))
		AND ($5::bigint IS NULL OR t.assignee_id=$5)
		AND NOT EXISTS (
			SELECT 1 FROM phara_space_member_access access
			WHERE access.space_id=t.space_id AND access.account_id=t.assignee_id AND access.role='editor'
		)
		RETURNING t.id, t.space_id, t.version, t.title, t.status_id
	)
	INSERT INTO phara_task_versions (task_id, version, title, status_id, status, author_id, created_at)
	SELECT c.id, c.version, c.title, c.status_id, st.name, $1, $2 FROM cleared c
	JOIN phara_task_statuses st ON st.space_id=c.space_id AND st.id=c.status_id`, actorID, at, spaceID, teamID, accountID)
	if err != nil {
		return err
	}
	return clearInvalidTaskEmployees(ctx, tx, at, actorID, spaceID, teamID, accountID)
}

func clearInvalidTaskEmployees(ctx context.Context, tx pgx.Tx, at time.Time, actorID int64, spaceID, teamID, accountID *int64) error {
	_, err := tx.Exec(ctx, `WITH cleared AS (
		DELETE FROM phara_task_employee_values v USING phara_tasks t
		WHERE t.id=v.task_id AND ($3::bigint IS NULL OR t.space_id=$3)
		AND ($4::bigint IS NULL OR EXISTS (SELECT 1 FROM phara_space_teams st WHERE st.space_id=t.space_id AND st.team_id=$4 AND st.role='editor'))
		AND ($5::bigint IS NULL OR v.account_id=$5)
		AND NOT EXISTS (SELECT 1 FROM phara_space_member_access a WHERE a.space_id=t.space_id AND a.account_id=v.account_id AND a.role='editor')
		RETURNING v.task_id,v.field_id,v.account_id
	), affected_fields AS (
		SELECT DISTINCT task_id,field_id FROM cleared
	), field_changes AS (
		SELECT affected.task_id, jsonb_agg(jsonb_build_object('id',f.id,'name',f.name,'from',labels.before,'to',labels.after,
			'reason','edit-access-revoked') ORDER BY f.id) AS changes
		FROM affected_fields affected JOIN phara_task_fields f ON f.id=affected.field_id
		CROSS JOIN LATERAL (
			SELECT string_agg(a.email, ', ' ORDER BY a.id) AS before,
				string_agg(a.email, ', ' ORDER BY a.id) FILTER (WHERE c.account_id IS NULL) AS after
			FROM phara_task_employee_values v JOIN phara_accounts a ON a.id=v.account_id
			LEFT JOIN cleared c ON (c.task_id,c.field_id,c.account_id)=(v.task_id,v.field_id,v.account_id)
			WHERE v.task_id=affected.task_id AND v.field_id=affected.field_id
		) labels GROUP BY affected.task_id
	), bumped AS (
		UPDATE phara_tasks t SET version=t.version+1 FROM field_changes c WHERE t.id=c.task_id
		RETURNING t.id,t.space_id,t.version,t.title,t.status_id,t.assignee_id,c.changes
	)
	INSERT INTO phara_task_versions (task_id,version,title,status_id,status,author_id,created_at,assignee_email,employee_changes)
	SELECT b.id,b.version,b.title,b.status_id,st.name,$1,$2,a.email,b.changes FROM bumped b
	JOIN phara_task_statuses st ON st.space_id=b.space_id AND st.id=b.status_id
	LEFT JOIN phara_accounts a ON a.id=b.assignee_id`, actorID, at, spaceID, teamID, accountID)
	return err
}
