package visualboard

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type PolicyState struct {
	SpaceID                   int64 `json:"spaceId"`
	Revision                  int64 `json:"revision"`
	Enabled                   bool  `json:"enabled"`
	AllowView                 bool  `json:"allowView"`
	AllowComment              bool  `json:"allowComment"`
	AllowEdit                 bool  `json:"allowEdit"`
	AllowCrossSpaceReferences bool  `json:"allowCrossSpaceReferences"`
}
type PolicyChange struct {
	ExpectedRevision int64 `json:"expectedRevision"`
	Enabled          bool  `json:"enabled"`
	AllowView        bool  `json:"allowView"`
	AllowComment     bool  `json:"allowComment"`
	AllowEdit        bool  `json:"allowEdit"`
	Confirm          bool  `json:"confirm"`
}

func (q PolicyChange) Validate() error {
	if !q.Confirm || q.ExpectedRevision < 0 || q.ExpectedRevision >= MaxWireInteger || q.Enabled != q.AllowView || !q.Enabled && (q.AllowComment || q.AllowEdit) {
		return ErrInvalid
	}
	return nil
}

type PolicyAudit func(context.Context, pgx.Tx, Scope, PolicyState, PolicyState) error

func (r *Repository) policyManager(ctx context.Context, tx pgx.Tx, scope Scope) (Viewer, error) {
	if scope.AccountID < 1 || scope.SpaceID < 1 {
		return Viewer{}, ErrForbidden
	}
	v, e := r.authorize(ctx, tx, scope)
	if e != nil {
		return Viewer{}, e
	}
	// No manager-only content bypass, no service actor. Existing verified
	// workspace manager authority intersects actual membership, independent
	// of current Board policy (a disabled policy may be configured).
	if v.AccountID != scope.AccountID || v.SpaceID != scope.SpaceID || !v.Active || !v.Human || !v.CanManageSpace || v.Role != Reader && v.Role != Editor {
		return Viewer{}, ErrForbidden
	}
	return v, nil
}
func readPolicyState(ctx context.Context, tx pgx.Tx, space int64, exclusive bool) (PolicyState, error) {
	p := PolicyState{SpaceID: space}
	lock := " FOR SHARE"
	if exclusive {
		lock = " FOR UPDATE"
	}
	e := tx.QueryRow(ctx, `SELECT revision,enabled,allow_view,allow_comment,allow_edit,allow_cross_space_references FROM phara_board_policy WHERE space_id=$1`+lock, space).Scan(&p.Revision, &p.Enabled, &p.AllowView, &p.AllowComment, &p.AllowEdit, &p.AllowCrossSpaceReferences)
	if errors.Is(e, pgx.ErrNoRows) {
		return PolicyState{SpaceID: space}, nil
	}
	if e != nil {
		return PolicyState{}, e
	}
	if p.Revision < 1 || p.Revision > MaxWireInteger || !p.AllowView && (p.AllowComment || p.AllowEdit) {
		return PolicyState{}, ErrInvalid
	}
	return p, nil
}
func (r *Repository) ReadBoardPolicy(ctx context.Context, scope Scope) (PolicyState, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var out PolicyState
	e := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		if _, e := r.policyManager(ctx, tx, scope); e != nil {
			return e
		}
		p, e := readPolicyState(ctx, tx, scope.SpaceID, false)
		out = p
		return e
	})
	if e != nil {
		return PolicyState{}, e
	}
	return out, nil
}

// Exact current manager and workspace lock BEFORE policy checks, serializing
// absent-row initialization, role changes and all content operations (which
// hold workspace + policy share locks). No reset/delete or live bound writer.
// First enable provisions exactly one empty board in this transaction.
func (r *Repository) ChangeBoardPolicy(ctx context.Context, scope Scope, q PolicyChange, audit PolicyAudit) (PolicyState, error) {
	if q.Validate() != nil || audit == nil {
		return PolicyState{}, ErrInvalid
	}
	if r.collaboration != nil {
		return PolicyState{}, ErrForbidden
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var out PolicyState
	e := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		var space int64
		e := tx.QueryRow(ctx, `SELECT id FROM phara_spaces WHERE id=$1 FOR UPDATE`, scope.SpaceID).Scan(&space)
		if errors.Is(e, pgx.ErrNoRows) {
			return ErrForbidden
		}
		if e != nil {
			return e
		}
		if _, e = r.policyManager(ctx, tx, scope); e != nil {
			return e
		}
		before, e := readPolicyState(ctx, tx, scope.SpaceID, true)
		if e != nil {
			return e
		}
		if before.Revision != q.ExpectedRevision {
			return ErrConflict
		}
		after := before
		after.Enabled = q.Enabled
		after.AllowView = q.AllowView
		after.AllowComment = q.AllowComment
		after.AllowEdit = q.AllowEdit
		if before == after {
			out = before
			return nil
		}
		after.Revision++
		if before.Revision == 0 {
			_, e = tx.Exec(ctx, `INSERT INTO phara_board_policy(space_id,revision,enabled,allow_view,allow_comment,allow_edit,allow_cross_space_references) VALUES($1,$2,$3,$4,$5,$6,$7)`, space, after.Revision, after.Enabled, after.AllowView, after.AllowComment, after.AllowEdit, after.AllowCrossSpaceReferences)
		} else {
			var tag pgconn.CommandTag
			tag, e = tx.Exec(ctx, `UPDATE phara_board_policy SET revision=$2,enabled=$3,allow_view=$4,allow_comment=$5,allow_edit=$6 WHERE space_id=$1 AND revision=$7`, space, after.Revision, after.Enabled, after.AllowView, after.AllowComment, after.AllowEdit, before.Revision)
			if e == nil && tag.RowsAffected() != 1 {
				return ErrConflict
			}
		}
		if e != nil {
			return e
		}
		if after.Enabled {
			if _, e = readBoard(ctx, tx, space, true); errors.Is(e, pgx.ErrNoRows) {
				id, e := randomID()
				if e != nil {
					return e
				}
				if _, e = tx.Exec(ctx, `INSERT INTO phara_visual_boards(id,space_id) VALUES($1::uuid,$2)`, string(id), space); e != nil {
					return e
				}
			} else if e != nil {
				return e
			}
		}
		_, e = tx.Exec(ctx, `INSERT INTO phara_board_policy_history(space_id,revision,actor_id,previous_revision,previous_enabled,previous_view,previous_comment,previous_edit,enabled,allow_view,allow_comment,allow_edit,allow_cross_space_references) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`, space, after.Revision, scope.AccountID, before.Revision, before.Enabled, before.AllowView, before.AllowComment, before.AllowEdit, after.Enabled, after.AllowView, after.AllowComment, after.AllowEdit, after.AllowCrossSpaceReferences)
		if e != nil {
			return e
		}
		if e = audit(ctx, tx, scope, before, after); e != nil {
			return e
		}
		out = after
		return nil
	})
	if e != nil {
		return PolicyState{}, e
	}
	return out, nil
}
