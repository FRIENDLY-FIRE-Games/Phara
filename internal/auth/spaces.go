package auth

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

type spaceSummary struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Emoji     string `json:"emoji"`
	Role      string `json:"role"`
	CanManage bool   `json:"canManage"`
}

type spaceTeam struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
}

type spaceSettings struct {
	OwnerEmail string      `json:"ownerEmail"`
	Domains    []string    `json:"domains"`
	Teams      []spaceTeam `json:"teams"`
}

type spaceDetail struct {
	spaceSummary
	TimeZone string         `json:"timeZone"`
	Settings *spaceSettings `json:"settings,omitempty"`
}

var (
	errSpaceOwner    = errors.New("space owner needs a confirmed account")
	errSpaceTeam     = errors.New("team missing")
	errSpaceTimeZone = errors.New("unknown space time zone")
)

func (s *Service) registerSpaces(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/spaces", s.listSpaces)
	mux.HandleFunc("POST /api/spaces", s.sameOrigin(s.createSpace))
	mux.HandleFunc("GET /api/spaces/{space}", s.readSpace)
	mux.HandleFunc("PUT /api/spaces/{space}/domains", s.sameOrigin(s.editSpace))
	mux.HandleFunc("PUT /api/spaces/{space}/time-zone", s.sameOrigin(s.editSpace))
	mux.HandleFunc("PUT /api/spaces/{space}/emoji", s.sameOrigin(s.editSpace))
	mux.HandleFunc("PUT /api/spaces/{space}/teams/{team}", s.sameOrigin(s.editSpace))
	mux.HandleFunc("DELETE /api/spaces/{space}/teams/{team}", s.sameOrigin(s.editSpace))
	mux.HandleFunc("PUT /api/spaces/{space}/owner", s.sameOrigin(s.editSpace))
}

func (s *Service) listSpaces(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	rows, err := s.db.Query(r.Context(), `SELECT p.id, p.name, p.emoji, COALESCE(a.role, ''),
		($2 OR ($3 AND p.owner_id = $1)) AS manage
		FROM phara_spaces p LEFT JOIN phara_space_member_access a ON a.space_id = p.id AND a.account_id = $1
		WHERE a.role IS NOT NULL OR $2 OR ($3 AND p.owner_id = $1)
		ORDER BY p.name, p.id`, account.ID, account.Admin, account.MFA)
	if err != nil {
		internalError(w, err)
		return
	}
	spaces, err := pgx.CollectRows(rows, pgx.RowToStructByPos[spaceSummary])
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusOK, spaces)
}

