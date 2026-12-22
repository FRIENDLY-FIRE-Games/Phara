package auth

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

type teamSummary struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	CanManage bool   `json:"canManage"`
}

type teamMember struct {
	ID     int64  `json:"id"`
	Email  string `json:"email"`
	Leader bool   `json:"leader"`
}

var (
	errTeamMember = errors.New("team member unavailable")
	errTeamLeader = errors.New("only an administrator can change a team leader")
)

func (s *Service) listTeams(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	rows, err := s.db.Query(r.Context(), `SELECT t.id, t.name, $2 OR COALESCE(m.is_leader, false)
		FROM phara_teams t LEFT JOIN phara_team_members m ON m.team_id = t.id AND m.account_id = $1
		WHERE $2 OR m.account_id IS NOT NULL ORDER BY t.name, t.id`, account.ID, account.Admin)
	if err != nil {
		internalError(w, err)
		return
	}
	teams, err := pgx.CollectRows(rows, pgx.RowToStructByPos[teamSummary])
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, teams)
}

func (s *Service) createTeam(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAdminAccount(w, r)
	if !ok {
		return
	}
	var input struct{ Name string }
	if !readRequest(w, r, &input) {
		return
	}
	name := strings.TrimSpace(input.Name)
	if !validGroupName(name) {
		respond(w, http.StatusBadRequest, map[string]string{"error": "team-name"})
		return
	}
	team := teamSummary{Name: name, CanManage: true}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO phara_teams (name) VALUES ($1)
			ON CONFLICT (name) DO NOTHING RETURNING id`, name).Scan(&team.ID); err != nil {
			return err
		}
		return recordAudit(ctx, tx, s.now(), auditEvent{actor: account.ID, object: team.ID, kind: "team", action: "team.create", origin: "web"})
	})
	if errors.Is(err, pgx.ErrNoRows) {
		respond(w, http.StatusConflict, map[string]string{"error": "team-exists"})
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusCreated, team)
}

func validGroupName(name string) bool {
	return name != "" && utf8.RuneCountInString(name) <= 100 && !strings.ContainsAny(name, "\r\n\x00")
}

func (s *Service) teamRoster(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	teamID, err := strconv.ParseInt(r.PathValue("team"), 10, 64)
	if err != nil || teamID < 1 {
		respond(w, http.StatusNotFound, map[string]string{"error": "team"})
		return
	}
	var input struct {
		Email  string
		Leader *bool
	}
	var memberID int64
	switch r.Method {
	case http.MethodPut:
		if !readRequest(w, r, &input) {
			return
		}
		input.Email, err = address(input.Email)
		if err != nil {
			respond(w, http.StatusBadRequest, map[string]string{"error": "email"})
			return
		}
	case http.MethodDelete:
		memberID, err = strconv.ParseInt(r.PathValue("member"), 10, 64)
		if err != nil || memberID < 1 {
			respond(w, http.StatusNotFound, map[string]string{"error": "team-member"})
			return
		}
	}
	var result any
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := lockManagedTeam(ctx, tx, teamID, account); err != nil {
			return err
		}
		switch r.Method {
		case http.MethodPut:
			return setTeamMember(ctx, tx, s.now(), teamID, account, input.Email, input.Leader)
		case http.MethodDelete:
			return removeTeamMember(ctx, tx, s.now(), teamID, account, memberID)
		default:
			rows, err := tx.Query(ctx, `SELECT a.id, a.email, m.is_leader
				FROM phara_team_members m JOIN phara_accounts a ON a.id = m.account_id
				WHERE m.team_id = $1 ORDER BY m.is_leader DESC, a.email`, teamID)
			if err != nil {
				return err
			}
			result, err = pgx.CollectRows(rows, pgx.RowToStructByPos[teamMember])
			return err
		}
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		respond(w, http.StatusNotFound, map[string]string{"error": "team"})
	case errors.Is(err, errTeamMember):
		respond(w, http.StatusNotFound, map[string]string{"error": "team-member"})
	case errors.Is(err, errTeamLeader):
		respond(w, http.StatusForbidden, map[string]string{"error": "team-leader"})
	case err != nil:
		internalError(w, err)
	case r.Method == http.MethodGet || r.Method == http.MethodHead:
		respond(w, http.StatusOK, result)
	default:
		respond(w, http.StatusOK, map[string]bool{"saved": true})
	}
}

func lockManagedTeam(ctx context.Context, tx pgx.Tx, teamID int64, account browserSession) error {
	var locked int64
	if err := tx.QueryRow(ctx, `SELECT id FROM phara_teams WHERE id = $1 FOR UPDATE`, teamID).Scan(&locked); err != nil {
		return err
	}
	// Check the current membership after waiting for concurrent changes to this team.
	if account.Admin {
		return nil
	}
	return tx.QueryRow(ctx, `SELECT team_id FROM phara_team_members
		WHERE team_id = $1 AND account_id = $2 AND is_leader`, teamID, account.ID).Scan(&locked)
}

func setTeamMember(ctx context.Context, tx pgx.Tx, at time.Time, teamID int64, actor browserSession, email string, leader *bool) error {
	if leader != nil && !actor.Admin {
		return errTeamLeader
	}
	var accountID int64
	err := tx.QueryRow(ctx, `SELECT id FROM phara_accounts WHERE email = $1 AND activated_at IS NOT NULL`, email).Scan(&accountID)
	if errors.Is(err, pgx.ErrNoRows) {
		return errTeamMember
	}
	if err != nil {
		return err
	}
	rows, err := tx.Exec(ctx, `INSERT INTO phara_team_members (team_id, account_id, is_leader) VALUES ($1, $2, COALESCE($3::boolean, false))
		ON CONFLICT (team_id, account_id) DO UPDATE SET is_leader = EXCLUDED.is_leader
		WHERE $3 IS NOT NULL AND phara_team_members.is_leader IS DISTINCT FROM EXCLUDED.is_leader`, teamID, accountID, leader)
	if err != nil || rows.RowsAffected() == 0 {
		return err
	}
	role := "member"
	if leader != nil && *leader {
		role = "leader"
	}
	return auditTeamMember(ctx, tx, at, actor.ID, teamID, accountID, "team.member.set", role)
}

func removeTeamMember(ctx context.Context, tx pgx.Tx, at time.Time, teamID int64, actor browserSession, accountID int64) error {
	var leader bool
	err := tx.QueryRow(ctx, `SELECT is_leader FROM phara_team_members
		WHERE team_id = $1 AND account_id = $2`, teamID, accountID).Scan(&leader)
	if errors.Is(err, pgx.ErrNoRows) {
		return errTeamMember
	}
	if err != nil {
		return err
	}
	if leader && !actor.Admin {
		return errTeamLeader
	}
	// Removals from different teams must observe each other's changes for this account.
	if _, err := tx.Exec(ctx, `SELECT id FROM phara_accounts WHERE id=$1 FOR NO KEY UPDATE`, accountID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM phara_team_members WHERE team_id = $1 AND account_id = $2`, teamID, accountID); err != nil {
		return err
	}
	if err := clearInvalidTaskAssignees(ctx, tx, at, actor.ID, nil, &teamID, &accountID); err != nil {
		return err
	}
	return auditTeamMember(ctx, tx, at, actor.ID, teamID, accountID, "team.member.remove", "")
}

func auditTeamMember(ctx context.Context, tx pgx.Tx, at time.Time, actor, team, member int64, action, role string) error {
	// One team can affect several spaces whose owners have independent access to the journal.
	_, err := tx.Exec(ctx, `INSERT INTO phara_audit_events
		(occurred_at, actor_id, space_id, action, origin, object_kind, object_id, related_id, role)
		SELECT $1,$2,space_id,$5,'web','account',$4,$3,NULLIF($6,'') FROM (
			SELECT space_id FROM phara_space_teams WHERE team_id=$3
			UNION ALL SELECT NULL::bigint WHERE NOT EXISTS (SELECT 1 FROM phara_space_teams WHERE team_id=$3)
		) scope`, at, actor, team, member, action, role)
	return err
}
