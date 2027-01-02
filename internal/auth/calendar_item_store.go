package auth

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/jackc/pgx/v5"
	"phara/internal/calendar"
)

type calendarItem struct {
	id, categoryID int64
	title, note    string
	priority       int
	schedule       calendar.Schedule
	rule           *calendar.Rule
	seriesID       *int64
	occurrence     string
	completed      bool
	version        int64
}

func (item calendarItem) values() ([]any, error) {
	var rule []byte
	if item.rule != nil {
		var err error
		if rule, err = json.Marshal(item.rule); err != nil {
			return nil, err
		}
	}
	s := item.schedule
	return []any{item.categoryID, item.title, item.note, item.priority, s.StartDate, s.EndDate, s.StartsAt, s.EndsAt, s.TimeZone, rule}, nil
}

func insertCalendarItem(ctx context.Context, tx pgx.Tx, item calendarItem) (int64, error) {
	values, err := item.values()
	if err != nil {
		return 0, err
	}
	var id int64
	err = tx.QueryRow(ctx, `INSERT INTO phara_calendar_items(category_id,title,note,priority,start_date,end_date,starts_at,ends_at,time_zone,rule,series_id,occurrence_date,completed_at)
		VALUES($1,$2,$3,$4,NULLIF($5::text,'')::date,NULLIF($6::text,'')::date,$7,$8,NULLIF($9::text,''),$10,$11,NULLIF($12::text,'')::date,CASE WHEN $13::boolean THEN statement_timestamp() END)
		RETURNING id`, append(values, item.seriesID, item.occurrence, item.completed)...).Scan(&id)
	return id, err
}

// updateCalendarItem keeps the completion state and the series link.
func updateCalendarItem(ctx context.Context, tx pgx.Tx, item calendarItem) (int64, error) {
	values, err := item.values()
	if err != nil {
		return 0, err
	}
	var version int64
	err = tx.QueryRow(ctx, `UPDATE phara_calendar_items SET category_id=$1,title=$2,note=$3,priority=$4,start_date=NULLIF($5::text,'')::date,
		end_date=NULLIF($6::text,'')::date,starts_at=$7,ends_at=$8,time_zone=NULLIF($9::text,''),rule=$10,version=version+1
		WHERE id=$11 RETURNING version`, append(values, item.id)...).Scan(&version)
	return version, err
}

// lockCalendarWrite locks categories in id order and requires write access to each.
func lockCalendarWrite(ctx context.Context, tx pgx.Tx, account browserSession, ids ...int64) error {
	slices.Sort(ids)
	for _, id := range slices.Compact(ids) {
		if id == 0 {
			continue
		}
		_, _, rights, err := lockCalendarCategory(ctx, tx, account, id)
		if err != nil {
			return err
		}
		if !rights.write {
			return errCalendarForbidden
		}
	}
	return nil
}

// lockCalendarItem takes the category lock before the item lock, as category deletion does.
func lockCalendarItem(ctx context.Context, tx pgx.Tx, account browserSession, id, target int64) (calendarItem, error) {
	item := calendarItem{id: id}
	if err := tx.QueryRow(ctx, `SELECT category_id FROM phara_calendar_items WHERE id=$1`, id).Scan(&item.categoryID); err != nil {
		return item, err
	}
	if err := lockCalendarWrite(ctx, tx, account, item.categoryID, target); err != nil {
		return item, err
	}
	var rule []byte
	s := &item.schedule
	err := tx.QueryRow(ctx, `SELECT title,note,priority,COALESCE(to_char(start_date,'YYYY-MM-DD'),''),COALESCE(to_char(end_date,'YYYY-MM-DD'),''),
		starts_at,ends_at,COALESCE(time_zone,''),rule,series_id,COALESCE(to_char(occurrence_date,'YYYY-MM-DD'),''),completed_at IS NOT NULL,version
		FROM phara_calendar_items WHERE id=$1 AND category_id=$2 FOR UPDATE`, id, item.categoryID).
		Scan(&item.title, &item.note, &item.priority, &s.StartDate, &s.EndDate, &s.StartsAt, &s.EndsAt, &s.TimeZone, &rule, &item.seriesID, &item.occurrence, &item.completed, &item.version)
	if err == pgx.ErrNoRows {
		return item, errCalendarConflict
	}
	if err == nil && rule != nil {
		err = json.Unmarshal(rule, &item.rule)
	}
	return item, err
}

func skipCalendarOccurrence(ctx context.Context, tx pgx.Tx, seriesID int64, day string) error {
	result, err := tx.Exec(ctx, `INSERT INTO phara_calendar_skips(series_id,occurrence_date) VALUES($1,$2::text::date) ON CONFLICT DO NOTHING`, seriesID, day)
	if err == nil && result.RowsAffected() != 1 {
		return errCalendarConflict
	}
	return err
}

// moveCalendarExceptions carries skips and detached occurrences along with a moved or split series.
// Occurrences that were put into another category stay there.
func moveCalendarExceptions(ctx context.Context, tx pgx.Tx, from, to int64, since string, days int, source, target int64) error {
	rows, err := tx.Query(ctx, `DELETE FROM phara_calendar_skips WHERE series_id=$1 AND occurrence_date>=$2::text::date
		RETURNING to_char(occurrence_date+$3::int,'YYYY-MM-DD')`, from, since, days)
	if err != nil {
		return err
	}
	skips, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, day := range skips {
		if err := skipCalendarOccurrence(ctx, tx, to, day); err != nil {
			return err
		}
	}
	// Unlink first so that shifted dates never collide inside the unique index.
	rows, err = tx.Query(ctx, `UPDATE phara_calendar_items SET series_id=NULL WHERE series_id=$1 AND occurrence_date>=$2::text::date RETURNING id`, from, since)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE phara_calendar_items SET series_id=$2,occurrence_date=occurrence_date+$3::int,
		category_id=CASE WHEN category_id=$4 THEN $5 ELSE category_id END,version=version+CASE WHEN category_id=$4 AND $4<>$5 THEN 1 ELSE 0 END WHERE id=ANY($1)`, ids, to, days, source, target)
	return err
}
