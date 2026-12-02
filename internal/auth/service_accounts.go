package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
)

type serviceAccount struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Credentials []int64 `json:"credentials,omitempty"`
}

type serviceAccess struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
}

func (s *Service) listServiceAccounts(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	rows, err := s.db.Query(r.Context(), `SELECT service.account_id,service.name,ARRAY(
		SELECT id FROM phara_cli_connections WHERE account_id=service.account_id ORDER BY id DESC)
		FROM phara_service_accounts service ORDER BY service.name`)
	if err != nil {
		internalError(w, err)
		return
	}
	result, err := pgx.CollectRows(rows, pgx.RowToStructByPos[serviceAccount])
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, result)
}

func (s *Service) createServiceAccount(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAdminAccount(w, r)
	if !ok {
		return
	}
	var input struct{ Name string }
	if !readRequest(w, r, &input) {
		return
	}
	result := serviceAccount{Name: strings.TrimSpace(input.Name)}
	if !validGroupName(result.Name) {
		invalidLibraryInput(w, "service-name")
		return
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		privateID, _ := newToken()
		if err := tx.QueryRow(ctx, "INSERT INTO phara_accounts (email) VALUES ($1) RETURNING id",
			strings.ToLower(privateID)+"@service.phara.invalid").Scan(&result.ID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO phara_service_accounts (account_id,name) VALUES ($1,$2)
			ON CONFLICT (name) DO NOTHING RETURNING account_id`, result.ID, result.Name).Scan(&result.ID); err != nil {
			return err
		}
		return recordAudit(ctx, tx, s.now(), auditEvent{actor: account.ID, object: result.ID, kind: "service", action: "service.create", origin: "web"})
	})
	if errors.Is(err, pgx.ErrNoRows) {
		respond(w, http.StatusConflict, map[string]string{"error": "service-exists"})
	} else if err != nil {
		internalError(w, err)
	} else {
		respond(w, http.StatusCreated, result)
	}
}

func (s *Service) issueServiceCredential(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAdminAccount(w, r)
	if !ok {
		return
	}
	accountID, err := positiveID(r.PathValue("account"))
	if err != nil {
		libraryError(w, err)
		return
	}
	token, digest := newToken()
	result := cliCredential{Token: token}
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO phara_cli_connections (account_id,token_hash)
			SELECT account_id,$2 FROM phara_service_accounts WHERE account_id=$1 RETURNING id`, accountID, digest).Scan(&result.ID); err != nil {
			return err
		}
		return recordAudit(ctx, tx, s.now(), auditEvent{actor: account.ID, object: accountID, related: result.ID,
			kind: "service", action: "service.credential.issue", origin: "web"})
	})
	if err != nil {
		libraryError(w, err)
		return
	}
	respond(w, http.StatusCreated, result)
}

func (s *Service) revokeServiceCredential(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAdminAccount(w, r)
	if !ok {
		return
	}
	accountID, accountErr := positiveID(r.PathValue("account"))
	connectionID, connectionErr := positiveID(r.PathValue("connection"))
	if accountErr != nil || connectionErr != nil {
		libraryError(w, pgx.ErrNoRows)
		return
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		rows, err := tx.Exec(ctx, `DELETE FROM phara_cli_connections
			WHERE id=$1 AND account_id IN (SELECT account_id FROM phara_service_accounts WHERE account_id=$2)`, connectionID, accountID)
		if err != nil || rows.RowsAffected() == 0 {
			return err
		}
		return recordAudit(ctx, tx, s.now(), auditEvent{actor: account.ID, object: accountID, related: connectionID,
			kind: "service", action: "service.credential.revoke", origin: "web"})
	})
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, map[string]bool{"revoked": true})
}

func (s *Service) manageServiceAccess(r *http.Request, spaceID int64, write bool, operation func(context.Context, pgx.Tx) error) error {
	ctx := r.Context()
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		account, err := s.querySession(r, tx)
		if err != nil {
			return err
		}
		query := "SELECT owner_id FROM phara_spaces WHERE id=$1"
		if write {
			query += " FOR UPDATE"
		}
		var ownerID int64
		if err := tx.QueryRow(ctx, query, spaceID).Scan(&ownerID); err != nil {
			return err
		}
		if !account.Admin && (!account.MFA || account.ID != ownerID) {
			return pgx.ErrNoRows
		}
		return operation(ctx, tx)
	})
}

func (s *Service) listServiceAccess(w http.ResponseWriter, r *http.Request, _, spaceID int64) {
	var result []serviceAccess
	err := s.manageServiceAccess(r, spaceID, false, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT service.account_id,service.name,COALESCE(grant_row.role,'')
			FROM phara_service_accounts service LEFT JOIN phara_service_space_grants grant_row
				ON grant_row.account_id=service.account_id AND grant_row.space_id=$1
			ORDER BY service.name`, spaceID)
		if err != nil {
			return err
		}
		result, err = pgx.CollectRows(rows, pgx.RowToStructByPos[serviceAccess])
		return err
	})
	if err != nil {
		spaceError(w, err)
		return
	}
	respond(w, http.StatusOK, result)
}

func (s *Service) setServiceAccess(w http.ResponseWriter, r *http.Request, actorID, spaceID int64) {
	accountID, err := positiveID(r.PathValue("account"))
	if err != nil {
		libraryError(w, err)
		return
	}
	var input struct{ Role string }
	if r.Method != http.MethodDelete {
		if !readRequest(w, r, &input) {
			return
		}
		if input.Role != "reader" && input.Role != "editor" {
			invalidLibraryInput(w, "space-role")
			return
		}
	}
	err = s.manageServiceAccess(r, spaceID, true, func(ctx context.Context, tx pgx.Tx) error {
		event := auditEvent{actor: actorID, space: spaceID, object: accountID, kind: "service", origin: "web"}
		if r.Method == http.MethodDelete {
			result, err := tx.Exec(ctx, "DELETE FROM phara_service_space_grants WHERE space_id=$1 AND account_id=$2", spaceID, accountID)
			if err != nil || result.RowsAffected() == 0 {
				return err
			}
			event.action = "space.service.revoke"
			return recordAudit(ctx, tx, s.now(), event)
		}
		result, err := tx.Exec(ctx, `INSERT INTO phara_service_space_grants (space_id,account_id,role)
			SELECT $1,account_id,$3 FROM phara_service_accounts WHERE account_id=$2
			ON CONFLICT (space_id,account_id) DO UPDATE SET role=excluded.role`, spaceID, accountID, input.Role)
		if err != nil {
			return err
		}
		if result.RowsAffected() != 1 {
			return pgx.ErrNoRows
		}
		event.action, event.role = "space.service.grant", input.Role
		return recordAudit(ctx, tx, s.now(), event)
	})
	if err != nil {
		spaceError(w, err)
		return
	}
	respond(w, http.StatusOK, map[string]bool{"saved": true})
}