func (s *Service) createSpace(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if !account.Admin {
		forbiddenAdmin(w)
		return
	}
	var input struct{ Name string }
	if !readRequest(w, r, &input) {
		return
	}
	name := strings.TrimSpace(input.Name)
	if !validGroupName(name) {
		respond(w, http.StatusBadRequest, map[string]string{"error": "space-name"})
		return
	}
	space := spaceSummary{Name: name, CanManage: true}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO phara_spaces (name, owner_id) VALUES ($1, $2)
			ON CONFLICT (name) DO NOTHING RETURNING id`, name, account.ID).Scan(&space.ID); err != nil {
			return err
		}
		return recordAudit(ctx, tx, s.now(), auditEvent{actor: account.ID, space: space.ID, object: space.ID, kind: "space", action: "space.create", origin: "web"})
	})
	if errors.Is(err, pgx.ErrNoRows) {
		respond(w, http.StatusConflict, map[string]string{"error": "space-exists"})
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}
	respond(w, http.StatusCreated, space)
}

func (s *Service) readSpace(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	spaceID, err := strconv.ParseInt(r.PathValue("space"), 10, 64)
	if err != nil || spaceID < 1 {
		spaceError(w, pgx.ErrNoRows)
		return
	}
	ctx := r.Context()
	var result spaceDetail
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var ownerID int64
		var ownerEmail string
		err := tx.QueryRow(ctx, `SELECT p.id, p.name, p.owner_id, a.email, p.time_zone, p.emoji
			FROM phara_spaces p JOIN phara_accounts a ON a.id = p.owner_id
			WHERE p.id = $1 FOR SHARE OF p`, spaceID).Scan(&result.ID, &result.Name, &ownerID, &ownerEmail, &result.TimeZone, &result.Emoji)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `SELECT COALESCE((SELECT role FROM phara_space_member_access
			WHERE account_id = $1 AND space_id = $2), '')`, account.ID, spaceID).Scan(&result.Role)
		if err != nil {
			return err
		}
		result.CanManage = account.Admin || (account.MFA && ownerID == account.ID)
		if !result.CanManage {
			if result.Role == "" {
				return pgx.ErrNoRows
			}
			return nil
		}
		domainRows, err := tx.Query(ctx, `SELECT domain FROM phara_space_domains WHERE space_id = $1 ORDER BY domain`, spaceID)
		if err != nil {
			return err
		}
		domains, err := pgx.CollectRows(domainRows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		teamRows, err := tx.Query(ctx, `SELECT t.id, t.name, COALESCE(g.role, '')
			FROM phara_teams t LEFT JOIN phara_space_teams g ON g.team_id = t.id AND g.space_id = $1
			ORDER BY t.name, t.id`, spaceID)
		if err != nil {
			return err
		}
		teams, err := pgx.CollectRows(teamRows, pgx.RowToStructByPos[spaceTeam])
		result.Settings = &spaceSettings{OwnerEmail: ownerEmail, Domains: domains, Teams: teams}
		return err
	})
	if err != nil {
		spaceError(w, err)
		return
	}
	respond(w, http.StatusOK, result)
}

func (s *Service) editSpace(w http.ResponseWriter, r *http.Request) {
	account, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	spaceID, err := strconv.ParseInt(r.PathValue("space"), 10, 64)
	if err != nil || spaceID < 1 {
		spaceError(w, pgx.ErrNoRows)
		return
	}
	ctx := r.Context()
	var change func(pgx.Tx, int64) error
	changesAccess := r.PathValue("team") != "" || strings.HasSuffix(r.Pattern, "/domains")
	event := auditEvent{actor: account.ID, space: spaceID, object: spaceID, kind: "space", origin: "web"}
	switch {
	case strings.HasSuffix(r.Pattern, "/owner"):
		if !account.Admin {
			forbiddenAdmin(w)
			return
		}
		var input struct{ Email string }
		if !readRequest(w, r, &input) {
			return
		}
		ownerEmail, err := address(input.Email)
		if err != nil {
			respond(w, http.StatusBadRequest, map[string]string{"error": "email"})
			return
		}
		change = func(tx pgx.Tx, oldOwner int64) error {
			if err := transferSpace(ctx, tx, spaceID, oldOwner, ownerEmail); err != nil {
				return err
			}
			var owner int64
			if err := tx.QueryRow(ctx, "SELECT owner_id FROM phara_spaces WHERE id=$1", spaceID).Scan(&owner); err != nil {
				return err
			}
			if owner != oldOwner {
				event.action, event.kind, event.object = "space.owner", "account", owner
			}
			return nil
		}
	case strings.HasSuffix(r.Pattern, "/emoji"):
		var input struct{ Emoji *string }
		if !readRequest(w, r, &input) {
			return
		}
		if input.Emoji == nil || !validSpaceEmoji(*input.Emoji) {
			respond(w, http.StatusBadRequest, map[string]string{"error": "space-emoji"})
			return
		}
		emoji := strings.TrimSpace(*input.Emoji)
		change = func(tx pgx.Tx, _ int64) error {
			if emoji != "" {
				if err := validateEmojiValue(ctx, tx, emoji, true); err != nil {
					return err
				}
			}
			result, err := tx.Exec(ctx, `UPDATE phara_spaces SET emoji=$2 WHERE id=$1 AND emoji<>$2`, spaceID, emoji)
			if err == nil && result.RowsAffected() > 0 {
				event.action = "space.emoji"
			}
			return err
		}
	case strings.HasSuffix(r.Pattern, "/time-zone"):
		var input struct{ TimeZone string }
		if !readRequest(w, r, &input) {
			return
		}
		zone := strings.TrimSpace(input.TimeZone)
		if zone == "" || len(zone) > 100 || strings.ContainsRune(zone, 0) {
			spaceError(w, errSpaceTimeZone)
			return
		}
		change = func(tx pgx.Tx, _ int64) error {
			var valid bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_timezone_names WHERE name=$1 AND name<>'localtime')`, zone).Scan(&valid); err != nil {
				return err
			}
			if !valid {
				return errSpaceTimeZone
			}
			result, err := tx.Exec(ctx, `UPDATE phara_spaces SET time_zone=$2 WHERE id=$1 AND time_zone<>$2`, spaceID, zone)
			if err == nil && result.RowsAffected() > 0 {
				event.action = "space.time-zone"
			}
			return err
		}
	case strings.HasSuffix(r.Pattern, "/domains"):
		var input struct{ Domains []string }
		if !readRequest(w, r, &input) {
			return
		}
		domains, valid := normalizeDomains(input.Domains)
		if !valid || input.Domains == nil {
			respond(w, http.StatusBadRequest, map[string]string{"error": "domains"})
			return
		}
		change = func(tx pgx.Tx, _ int64) error {
			event.action = "space.domains"
			if _, err := tx.Exec(ctx, `DELETE FROM phara_space_domains WHERE space_id = $1 AND NOT domain = ANY($2::text[])`, spaceID, domains); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, `INSERT INTO phara_space_domains (space_id, domain)
				SELECT $1, domain FROM unnest($2::text[]) AS domain ON CONFLICT DO NOTHING`, spaceID, domains)
			return err
		}
	default:
		teamID, err := strconv.ParseInt(r.PathValue("team"), 10, 64)
		if err != nil || teamID < 1 {
			spaceError(w, errSpaceTeam)
			return
		}
		if r.Method == http.MethodDelete {
			change = func(tx pgx.Tx, _ int64) error {
				result, err := tx.Exec(ctx, `DELETE FROM phara_space_teams WHERE space_id = $1 AND team_id = $2`, spaceID, teamID)
				if err == nil && result.RowsAffected() != 0 {
					event.action, event.kind, event.object = "space.team.revoke", "team", teamID
				}
				return err
			}
		} else {
			var input struct{ Role string }
			if !readRequest(w, r, &input) {
				return
			}
			if input.Role != "reader" && input.Role != "editor" {
				respond(w, http.StatusBadRequest, map[string]string{"error": "space-role"})
				return
			}
			change = func(tx pgx.Tx, _ int64) error {
				event.action, event.kind, event.object, event.role = "space.team.grant", "team", teamID, input.Role
				result, err := tx.Exec(ctx, `INSERT INTO phara_space_teams (space_id, team_id, role)
					SELECT $1, id, $3 FROM phara_teams WHERE id = $2
					ON CONFLICT (space_id, team_id) DO UPDATE SET role = EXCLUDED.role`, spaceID, teamID, input.Role)
				if err == nil && result.RowsAffected() == 0 {
					return errSpaceTeam
				}
				return err
			}
		}
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var ownerID int64
		if err := tx.QueryRow(ctx, `SELECT owner_id FROM phara_spaces WHERE id = $1 FOR UPDATE`, spaceID).Scan(&ownerID); err != nil {
			return err
		}
		if !account.Admin && (!account.MFA || ownerID != account.ID) {
			return pgx.ErrNoRows
		}
		if changesAccess {
			if err := lockSpaceTeams(ctx, tx, spaceID); err != nil {
				return err
			}
		}
		if err := change(tx, ownerID); err != nil {
			return err
		}
		if event.action == "" {
			return nil
		}
		now := s.now()
		if changesAccess {
			if err := clearInvalidTaskAssignees(ctx, tx, now, account.ID, &spaceID, nil, nil); err != nil {
				return err
			}
		}
		return recordAudit(ctx, tx, now, event)
	})
	if err != nil {
		spaceError(w, err)
		return
	}
	respond(w, http.StatusOK, map[string]bool{"saved": true})
}

