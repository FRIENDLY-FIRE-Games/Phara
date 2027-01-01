package auth

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
)

var errPasswordPolicy = errors.New("password does not meet the current policy")

type passwordPolicy struct {
	MinimumLength int  `json:"minimumLength"`
	Configurable  bool `json:"configurable"`
}

type passwordPolicyReader interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

// The same settings row is locked by password writers and policy changes.
// JSON projection permits the previous schema to keep its original 15-character
// minimum without pretending the configurable policy is installed.
func readPasswordPolicy(ctx context.Context, db passwordPolicyReader, lock bool) (passwordPolicy, error) {
	var policy passwordPolicy
	var minimum *int
	var schemaVersion int
	query := `SELECT (to_jsonb(s)->>'password_min_length')::integer,
		to_jsonb(s) ? 'password_min_length',
		(SELECT max(version) FROM phara_schema_migrations)
		FROM phara_auth_settings AS s WHERE singleton`
	if lock {
		query += " FOR SHARE"
	}
	if err := db.QueryRow(ctx, query).Scan(&minimum, &policy.Configurable, &schemaVersion); err != nil {
		return policy, err
	}
	if schemaVersion < 74 && !policy.Configurable && minimum == nil {
		policy.MinimumLength = defaultPasswordMinimum
		return policy, nil
	}
	if schemaVersion < 74 || !policy.Configurable || minimum == nil || !validPasswordMinimum(*minimum) {
		return policy, errPasswordPolicy
	}
	policy.MinimumLength = *minimum
	return policy, nil
}

func writePasswordPolicyError(w http.ResponseWriter, minimum int) {
	respond(w, http.StatusBadRequest, map[string]any{"error": "password", "minimumLength": minimum})
}

func (s *Service) getPublicPasswordPolicy(w http.ResponseWriter, r *http.Request) {
	policy, err := readPasswordPolicy(r.Context(), s.db, false)
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, map[string]int{"minimumLength": policy.MinimumLength})
}

func (s *Service) getAdminPasswordPolicy(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdminAccount(w, r); !ok {
		return
	}
	policy, err := readPasswordPolicy(r.Context(), s.db, false)
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, policy)
}

func (s *Service) setPasswordPolicy(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAdminAccount(w, r)
	if !ok {
		return
	}
	var input struct {
		MinimumLength int `json:"minimumLength"`
	}
	if !readRequest(w, r, &input) {
		return
	}
	if !validPasswordMinimum(input.MinimumLength) {
		respond(w, http.StatusBadRequest, map[string]string{"error": "password-minimum"})
		return
	}
	ctx := r.Context()
	var policy passwordPolicy
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var err error
		policy, err = readPasswordPolicy(ctx, tx, false)
		if err != nil || !policy.Configurable {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE phara_auth_settings SET password_min_length=$1 WHERE singleton`, input.MinimumLength)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return errors.New("password policy row unavailable")
		}
		policy.MinimumLength = input.MinimumLength
		return recordAudit(ctx, tx, s.now(), auditEvent{actor: account.ID, action: "settings.password-minimum", origin: "web"})
	})
	if err != nil {
		internalError(w, err)
		return
	}
	if !policy.Configurable {
		respond(w, http.StatusConflict, map[string]string{"error": "password-policy-unavailable"})
		return
	}
	respond(w, http.StatusOK, policy)
}
