package visualboard

import (
	"context"
	"encoding/hex"
	"errors"
	"github.com/jackc/pgx/v5"
	"time"
)

type TeamTemplateRequest struct {
	BoardID, FrameID, TemplateID    ID
	TeamID, Generation, Revision    int64
	Name                            string
	ShareNativeContent, IncludeText bool
	ExpectedLayoutSHA256            string // required by reviewed wire; empty only legacy draft repository tests
}

func (q TeamTemplateRequest) Validate() error {
	if !q.BoardID.Valid() || !q.FrameID.Valid() || !q.TemplateID.Valid() || q.TeamID < 1 || q.TeamID > MaxWireInteger || q.Generation < 1 || q.Generation > MaxWireInteger || q.Revision < 1 || q.Revision > MaxWireInteger || !validVersionName(q.Name) || !q.ShareNativeContent {
		return ErrInvalid
	}
	if q.ExpectedLayoutSHA256 != "" {
		if _, e := ParseRequestHash(q.ExpectedLayoutSHA256); e != nil {
			return e
		}
	}
	return nil
}

type TeamTemplateMeta struct {
	ID          ID     `json:"id"`
	Name        string `json:"name"`
	IncludeText bool   `json:"includeText"`
	Omitted     bool   `json:"omitted"`
}
type TeamTemplate struct {
	Meta         TeamTemplateMeta   `json:"meta"`
	Layout       TeamTemplateLayout `json:"layout"`
	LayoutSHA256 string             `json:"layoutSha256"`
}

// The source's existing workspace authorizer locks space/team policy,
// human/session and membership. Require the exact chosen team grant plus
// current roster membership, not merely editor/administrator on another team.
// Source role and board policy are checked by versionScope independently.
// The rows are locked in the same transaction before any template metadata.
func lockTemplateTeam(ctx context.Context, tx pgx.Tx, scope Scope, team int64) error {
	var granted int64
	e := tx.QueryRow(ctx, `SELECT t.id FROM phara_teams t JOIN phara_space_teams g ON g.team_id=t.id AND g.space_id=$1 JOIN phara_team_members m ON m.team_id=t.id AND m.account_id=$2 WHERE t.id=$3 AND g.role IN ('reader','editor') FOR SHARE OF t,g,m`, scope.SpaceID, scope.AccountID, team).Scan(&granted)
	if errors.Is(e, pgx.ErrNoRows) {
		return ErrForbidden
	}
	if e != nil {
		return e
	}
	if granted != team {
		return ErrForbidden
	}
	return nil
}

