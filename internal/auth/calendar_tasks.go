package auth

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
	"phara/internal/calendar"
)

type calendarBlockInput struct {
	TaskID int64 `json:"taskId"`
	calendar.Schedule
	Version int64 `json:"version"`
}

type calendarPriorityInput struct {
	Priority int `json:"priority"`
	Previous int `json:"previous"`
}

type calendarSpaceTaskInput struct {
	SpaceID  int64  `json:"spaceId"`
	Title    string `json:"title"`
	Priority int    `json:"priority"`
	calendar.Schedule
}

func (s *Service) registerCalendarTasks(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/calendar/space-tasks", s.sameOrigin(s.createCalendarSpaceTask))
	mux.HandleFunc("PUT /api/calendar/tasks/{task}/priority", s.sameOrigin(s.setCalendarPriority))
	mux.HandleFunc("POST /api/calendar/blocks", s.sameOrigin(s.createCalendarBlock))
	mux.HandleFunc("PUT /api/calendar/blocks/{block}", s.sameOrigin(s.editCalendarBlock))
	mux.HandleFunc("DELETE /api/calendar/blocks/{block}", s.sameOrigin(s.deleteCalendarBlock))
	mux.HandleFunc("PUT /api/calendar/blocks/{block}/completion", s.sameOrigin(s.completeCalendarBlock))
}

// A block is one whole day or an exact time range.
func validCalendarBlock(s calendar.Schedule) bool {
	if s.Validate(nil) != nil {
		return false
	}
	if s.StartDate != "" {
		return s.EndDate == s.StartDate
	}
	return s.StartsAt != nil
}

// requireCalendarTask admits only a current task assigned to the account in a space it can read.
func requireCalendarTask(ctx context.Context, tx pgx.Tx, accountID, taskID int64) error {
	return tx.QueryRow(ctx, `SELECT t.id FROM phara_tasks t WHERE t.id=$1 AND t.assignee_id=$2 AND NOT t.archived
		AND EXISTS(SELECT 1 FROM phara_space_member_access m WHERE m.space_id=t.space_id AND m.account_id=$2)
		FOR SHARE OF t`, taskID, accountID).Scan(&taskID)
}

func insertCalendarBlock(ctx context.Context, tx pgx.Tx, accountID, taskID int64, s calendar.Schedule) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `INSERT INTO phara_calendar_blocks(account_id,task_id,start_date,starts_at,ends_at)
		VALUES($1,$2,NULLIF($3::text,'')::date,$4,$5) RETURNING id`, accountID, taskID, s.StartDate, s.StartsAt, s.EndsAt).Scan(&id)
	return id, err
}

func lockCalendarBlock(ctx context.Context, tx pgx.Tx, accountID, id, version int64) (int64, error) {
	var taskID, current int64
	if err := tx.QueryRow(ctx, `SELECT task_id,version FROM phara_calendar_blocks WHERE id=$1 AND account_id=$2 FOR UPDATE`, id, accountID).Scan(&taskID, &current); err != nil {
		return 0, err
	}
	if current != version {
		return 0, errCalendarConflict
	}
	return taskID, nil
}

func (s *Service) createCalendarBlock(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var input calendarBlockInput
	if !readRequest(w, r, &input) {
		return
	}
	if !validCalendarBlock(input.Schedule) {
		calendarError(w, calendarInputError("calendar-schedule"))
		return
	}
	s.calendarWrite(w, r, account.ID, input, func(tx pgx.Tx) (int, calendarSaved, error) {
		if err := requireCalendarTask(r.Context(), tx, account.ID, input.TaskID); err != nil {
			return 0, calendarSaved{}, err
		}
		id, err := insertCalendarBlock(r.Context(), tx, account.ID, input.TaskID, input.Schedule)
		return http.StatusCreated, calendarSaved{ID: id, Version: 1}, err
	})
}

func (s *Service) editCalendarBlock(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	id, err := positiveID(r.PathValue("block"))
	if err != nil {
		calendarError(w, err)
		return
	}
	var input calendarBlockInput
	if !readRequest(w, r, &input) {
		return
	}
	if !validCalendarBlock(input.Schedule) {
		calendarError(w, calendarInputError("calendar-schedule"))
		return
	}
	s.calendarWrite(w, r, account.ID, input, func(tx pgx.Tx) (int, calendarSaved, error) {
		saved := calendarSaved{ID: id}
		taskID, err := lockCalendarBlock(r.Context(), tx, account.ID, id, input.Version)
		if err == nil {
			err = requireCalendarTask(r.Context(), tx, account.ID, taskID)
		}
		if err != nil {
			return 0, saved, err
		}
		err = tx.QueryRow(r.Context(), `UPDATE phara_calendar_blocks SET start_date=NULLIF($2::text,'')::date,starts_at=$3,ends_at=$4,version=version+1
			WHERE id=$1 RETURNING version`, id, input.StartDate, input.StartsAt, input.EndsAt).Scan(&saved.Version)
		return http.StatusOK, saved, err
	})
}

