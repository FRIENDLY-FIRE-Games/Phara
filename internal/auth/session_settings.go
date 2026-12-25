package auth

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

type sessionSettings struct {
	RememberDays int `json:"rememberDays"`
}

func readSessionSettings(ctx context.Context, db interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}) (sessionSettings, error) {
	var settings sessionSettings
	err := db.QueryRow(ctx, `SELECT remember_days FROM phara_auth_settings WHERE singleton`).Scan(&settings.RememberDays)
	return settings, err
}

func loginLifetime(ctx context.Context, tx pgx.Tx, remember bool) (time.Duration, error) {
	if !remember {
		return sessionLifetime, nil
	}
	settings, err := readSessionSettings(ctx, tx)
	return time.Duration(settings.RememberDays) * 24 * time.Hour, err
}

func (s *Service) getSessionSettings(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdminAccount(w, r); !ok {
		return
	}
	settings, err := readSessionSettings(r.Context(), s.db)
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, settings)
}

func (s *Service) setSessionSettings(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAdminAccount(w, r)
	if !ok {
		return
	}
	var input sessionSettings
	if !readRequest(w, r, &input) {
		return
	}
	if input.RememberDays < 1 || input.RememberDays > 365 {
		respond(w, http.StatusBadRequest, map[string]string{"error": "remember-days"})
		return
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE phara_auth_settings SET remember_days=$1 WHERE singleton`, input.RememberDays); err != nil {
			return err
		}
		return recordAudit(ctx, tx, s.now(), auditEvent{actor: account.ID, action: "settings.remember-me", origin: "web"})
	})
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, input)
}