func transferSpace(ctx context.Context, tx pgx.Tx, spaceID, previousOwner int64, email string) error {
	// The same account locks serialize ownership changes with password and TOTP operations.
	rows, err := tx.Query(ctx, `SELECT id, email, is_first_admin FROM phara_accounts
		WHERE (id = $1 OR email = $2) AND activated_at IS NOT NULL ORDER BY id FOR UPDATE`, previousOwner, email)
	if err != nil {
		return err
	}
	type ownershipAccount struct {
		ID    int64
		Email string
		Admin bool
	}
	candidates, err := pgx.CollectRows(rows, pgx.RowToStructByPos[ownershipAccount])
	if err != nil {
		return err
	}
	for _, next := range candidates {
		if next.Email != email {
			continue
		}
		if next.ID == previousOwner {
			return nil
		}
		if !next.Admin {
			if err := revokeAccountAccess(ctx, tx, next.ID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE phara_spaces SET owner_id = $2 WHERE id = $1`, spaceID, next.ID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM phara_account_recovery r USING phara_accounts a
			WHERE r.account_id = $1 AND r.kind = 'totp' AND a.id = r.account_id AND NOT a.is_first_admin
			AND NOT EXISTS (SELECT 1 FROM phara_spaces WHERE owner_id = a.id)`, previousOwner)
		return err
	}
	return errSpaceOwner
}

func isSpaceOwner(ctx context.Context, tx pgx.Tx, accountID int64) (bool, error) {
	var owner bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM phara_spaces WHERE owner_id = $1)`, accountID).Scan(&owner)
	return owner, err
}

func spaceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		respond(w, http.StatusNotFound, map[string]string{"error": "space"})
	case errors.Is(err, errSpaceOwner):
		respond(w, http.StatusNotFound, map[string]string{"error": "space-owner"})
	case errors.Is(err, errSpaceTeam):
		respond(w, http.StatusNotFound, map[string]string{"error": "space-team"})
	case errors.Is(err, errEmojiInvalid):
		respond(w, http.StatusBadRequest, map[string]string{"error": "space-emoji"})
	case errors.Is(err, errSpaceTimeZone):
		respond(w, http.StatusBadRequest, map[string]string{"error": "space-time-zone"})
	default:
		internalError(w, err)
	}
}

// A space icon is a single Unicode symbol or joined emoji sequence, not arbitrary text or markup.
// This also permits flags and keycap emoji and has a conservative size bound.
const emojiComponent = `(?:[\p{So}\x{2600}-\x{27BF}\x{1F300}-\x{1FAFF}\x{203C}\x{2049}\x{2139}\x{2194}\x{25FB}-\x{25FE}\x{2934}\x{2935}\x{3030}\x{303D}]\x{FE0F}?[\x{1F3FB}-\x{1F3FF}]?)`

var spaceEmojiPattern = regexp.MustCompile(`^(?:\x{1F3F4}(?:\x{E0067}\x{E0062}\x{E0065}\x{E006E}\x{E0067}|\x{E0067}\x{E0062}\x{E0073}\x{E0063}\x{E0074}|\x{E0067}\x{E0062}\x{E0077}\x{E006C}\x{E0073})\x{E007F}|[\x{1F1E6}-\x{1F1FF}]{2}|[0-9#*]\x{FE0F}?\x{20E3}|` + emojiComponent + `(?:\x{200D}` + emojiComponent + `)*)$`)

func validSpaceEmoji(value string) bool {
	value = strings.TrimSpace(value)
	_, custom := customEmojiID(value)
	return value == "" || custom || (utf8.RuneCountInString(value) <= 32 && spaceEmojiPattern.MatchString(value))
}
