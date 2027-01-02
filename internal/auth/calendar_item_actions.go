package auth

import (
	"context"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
)

type calendarItemAction struct {
	Completed  bool   `json:"completed"`
	Scope      string `json:"scope"`
	Occurrence string `json:"occurrence"`
	Version    int64  `json:"version"`
}

func (s *Service) deleteCalendarItem(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	id, err := positiveID(r.PathValue("item"))
	if err != nil {
		calendarError(w, err)
		return
	}
	query := r.URL.Query()
	input := calendarItemAction{Scope: query.Get("scope"), Occurrence: query.Get("occurrence")}
	if input.Version, err = strconv.ParseInt(query.Get("version"), 10, 64); err != nil {
		calendarError(w, calendarInputError("calendar-version"))
		return
	}
	s.calendarWrite(w, r, account.ID, input, func(tx pgx.Tx) (int, calendarSaved, error) {
		saved := calendarSaved{ID: id, Version: input.Version}
		item, err := lockCalendarItem(r.Context(), tx, account, id, 0)
		if err != nil {
			return 0, saved, err
		}
		if item.version != input.Version {
			return 0, saved, errCalendarConflict
		}
		return http.StatusOK, saved, removeCalendarItem(r.Context(), tx, item, input)
	})
}

// removeCalendarItem keeps completed occurrences as history.
func removeCalendarItem(ctx context.Context, tx pgx.Tx, item calendarItem, input calendarItemAction) error {
	if item.rule == nil {
		if input.Scope != "" {
			return calendarInputError("calendar-scope")
		}
		_, err := tx.Exec(ctx, `DELETE FROM phara_calendar_items WHERE id=$1`, item.id)
		return err
	}
	since, scope := calendarFirstDate, input.Scope
	if scope == "this" || scope == "following" {
		day, anchor, err := calendarOccurrence(item, input.Occurrence)
		if err != nil {
			return err
		}
		if scope == "this" {
			return skipCalendarOccurrence(ctx, tx, item.id, input.Occurrence)
		}
		if day.Equal(anchor) {
			scope = "all"
		} else {
			since = input.Occurrence
			head := item.rule.EndingBefore(day)
			item.rule = &head
			if _, err := updateCalendarItem(ctx, tx, item); err != nil {
				return err
			}
		}
	}
	if scope != "all" && scope != "following" {
		return calendarInputError("calendar-scope")
	}
	if _, err := tx.Exec(ctx, `DELETE FROM phara_calendar_items WHERE series_id=$1 AND category_id=$2 AND completed_at IS NULL AND occurrence_date>=$3::text::date`, item.id, item.categoryID, since); err != nil {
		return err
	}
	if scope == "following" {
		return nil
	}
	_, err := tx.Exec(ctx, `DELETE FROM phara_calendar_items WHERE id=$1`, item.id)
	return err
}

func (s *Service) completeCalendarItem(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	id, err := positiveID(r.PathValue("item"))
	if err != nil {
		calendarError(w, err)
		return
	}
	var input calendarItemAction
	if !readRequest(w, r, &input) {
		return
	}
	s.calendarWrite(w, r, account.ID, input, func(tx pgx.Tx) (int, calendarSaved, error) {
		saved := calendarSaved{ID: id}
		item, err := lockCalendarItem(r.Context(), tx, account, id, 0)
		if err != nil {
			return 0, saved, err
		}
		if item.rule == nil {
			if item.version != input.Version {
				return 0, saved, errCalendarConflict
			}
			err = tx.QueryRow(r.Context(), `UPDATE phara_calendar_items SET completed_at=CASE WHEN $2::boolean THEN statement_timestamp() END,version=version+1 WHERE id=$1 RETURNING version`, id, input.Completed).Scan(&saved.Version)
			return http.StatusOK, saved, err
		}
		// Completing one occurrence leaves the series version alone, so that
		// several occurrences can be completed offline one after another.
		if !input.Completed {
			return 0, saved, calendarInputError("calendar-completion")
		}
		day, _, err := calendarOccurrence(item, input.Occurrence)
		if err != nil {
			return 0, saved, err
		}
		if err := skipCalendarOccurrence(r.Context(), tx, id, input.Occurrence); err != nil {
			return 0, saved, err
		}
		done := item
		done.rule, done.seriesID, done.occurrence, done.completed = nil, &item.id, input.Occurrence, true
		if done.schedule, err = item.schedule.At(day); err != nil {
			return 0, saved, err
		}
		saved.ID, err = insertCalendarItem(r.Context(), tx, done)
		saved.Version = 1
		return http.StatusOK, saved, err
	})
}