// Removing one's own block needs no access to the task.
func (s *Service) deleteCalendarBlock(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	id, err := positiveID(r.PathValue("block"))
	if err != nil {
		calendarError(w, err)
		return
	}
	version, err := strconv.ParseInt(r.URL.Query().Get("version"), 10, 64)
	if err != nil {
		calendarError(w, calendarInputError("calendar-version"))
		return
	}
	s.calendarWrite(w, r, account.ID, version, func(tx pgx.Tx) (int, calendarSaved, error) {
		saved := calendarSaved{ID: id, Version: version}
		if _, err := lockCalendarBlock(r.Context(), tx, account.ID, id, version); err != nil {
			return 0, saved, err
		}
		_, err := tx.Exec(r.Context(), `DELETE FROM phara_calendar_blocks WHERE id=$1`, id)
		return http.StatusOK, saved, err
	})
}

func (s *Service) completeCalendarBlock(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	id, err := positiveID(r.PathValue("block"))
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
		taskID, err := lockCalendarBlock(r.Context(), tx, account.ID, id, input.Version)
		if err == nil {
			err = requireCalendarTask(r.Context(), tx, account.ID, taskID)
		}
		if err != nil {
			return 0, saved, err
		}
		err = tx.QueryRow(r.Context(), `UPDATE phara_calendar_blocks SET completed_at=CASE WHEN $2::boolean THEN statement_timestamp() END,version=version+1
			WHERE id=$1 RETURNING version`, id, input.Completed).Scan(&saved.Version)
		return http.StatusOK, saved, err
	})
}

func saveCalendarPriority(ctx context.Context, tx pgx.Tx, accountID, taskID int64, priority int) error {
	if priority == 0 {
		_, err := tx.Exec(ctx, `DELETE FROM phara_calendar_priorities WHERE account_id=$1 AND task_id=$2`, accountID, taskID)
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO phara_calendar_priorities(account_id,task_id,priority) VALUES($1,$2,$3)
		ON CONFLICT(account_id,task_id) DO UPDATE SET priority=EXCLUDED.priority`, accountID, taskID, priority)
	return err
}

// The previous value takes the place of a record version.
func (s *Service) setCalendarPriority(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	id, err := positiveID(r.PathValue("task"))
	if err != nil {
		calendarError(w, err)
		return
	}
	var input calendarPriorityInput
	if !readRequest(w, r, &input) {
		return
	}
	if input.Priority < 0 || input.Priority > 3 {
		calendarError(w, calendarInputError("calendar-priority"))
		return
	}
	s.calendarWrite(w, r, account.ID, input, func(tx pgx.Tx) (int, calendarSaved, error) {
		saved := calendarSaved{ID: id}
		if err := requireCalendarTask(r.Context(), tx, account.ID, id); err != nil {
			return 0, saved, err
		}
		var current int
		err := tx.QueryRow(r.Context(), `SELECT priority FROM phara_calendar_priorities WHERE account_id=$1 AND task_id=$2 FOR UPDATE`, account.ID, id).Scan(&current)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return 0, saved, err
		}
		if current != input.Previous && current != input.Priority {
			return 0, saved, errCalendarConflict
		}
		return http.StatusOK, saved, saveCalendarPriority(r.Context(), tx, account.ID, id, input.Priority)
	})
}

// A task created from the calendar is assigned to its creator and follows the space's own rules.
func (s *Service) createCalendarSpaceTask(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var input calendarSpaceTaskInput
	if !readRequest(w, r, &input) {
		return
	}
	scheduled := input.StartDate != "" || input.EndDate != "" || input.StartsAt != nil || input.EndsAt != nil
	if input.Priority < 0 || input.Priority > 3 {
		calendarError(w, calendarInputError("calendar-priority"))
		return
	}
	if scheduled && !validCalendarBlock(input.Schedule) {
		calendarError(w, calendarInputError("calendar-schedule"))
		return
	}
	alertBroker := s.workspaceAlertReviewBroker
	ctx, alertSources := collectWorkspaceAlertSourcesReview(r.Context(), alertBroker != nil)
	err := s.calendarWrite(w, r, account.ID, input, func(tx pgx.Tx) (int, calendarSaved, error) {
		var saved calendarSaved
		if _, err := lockLibraryPolicy(ctx, tx, input.SpaceID); err != nil {
			return 0, saved, err
		}
		role, err := libraryRole(ctx, tx, account.ID, input.SpaceID)
		if err != nil {
			return 0, saved, err
		}
		if role != "editor" {
			return 0, saved, errCalendarForbidden
		}
		card, err := s.createTaskRecord(ctx, tx, account.ID, input.SpaceID, taskCreateInput{Title: input.Title, AssigneeID: account.ID})
		if err != nil {
			return 0, saved, err
		}
		saved = calendarSaved{ID: card.ID, Version: card.Version}
		if err := saveCalendarPriority(ctx, tx, account.ID, card.ID, input.Priority); err != nil {
			return 0, saved, err
		}
		if scheduled {
			_, err = insertCalendarBlock(ctx, tx, account.ID, card.ID, input.Schedule)
		}
		return http.StatusCreated, saved, err
	})
	publishWorkspaceAlertSourcesToBrokerReview(err, alertSources, alertBroker)
}
