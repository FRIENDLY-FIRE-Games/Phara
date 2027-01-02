package auth

import (
	"context"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
)

func saveCalendarEditors(ctx context.Context, tx pgx.Tx, categoryID int64, emails []string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM phara_calendar_editors WHERE category_id=$1`, categoryID); err != nil {
		return err
	}
	for _, email := range emails {
		result, err := tx.Exec(ctx, `INSERT INTO phara_calendar_editors(category_id,account_id)
			SELECT $1,a.id FROM phara_accounts a WHERE lower(a.email)=$2 AND a.activated_at IS NOT NULL
			AND NOT EXISTS(SELECT 1 FROM phara_service_accounts sa WHERE sa.account_id=a.id)`, categoryID, email)
		if err != nil {
			return err
		}
		if result.RowsAffected() != 1 {
			return calendarInputError("calendar-editor")
		}
	}
	return nil
}

// lockCalendarCategory hides categories that the account cannot see.
func lockCalendarCategory(ctx context.Context, tx pgx.Tx, account browserSession, id int64) (*int64, int64, calendarRights, error) {
	var owner *int64
	var version int64
	var editor bool
	err := tx.QueryRow(ctx, `SELECT owner_id,version,
		EXISTS(SELECT 1 FROM phara_calendar_editors e WHERE e.category_id=c.id AND e.account_id=$2)
		FROM phara_calendar_categories c WHERE c.id=$1 FOR UPDATE`, id, account.ID).Scan(&owner, &version, &editor)
	if err != nil {
		return nil, 0, calendarRights{}, err
	}
	rights := calendarCategoryRights(owner, account, editor)
	if !rights.view {
		return nil, 0, calendarRights{}, pgx.ErrNoRows
	}
	return owner, version, rights, nil
}

func (s *Service) createCalendarCategory(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var input calendarCategoryInput
	if !readRequest(w, r, &input) {
		return
	}
	err := input.validate()
	if err == nil && !input.Common && len(input.Editors) > 0 {
		err = calendarInputError("calendar-editors")
	}
	if err != nil {
		calendarError(w, err)
		return
	}
	if input.Common && !account.Admin {
		forbiddenAdmin(w)
		return
	}
	s.calendarWrite(w, r, account.ID, input, func(tx pgx.Tx) (int, calendarSaved, error) {
		var owner *int64
		if !input.Common {
			owner = &account.ID
		}
		saved := calendarSaved{Version: 1}
		if err := tx.QueryRow(r.Context(), `INSERT INTO phara_calendar_categories(owner_id,name,color) VALUES($1,$2,$3) RETURNING id`, owner, input.Name, input.Color).Scan(&saved.ID); err != nil {
			return 0, saved, err
		}
		return http.StatusCreated, saved, saveCalendarEditors(r.Context(), tx, saved.ID, input.Editors)
	})
}

func (s *Service) editCalendarCategory(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	id, err := positiveID(r.PathValue("category"))
	if err != nil {
		calendarError(w, err)
		return
	}
	var input calendarCategoryInput
	if !readRequest(w, r, &input) {
		return
	}
	if err := input.validate(); err != nil {
		calendarError(w, err)
		return
	}
	s.calendarWrite(w, r, account.ID, input, func(tx pgx.Tx) (int, calendarSaved, error) {
		saved := calendarSaved{ID: id}
		owner, version, rights, err := lockCalendarCategory(r.Context(), tx, account, id)
		switch {
		case err != nil:
			return 0, saved, err
		case !rights.manage:
			return 0, saved, errCalendarForbidden
		case version != input.Version:
			return 0, saved, errCalendarConflict
		case owner != nil && len(input.Editors) > 0:
			return 0, saved, calendarInputError("calendar-editors")
		}
		if err := tx.QueryRow(r.Context(), `UPDATE phara_calendar_categories SET name=$2,color=$3,version=version+1 WHERE id=$1 RETURNING version`, id, input.Name, input.Color).Scan(&saved.Version); err != nil {
			return 0, saved, err
		}
		return http.StatusOK, saved, saveCalendarEditors(r.Context(), tx, id, input.Editors)
	})
}

func (s *Service) deleteCalendarCategory(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	id, err := positiveID(r.PathValue("category"))
	if err != nil {
		calendarError(w, err)
		return
	}
	expected, err := strconv.ParseInt(r.URL.Query().Get("version"), 10, 64)
	if err != nil {
		calendarError(w, calendarInputError("calendar-version"))
		return
	}
	s.calendarWrite(w, r, account.ID, expected, func(tx pgx.Tx) (int, calendarSaved, error) {
		saved := calendarSaved{ID: id, Version: expected}
		_, version, rights, err := lockCalendarCategory(r.Context(), tx, account, id)
		switch {
		case err != nil:
			return 0, saved, err
		case !rights.manage:
			return 0, saved, errCalendarForbidden
		case version != expected:
			return 0, saved, errCalendarConflict
		}
		_, err = tx.Exec(r.Context(), `DELETE FROM phara_calendar_categories WHERE id=$1`, id)
		return http.StatusOK, saved, err
	})
}
