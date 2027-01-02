package auth

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// Timed entries get a margin of a day, because the device's time zone decides their date.
const calendarBlockInRange = `(b.start_date BETWEEN $2::text::date AND $3::text::date
	OR (b.starts_at<($3::text::date+2)::timestamptz AND b.ends_at>($2::text::date-1)::timestamptz))`

const calendarTaskAccess = `t.assignee_id=$1 AND NOT t.archived
	AND EXISTS(SELECT 1 FROM phara_space_member_access m WHERE m.space_id=t.space_id AND m.account_id=$1)`

func loadCalendarRangeItems(ctx context.Context, tx pgx.Tx, accountID int64, from, to string) ([]calendarRangeItem, error) {
	rows, err := tx.Query(ctx, `SELECT i.id,i.category_id,i.title,i.note,i.priority,COALESCE(to_char(i.start_date,'YYYY-MM-DD'),''),
		COALESCE(to_char(i.end_date,'YYYY-MM-DD'),''),i.starts_at,i.ends_at,COALESCE(i.time_zone,''),i.rule,i.series_id,
		COALESCE(to_char(i.occurrence_date,'YYYY-MM-DD'),''),i.completed_at IS NOT NULL,i.version,
		ARRAY(SELECT to_char(k.occurrence_date,'YYYY-MM-DD') FROM phara_calendar_skips k WHERE k.series_id=i.id
			AND k.occurrence_date BETWEEN $2::text::date-367 AND $3::text::date+1 ORDER BY k.occurrence_date)
		FROM phara_calendar_items i JOIN phara_calendar_categories c ON c.id=i.category_id
		WHERE (c.owner_id=$1 OR c.owner_id IS NULL) AND CASE
			WHEN i.rule IS NOT NULL THEN COALESCE(i.start_date<=$3::text::date+1,i.starts_at<($3::text::date+2)::timestamptz)
				AND COALESCE((i.rule->>'until')::date>=$2::text::date-367,true)
			WHEN i.start_date IS NOT NULL THEN i.start_date<=$3::text::date AND i.end_date>=$2::text::date
			WHEN i.starts_at IS NOT NULL THEN i.starts_at<($3::text::date+2)::timestamptz AND i.ends_at>($2::text::date-1)::timestamptz
			ELSE i.completed_at IS NULL OR i.completed_at>=($2::text::date-1)::timestamptz
		END ORDER BY i.id`, accountID, from, to)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (calendarRangeItem, error) {
		var item calendarRangeItem
		var rule []byte
		err := row.Scan(&item.ID, &item.CategoryID, &item.Title, &item.Note, &item.Priority, &item.StartDate, &item.EndDate,
			&item.StartsAt, &item.EndsAt, &item.TimeZone, &rule, &item.SeriesID, &item.Occurrence, &item.Completed, &item.Version, &item.Skips)
		item.Rule = rule
		return item, err
	})
}

// Open tasks are always listed; completed ones only when the range shows them.
func loadCalendarRangeTasks(ctx context.Context, tx pgx.Tx, accountID int64, from, to string) ([]calendarRangeTask, error) {
	rows, err := tx.Query(ctx, `SELECT t.id,t.space_id,p.code||'-'||t.number,t.title,st.is_completed,
		COALESCE(to_char(due.due_date,'YYYY-MM-DD'),''),COALESCE(pr.priority,0),
		EXISTS(SELECT 1 FROM phara_calendar_blocks b WHERE b.account_id=$1 AND b.task_id=t.id),
		EXISTS(SELECT 1 FROM phara_calendar_blocks b WHERE b.account_id=$1 AND b.task_id=t.id AND b.completed_at IS NULL)
		FROM phara_tasks t
		JOIN phara_task_spaces p ON p.space_id=t.space_id
		JOIN phara_task_statuses st ON st.space_id=t.space_id AND st.id=t.status_id
		LEFT JOIN phara_task_deadlines due ON due.task_id=t.id
		LEFT JOIN phara_calendar_priorities pr ON pr.account_id=$1 AND pr.task_id=t.id
		WHERE `+calendarTaskAccess+` AND (NOT st.is_completed OR due.due_date BETWEEN $2::text::date AND $3::text::date
			OR EXISTS(SELECT 1 FROM phara_calendar_blocks b WHERE b.account_id=$1 AND b.task_id=t.id AND `+calendarBlockInRange+`))
		ORDER BY t.id`, accountID, from, to)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (calendarRangeTask, error) {
		var task calendarRangeTask
		err := row.Scan(&task.ID, &task.SpaceID, &task.Code, &task.Title, &task.Completed, &task.Deadline, &task.Priority, &task.HasBlock, &task.HasOpenBlock)
		return task, err
	})
}

func loadCalendarRangeBlocks(ctx context.Context, tx pgx.Tx, accountID int64, from, to string) ([]calendarRangeBlock, error) {
	rows, err := tx.Query(ctx, `SELECT b.id,b.task_id,COALESCE(to_char(b.start_date,'YYYY-MM-DD'),''),b.starts_at,b.ends_at,
		b.completed_at IS NOT NULL,b.version
		FROM phara_calendar_blocks b JOIN phara_tasks t ON t.id=b.task_id
		WHERE b.account_id=$1 AND `+calendarTaskAccess+` AND `+calendarBlockInRange+` ORDER BY b.id`, accountID, from, to)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (calendarRangeBlock, error) {
		var block calendarRangeBlock
		err := row.Scan(&block.ID, &block.TaskID, &block.StartDate, &block.StartsAt, &block.EndsAt, &block.Completed, &block.Version)
		block.EndDate = block.StartDate
		return block, err
	})
}