// Capture only. No cross-space destination mutation or role assumptions.
// Shared metadata/content is accessible only via the current source board,
// exact selected team membership and source View. The source IDs remain in
// private relational provenance, never in the captured native layout.
func (r *Repository) SaveTeamTemplate(ctx context.Context, scope Scope, q TeamTemplateRequest) (TeamTemplateMeta, error) {
	if q.Validate() != nil {
		return TeamTemplateMeta{}, ErrInvalid
	}
	if r.collaboration != nil {
		return TeamTemplateMeta{}, ErrForbidden
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var out TeamTemplateMeta
	e := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		b, v, e := r.versionScope(ctx, tx, scope, q.BoardID, q.Generation, true)
		if e != nil {
			return e
		}
		if e = lockTemplateTeam(ctx, tx, scope, q.TeamID); e != nil {
			return e
		}
		var frame string
		var generation, revision, creator int64
		var active bool
		var storedDigest []byte
		e = tx.QueryRow(ctx, `SELECT t.source_frame_id::text,t.generation,t.revision,t.creator_id,t.name,t.include_text,t.omitted,t.payload_sha256,`+activeTemplatePredicate+` FROM phara_board_team_templates t WHERE t.source_board_id=$1::uuid AND t.team_id=$2 AND t.id=$3::uuid`, string(b.ID), q.TeamID, string(q.TemplateID)).Scan(&frame, &generation, &revision, &creator, &out.Name, &out.IncludeText, &out.Omitted, &storedDigest, &active)
		if e == nil {
			if !active {
				return ErrForbidden
			}
			if q.ExpectedLayoutSHA256 != "" && hex.EncodeToString(storedDigest) != q.ExpectedLayoutSHA256 {
				return ErrConflict
			}
			if frame != string(q.FrameID) || generation != q.Generation || revision != q.Revision || creator != v.AccountID || out.Name != q.Name || out.IncludeText != q.IncludeText {
				return ErrConflict
			}
			out.ID = q.TemplateID
			return nil
		}
		if !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		if b.Revision != q.Revision {
			return ErrConflict
		}
		var count int
		if e = tx.QueryRow(ctx, `SELECT count(*) FROM phara_board_team_templates WHERE source_board_id=$1::uuid`, string(b.ID)).Scan(&count); e != nil {
			return e
		}
		if count >= MaxTeamTemplatesPerBoard {
			return ErrConflict
		}
		objects, e := readObjects(ctx, tx, b)
		if e != nil {
			return e
		}
		p, e := readPresentation(ctx, tx, b)
		if e != nil {
			return e
		}
		layout, e := captureTeamTemplate(b, objects, p, q.FrameID, q.IncludeText)
		if e != nil {
			return e
		}
		raw, digest, e := encodeTeamTemplate(layout, q.IncludeText)
		if e != nil {
			return e
		}
		if q.ExpectedLayoutSHA256 != "" && hex.EncodeToString(digest[:]) != q.ExpectedLayoutSHA256 {
			return ErrConflict
		}
		_, e = tx.Exec(ctx, `INSERT INTO phara_board_team_templates(source_board_id,team_id,id,source_frame_id,generation,revision,creator_id,name,include_text,omitted,payload,payload_sha256) VALUES($1::uuid,$2,$3::uuid,$4::uuid,$5,$6,$7,$8,$9,$10,$11,$12)`, string(b.ID), q.TeamID, string(q.TemplateID), string(q.FrameID), b.Generation, b.Revision, v.AccountID, q.Name, q.IncludeText, layout.Omitted, raw, digest[:])
		if e != nil {
			return e
		}
		out = TeamTemplateMeta{ID: q.TemplateID, Name: q.Name, IncludeText: q.IncludeText, Omitted: layout.Omitted}
		return nil
	})
	if e != nil {
		return TeamTemplateMeta{}, e
	}
	return out, nil
}

// Exact source generation only. Revoked source or team access cannot retrieve
// even the title or immutable captured payload. No team-wide source discovery.
func (r *Repository) ReadTeamTemplate(ctx context.Context, scope Scope, board ID, generation, team int64, id ID) (TeamTemplate, error) {
	if !board.Valid() || !id.Valid() || generation < 1 || generation > MaxWireInteger || team < 1 || team > MaxWireInteger {
		return TeamTemplate{}, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var out TeamTemplate
	e := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		b, _, e := r.versionScope(ctx, tx, scope, board, generation, false)
		if e != nil {
			return e
		}
		if e = lockTemplateTeam(ctx, tx, scope, team); e != nil {
			return e
		}
		var raw, digest []byte
		e = tx.QueryRow(ctx, `SELECT t.name,t.include_text,t.omitted,t.payload,t.payload_sha256 FROM phara_board_team_templates t WHERE t.source_board_id=$1::uuid AND t.team_id=$2 AND t.id=$3::uuid AND t.generation=$4 AND `+activeTemplatePredicate+``, string(b.ID), team, string(id), generation).Scan(&out.Meta.Name, &out.Meta.IncludeText, &out.Meta.Omitted, &raw, &digest)
		if errors.Is(e, pgx.ErrNoRows) {
			return ErrForbidden
		}
		if e != nil {
			return e
		}
		if !validVersionName(out.Meta.Name) {
			return ErrInvalid
		}
		out.Meta.ID = id
		out.LayoutSHA256 = hex.EncodeToString(digest)
		out.Layout, e = decodeTeamTemplate(raw, digest, out.Meta.IncludeText)
		if e != nil {
			return e
		}
		if out.Layout.Omitted != out.Meta.Omitted {
			return ErrInvalid
		}
		return nil
	})
	if e != nil {
		return TeamTemplate{}, e
	}
	return out, nil
}
