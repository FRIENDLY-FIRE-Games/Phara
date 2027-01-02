package auth

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"

	"github.com/jackc/pgx/v5"
)

var (
	errCalendarForbidden = errors.New("calendar-forbidden")
	errCalendarConflict  = errors.New("calendar-conflict")
	errCalendarKeyReused = errors.New("calendar-key-reused")
	calendarOperationKey = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

type calendarInputError string

func (e calendarInputError) Error() string { return string(e) }

type calendarRights struct{ view, write, manage bool }

// A category without an owner is common to the server.
func calendarCategoryRights(owner *int64, account browserSession, editor bool) calendarRights {
	if owner != nil {
		own := *owner == account.ID
		return calendarRights{own, own, own}
	}
	return calendarRights{true, editor, account.Admin}
}

func (s *Service) registerCalendar(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/calendar/offline", s.calendarOffline)
	mux.HandleFunc("GET /api/calendar/range", s.listCalendarRange)
	mux.HandleFunc("GET /api/calendar/categories", s.listCalendarCategories)
	mux.HandleFunc("POST /api/calendar/categories", s.sameOrigin(s.createCalendarCategory))
	mux.HandleFunc("PUT /api/calendar/categories/{category}", s.sameOrigin(s.editCalendarCategory))
	mux.HandleFunc("DELETE /api/calendar/categories/{category}", s.sameOrigin(s.deleteCalendarCategory))
	mux.HandleFunc("POST /api/calendar/items", s.sameOrigin(s.createCalendarItem))
	mux.HandleFunc("PUT /api/calendar/items/{item}", s.sameOrigin(s.editCalendarItem))
	mux.HandleFunc("DELETE /api/calendar/items/{item}", s.sameOrigin(s.deleteCalendarItem))
	mux.HandleFunc("PUT /api/calendar/items/{item}/completion", s.sameOrigin(s.completeCalendarItem))
	if !s.tasksDisabled {
		s.registerCalendarTasks(mux)
	}
}

// calendarOfflineSeconds limits how long an app may show its copy without reaching the server.
const calendarOfflineSeconds = 7 * 24 * 60 * 60

// calendarOffline names whose copy an app may keep. It is not a token and authorizes no request.
func (s *Service) calendarOffline(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	var serverScope string
	if err := s.db.QueryRow(r.Context(), `SELECT server_scope::text FROM phara_platform_config WHERE singleton`).Scan(&serverScope); err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, map[string]any{"accountId": account.ID, "serverScope": serverScope, "offlineSeconds": calendarOfflineSeconds})
}

// calendarSaved carries no content, so replaying a stored result discloses nothing.
type calendarSaved struct {
	ID      int64 `json:"id"`
	Version int64 `json:"version"`
}

type calendarResult struct {
	Status int           `json:"status"`
	Saved  calendarSaved `json:"saved"`
}

// calendarWrite applies one change. A repeated Idempotency-Key returns the first result.
func (s *Service) calendarWrite(w http.ResponseWriter, r *http.Request, accountID int64, input any, change func(pgx.Tx) (int, calendarSaved, error)) error {
	key := r.Header.Get("Idempotency-Key")
	if key != "" && !calendarOperationKey.MatchString(key) {
		err := calendarInputError("calendar-key")
		calendarError(w, err)
		return err
	}
	raw, err := json.Marshal(input)
	if err != nil {
		calendarError(w, err)
		return err
	}
	hash := sha256.Sum256(append([]byte(r.Method+" "+r.URL.EscapedPath()+"\x00"), raw...))
	ctx := r.Context()
	var result calendarResult
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if key != "" {
			lock := fmt.Sprintf("calendar:%d:%s", accountID, key)
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, lock); err != nil {
				return err
			}
			var storedHash, response []byte
			err := tx.QueryRow(ctx, `SELECT request_hash,response FROM phara_calendar_operations WHERE account_id=$1 AND key=$2`, accountID, key).Scan(&storedHash, &response)
			if err == nil {
				if !bytes.Equal(storedHash, hash[:]) {
					return errCalendarKeyReused
				}
				return json.Unmarshal(response, &result)
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		status, saved, err := change(tx)
		if err != nil {
			return err
		}
		result = calendarResult{Status: status, Saved: saved}
		if key == "" {
			return nil
		}
		response, err := json.Marshal(result)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO phara_calendar_operations(account_id,key,request_hash,response) VALUES($1,$2,$3,$4)`, accountID, key, hash[:], response)
		return err
	})
	if err != nil {
		calendarError(w, err)
		return err
	}
	respond(w, result.Status, result.Saved)
	return nil
}

func calendarError(w http.ResponseWriter, err error) {
	var input calendarInputError
	var taskInput taskInputError
	var field *taskFieldValidationError
	switch {
	case errors.As(err, &input):
		respond(w, http.StatusBadRequest, map[string]string{"error": string(input)})
	// Creating a space task keeps the error codes of the task API.
	case errors.As(err, &taskInput), errors.As(err, &field), errors.Is(err, errTaskNotConfigured), errors.Is(err, errTaskAssignee), errors.Is(err, errTaskStatus):
		taskError(w, err)
	case errors.Is(err, pgx.ErrNoRows):
		respond(w, http.StatusNotFound, map[string]string{"error": "calendar-not-found"})
	case errors.Is(err, errCalendarForbidden):
		respond(w, http.StatusForbidden, map[string]string{"error": err.Error()})
	case errors.Is(err, errCalendarConflict), errors.Is(err, errCalendarKeyReused):
		respond(w, http.StatusConflict, map[string]string{"error": err.Error()})
	default:
		internalError(w, err)
	}
}
