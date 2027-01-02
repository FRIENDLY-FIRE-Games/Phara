package auth

import (
	"context"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"phara/internal/calendar"
)

// calendarFirstDate precedes every date that the calendar accepts.
const calendarFirstDate = "1900-01-01"

type calendarItemInput struct {
	CategoryID int64  `json:"categoryId"`
	Title      string `json:"title"`
	Note       string `json:"note"`
	Priority   int    `json:"priority"`
	calendar.Schedule
	Rule       *calendar.Rule `json:"rule"`
	Scope      string         `json:"scope"`
	Occurrence string         `json:"occurrence"`
	Version    int64          `json:"version"`
}

func (input *calendarItemInput) prepare() error {
	input.Title = strings.TrimSpace(input.Title)
	switch {
	case !validGroupName(input.Title):
		return calendarInputError("calendar-title")
	case utf8.RuneCountInString(input.Note) > 4000:
		return calendarInputError("calendar-note")
	case input.Priority < 0 || input.Priority > 3:
		return calendarInputError("calendar-priority")
	case input.CategoryID < 1:
		return calendarInputError("calendar-category")
	}
	// A single occurrence leaves its series and does not repeat by itself.
	if input.Scope == "this" {
		input.Rule = nil
	}
	rule := input.Rule
	// A moved series takes its end date with it, so the end is checked after the move.
	if rule != nil && (input.Scope == "following" || input.Scope == "all") {
		open := *rule
		open.Until = ""
		rule = &open
	}
	if input.Schedule.Validate(rule) != nil {
		return calendarInputError("calendar-schedule")
	}
	return nil
}

func (input calendarItemInput) apply(item calendarItem) calendarItem {
	item.categoryID, item.title, item.note, item.priority = input.CategoryID, input.Title, input.Note, input.Priority
	item.schedule, item.rule = input.Schedule, input.Rule
	return item
}

func (s *Service) createCalendarItem(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var input calendarItemInput
	if !readJSON(w, r, &input, 64<<10) {
		return
	}
	input.Scope, input.Occurrence = "", ""
	if err := input.prepare(); err != nil {
		calendarError(w, err)
		return
	}
	s.calendarWrite(w, r, account.ID, input, func(tx pgx.Tx) (int, calendarSaved, error) {
		if err := lockCalendarWrite(r.Context(), tx, account, input.CategoryID); err != nil {
			return 0, calendarSaved{}, err
		}
		id, err := insertCalendarItem(r.Context(), tx, input.apply(calendarItem{}))
		return http.StatusCreated, calendarSaved{ID: id, Version: 1}, err
	})
}

func (s *Service) editCalendarItem(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	id, err := positiveID(r.PathValue("item"))
	if err != nil {
		calendarError(w, err)
		return
	}
	var input calendarItemInput
	if !readJSON(w, r, &input, 64<<10) {
		return
	}
	if err := input.prepare(); err != nil {
		calendarError(w, err)
		return
	}
	s.calendarWrite(w, r, account.ID, input, func(tx pgx.Tx) (int, calendarSaved, error) {
		item, err := lockCalendarItem(r.Context(), tx, account, id, input.CategoryID)
		if err != nil {
			return 0, calendarSaved{}, err
		}
		if item.version != input.Version {
			return 0, calendarSaved{}, errCalendarConflict
		}
		saved, err := changeCalendarItem(r.Context(), tx, item, input)
		return http.StatusOK, saved, err
	})
}

func calendarOccurrence(item calendarItem, value string) (day, anchor time.Time, err error) {
	if day, err = calendar.ParseDate(value); err != nil {
		return day, anchor, calendarInputError("calendar-occurrence")
	}
	if anchor, err = item.schedule.Anchor(); err != nil {
		return day, anchor, err
	}
	if !item.rule.Occurs(anchor, day) {
		return day, anchor, errCalendarConflict
	}
	return day, anchor, nil
}

// checkCalendarSeries refuses a rule that does not fit the schedule that would be stored.
func checkCalendarSeries(item calendarItem) error {
	if item.schedule.Validate(item.rule) != nil {
		return calendarInputError("calendar-schedule")
	}
	return nil
}

func changeCalendarItem(ctx context.Context, tx pgx.Tx, item calendarItem, input calendarItemInput) (calendarSaved, error) {
	saved := calendarSaved{ID: item.id}
	var err error
	if item.rule == nil {
		if input.Scope != "" || input.Rule != nil && (item.seriesID != nil || item.completed) {
			return saved, calendarInputError("calendar-scope")
		}
		saved.Version, err = updateCalendarItem(ctx, tx, input.apply(item))
		return saved, err
	}
	day, anchor, err := calendarOccurrence(item, input.Occurrence)
	if err != nil {
		return saved, err
	}
	scope := input.Scope
	if scope == "following" && day.Equal(anchor) {
		scope = "all"
	}
	days := 0
	if moved, err := input.Schedule.Anchor(); err == nil {
		days = calendar.DaysBetween(day, moved)
	}
	switch scope {
	case "this":
		if err := skipCalendarOccurrence(ctx, tx, item.id, input.Occurrence); err != nil {
			return saved, err
		}
		single := input.apply(calendarItem{seriesID: &item.id, occurrence: input.Occurrence})
		saved.ID, err = insertCalendarItem(ctx, tx, single)
		saved.Version = 1
		return saved, err
	case "following":
		next := input.apply(calendarItem{})
		if input.Rule != nil && input.Rule.Same(*item.rule) {
			rest, err := item.rule.Remaining(anchor, day)
			if err != nil {
				return saved, err
			}
			rest = rest.Moved(days)
			next.rule = &rest
		}
		if err := checkCalendarSeries(next); err != nil {
			return saved, err
		}
		head := item.rule.EndingBefore(day)
		item.rule = &head
		if _, err := updateCalendarItem(ctx, tx, item); err != nil {
			return saved, err
		}
		if saved.ID, err = insertCalendarItem(ctx, tx, next); err != nil {
			return saved, err
		}
		saved.Version = 1
		if next.rule == nil {
			return saved, nil
		}
		return saved, moveCalendarExceptions(ctx, tx, item.id, saved.ID, input.Occurrence, days, item.categoryID, next.categoryID)
	case "all":
		next := input.apply(item)
		if input.Rule != nil {
			if next.schedule, err = input.Schedule.MovedBy(calendar.DaysBetween(day, anchor)); err != nil {
				return saved, err
			}
			if input.Rule.Same(*item.rule) {
				moved := item.rule.Moved(days)
				next.rule = &moved
			}
		}
		if err := checkCalendarSeries(next); err != nil {
			return saved, err
		}
		if saved.Version, err = updateCalendarItem(ctx, tx, next); err != nil {
			return saved, err
		}
		if next.rule == nil {
			if _, err := tx.Exec(ctx, `DELETE FROM phara_calendar_skips WHERE series_id=$1`, item.id); err != nil {
				return saved, err
			}
			_, err = tx.Exec(ctx, `UPDATE phara_calendar_items SET series_id=NULL WHERE series_id=$1`, item.id)
			return saved, err
		}
		return saved, moveCalendarExceptions(ctx, tx, item.id, item.id, calendarFirstDate, days, item.categoryID, next.categoryID)
	}
	return saved, calendarInputError("calendar-scope")
}
