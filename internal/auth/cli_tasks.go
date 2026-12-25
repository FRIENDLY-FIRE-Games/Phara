package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

func (s *Service) registerCLITasks(mux *http.ServeMux) {
	register := func(route string, handler http.HandlerFunc) {
		if s.tasksDisabled {
			handler = func(w http.ResponseWriter, _ *http.Request) {
				respond(w, http.StatusNotFound, map[string]string{"error": "tasks-disabled"})
			}
		}
		mux.HandleFunc(route, handler)
	}
	register("GET /api/v1/spaces/{space}/tasks", s.cliTaskSearch)
	register("GET /api/v1/tasks/{task}", s.cliTaskRead)
	register("GET /api/v1/spaces/{space}/people/mention-targets", s.cliMentionTargets)
	register("POST /api/v1/spaces/{space}/tasks", s.cliTaskCreate)
	register("PATCH /api/v1/tasks/{task}", s.cliTaskUpdate)
	register("POST /api/v1/tasks/{task}/transitions", s.cliTaskUpdate)
	register("POST /api/v1/tasks/{task}/links", s.cliTaskUpdate)
}

func (s *Service) cliTaskSearch(w http.ResponseWriter, r *http.Request) {
	var page taskSearchPage
	err := s.withCLI(r, func(tx pgx.Tx, accountID int64) error {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		spaceID, err := positiveID(r.PathValue("space"))
		if err != nil {
			return err
		}
		if _, err := libraryRole(ctx, tx, accountID, spaceID); err != nil {
			return err
		}
		filters, ok := readTaskSearchFilters(w, r)
		if !ok {
			return errCLIResponse
		}
		page, err = searchTasks(ctx, tx, accountID, &spaceID, filters)
		if ctx.Err() == context.DeadlineExceeded {
			return context.DeadlineExceeded
		}
		return err
	})
	switch {
	case errors.Is(err, errCLIResponse):
		return
	case errors.Is(err, context.DeadlineExceeded):
		respond(w, http.StatusGatewayTimeout, map[string]string{"error": "task-search-timeout"})
	case err != nil:
		cliError(w, err)
	default:
		respond(w, http.StatusOK, page)
	}
}

func (s *Service) cliTaskRead(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var result struct {
		taskDetail
		SpaceID int64 `json:"spaceId"`
	}
	err := s.withCLI(r, func(tx pgx.Tx, accountID int64) error {
		id, err := positiveID(r.PathValue("task"))
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, "SELECT space_id FROM phara_tasks WHERE id=$1", id).Scan(&result.SpaceID); err != nil {
			return err
		}
		role, err := libraryRole(ctx, tx, accountID, result.SpaceID)
		if err != nil {
			return err
		}
		result.taskDetail, err = loadTaskDetail(ctx, tx, accountID, result.SpaceID, id, role)
		if err != nil || r.Method == http.MethodHead {
			return err
		}
		return recordAudit(ctx, tx, s.now(), auditEvent{
			actor: accountID, space: result.SpaceID, object: id, kind: "task", action: "task.read", origin: "cli",
		})
	})
	if err != nil {
		cliError(w, err)
		return
	}
	respond(w, http.StatusOK, result)
}

func (s *Service) cliMentionTargets(w http.ResponseWriter, r *http.Request) {
	query := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q"))), "@")
	if utf8.RuneCountInString(query) > 80 || strings.ContainsRune(query, 0) {
		invalidLibraryInput(w, "mention-search")
		return
	}
	var people []PersonRef
	err := s.withCLI(r, func(tx pgx.Tx, accountID int64) error {
		spaceID, err := positiveID(r.PathValue("space"))
		if err != nil {
			return err
		}
		role, err := libraryRole(r.Context(), tx, accountID, spaceID)
		if err != nil {
			return err
		}
		if role != "editor" {
			return errLibraryReadOnly
		}
		if err := s.permitMentionSearch(accountID); err != nil {
			return err
		}
		people, err = searchSpacePeople(r.Context(), tx, spaceID, query)
		return err
	})
	if err != nil {
		if errors.Is(err, errMentionRate) {
			respond(w, http.StatusTooManyRequests, map[string]string{"error": "mention-rate"})
			return
		}
		if errors.Is(err, errCLIAuth) {
			cliError(w, err)
		} else {
			taskError(w, err)
		}
		return
	}
	respond(w, http.StatusOK, people)
}
