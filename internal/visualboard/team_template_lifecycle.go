package visualboard

import (
	"context"
	"encoding/hex"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type TeamTemplateCatalogEntry struct {
	Meta         TeamTemplateMeta `json:"meta"`
	LayoutSHA256 string           `json:"layoutSha256"`
	CanWithdraw  bool             `json:"canWithdraw"`
}

const activeTemplatePredicate = `NOT EXISTS(SELECT 1 FROM phara_board_team_template_withdrawals w WHERE w.source_board_id=t.source_board_id AND w.team_id=t.team_id AND w.template_id=t.id)`

// List current visible active templates for one explicit source board/team.
// No global discovery, creator IDs, captured frame/source metadata, payload or
// historic generation. A bool communicates only the caller's own ability.
func (r *Repository) ListTeamTemplates(ctx context.Context, scope Scope, board ID, generation, team int64) ([]TeamTemplateCatalogEntry, error) {
	if !board.Valid() || generation < 1 || generation > MaxWireInteger || team < 1 || team > MaxWireInteger {
		return nil, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out := []TeamTemplateCatalogEntry{}
	e := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		v, p, e := r.lockScope(ctx, tx, scope)
		if e != nil {
			return e
		}
		b, e := readBoard(ctx, tx, scope.SpaceID, false)
		if errors.Is(e, pgx.ErrNoRows) {
			return ErrForbidden
		}
		if e != nil {
			return e
		}
		perm := Permissions(b, v, p)
		if !v.Human || !r.boundBoardMatches(b) || b.ID != board || perm&View == 0 {
			return ErrForbidden
		}
		if b.Generation != generation {
			return ErrConflict
		}
		if e = lockTemplateTeam(ctx, tx, scope, team); e != nil {
			return e
		}
		rows, e := tx.Query(ctx, `SELECT t.id::text,t.name,t.include_text,t.omitted,t.payload_sha256,t.creator_id FROM phara_board_team_templates t WHERE t.source_board_id=$1::uuid AND t.team_id=$2 AND t.generation=$3 AND `+activeTemplatePredicate+` ORDER BY t.id LIMIT $4`, string(board), team, generation, MaxTeamTemplatesPerBoard+1)
		if e != nil {
			return e
		}
		defer rows.Close()
		var previous ID
		for rows.Next() {
			var item TeamTemplateCatalogEntry
			var id string
			var digest []byte
			var creator int64
			if e = rows.Scan(&id, &item.Meta.Name, &item.Meta.IncludeText, &item.Meta.Omitted, &digest, &creator); e != nil {
				return e
			}
			item.Meta.ID = ID(id)
			item.LayoutSHA256 = hex.EncodeToString(digest)
			if !item.Meta.ID.Valid() || item.Meta.ID <= previous || !validVersionName(item.Meta.Name) || creator < 1 || creator > MaxWireInteger {
				return ErrInvalid
			}
			if _, e = ParseRequestHash(item.LayoutSHA256); e != nil {
				return ErrInvalid
			}
			item.CanWithdraw = perm&Edit != 0 && creator == v.AccountID && r.collaboration == nil
			previous = item.Meta.ID
			out = append(out, item)
			if len(out) > MaxTeamTemplatesPerBoard {
				return ErrInvalid
			}
		}
		return rows.Err()
	})
	if e != nil {
		return nil, e
	}
	return out, nil
}

type TeamTemplateWithdrawRequest struct {
	BoardID, TemplateID ID
	Generation, TeamID  int64
	LayoutSHA256        string
	Confirm             bool
}

func (q TeamTemplateWithdrawRequest) Validate() error {
	if !q.BoardID.Valid() || !q.TemplateID.Valid() || q.Generation < 1 || q.Generation > MaxWireInteger || q.TeamID < 1 || q.TeamID > MaxWireInteger || !q.Confirm {
		return ErrInvalid
	}
	_, e := ParseRequestHash(q.LayoutSHA256)
	return e
}

// Current creator + current human source Edit + current chosen roster/grant,
// even on exact retry. No space-admin override, arbitrary deletion, restore,
// source sequence advance, or destination mutation. The source board write
// lock serializes the marker against every transfer's source shared lock.
func (r *Repository) WithdrawTeamTemplate(ctx context.Context, scope Scope, q TeamTemplateWithdrawRequest) error {
	if e := q.Validate(); e != nil {
		return e
	}
	if r.collaboration != nil {
		return ErrForbidden
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		b, v, e := r.versionScope(ctx, tx, scope, q.BoardID, q.Generation, true)
		if e != nil {
			return e
		}
		if e = lockTemplateTeam(ctx, tx, scope, q.TeamID); e != nil {
			return e
		}
		var creator int64
		var digest []byte
		e = tx.QueryRow(ctx, `SELECT creator_id,payload_sha256 FROM phara_board_team_templates WHERE source_board_id=$1::uuid AND team_id=$2 AND id=$3::uuid AND generation=$4`, string(b.ID), q.TeamID, string(q.TemplateID), q.Generation).Scan(&creator, &digest)
		if errors.Is(e, pgx.ErrNoRows) {
			return ErrForbidden
		}
		if e != nil {
			return e
		}
		if creator != v.AccountID {
			return ErrForbidden
		}
		if hex.EncodeToString(digest) != q.LayoutSHA256 {
			return ErrConflict
		}
		var actor int64
		var prior []byte
		e = tx.QueryRow(ctx, `SELECT actor_id,payload_sha256 FROM phara_board_team_template_withdrawals WHERE source_board_id=$1::uuid AND team_id=$2 AND template_id=$3::uuid`, string(b.ID), q.TeamID, string(q.TemplateID)).Scan(&actor, &prior)
		if e == nil {
			if actor != v.AccountID || hex.EncodeToString(prior) != q.LayoutSHA256 {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		_, e = tx.Exec(ctx, `INSERT INTO phara_board_team_template_withdrawals(source_board_id,team_id,template_id,actor_id,payload_sha256) VALUES($1::uuid,$2,$3::uuid,$4,$5)`, string(b.ID), q.TeamID, string(q.TemplateID), v.AccountID, digest)
		return e
	})
}
