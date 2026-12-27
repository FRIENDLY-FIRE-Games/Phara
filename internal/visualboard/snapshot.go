package visualboard

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
)

const MaxSnapshotPage = 200
const MaxSnapshotBytes = 128 << 10
const MaxWireInteger int64 = 9007199254740991 // exact integer in browser JSON

// SnapshotRequest is first page (only Limit) or a pinned continuation. It is
// deliberately not a cross-user capability: every page reauthorizes the exact
// selected workspace/session. Future opaque cursors must bind this same scope.
type SnapshotRequest struct {
	Limit      int
	BoardID    ID
	Generation int64
	Revision   int64
	After      ID
}

func (r SnapshotRequest) Validate() error {
	if r.Limit < 1 || r.Limit > MaxSnapshotPage {
		return ErrInvalid
	}
	if r.BoardID == "" && r.Generation == 0 && r.Revision == 0 && r.After == "" {
		return nil
	}
	if !r.BoardID.Valid() || r.Generation <= 0 || r.Generation > MaxWireInteger || r.Revision < 0 || r.Revision > MaxWireInteger || !r.After.Valid() {
		return ErrInvalid
	}
	return nil
}

// SnapshotObject is the structural wire projection only. No private source
// ID, reference binding/slot, text, media, author or arbitrary attrs. A
// reference kind is just a generic placeholder until a later authorized route.
type SnapshotObject struct {
	ID       ID       `json:"id"`
	BoardID  ID       `json:"boardId"`
	ParentID ID       `json:"parentId,omitempty"`
	Kind     Kind     `json:"kind"`
	Revision int64    `json:"revision"`
	Geometry Geometry `json:"geometry"`
}
type SnapshotAccess struct {
	CanComment bool `json:"canComment"`
	CanEdit    bool `json:"canEdit"`
}
type SnapshotPage struct {
	Board     Board            `json:"board"`
	Access    SnapshotAccess   `json:"access"`
	Objects   []SnapshotObject `json:"objects"`
	NextAfter ID               `json:"nextAfter,omitempty"`
}

// Validate checks a single returned page before serialization. Whole graph
// validation remains mandatory on every structural write; parents can live
// on another page. Pages are UUID-ordered, pinned to one generation/revision.
func (p SnapshotPage) Validate(spaceID int64, req SnapshotRequest) error {
	if req.Validate() != nil || p.Board.Validate() != nil || p.Board.SpaceID != spaceID || spaceID > MaxWireInteger || p.Board.Generation > MaxWireInteger || p.Board.Revision > MaxWireInteger || p.Objects == nil || len(p.Objects) > req.Limit {
		return ErrInvalid
	}
	if req.BoardID != "" && (p.Board.ID != req.BoardID || p.Board.Generation != req.Generation || p.Board.Revision != req.Revision) {
		return ErrInvalid
	}
	previous := req.After
	for _, o := range p.Objects {
		if !o.ID.Valid() || o.ID <= previous || o.BoardID != p.Board.ID || (o.ParentID != "" && (!o.ParentID.Valid() || o.ParentID == o.ID)) || !o.Kind.valid() || o.Revision <= 0 || o.Revision > p.Board.Revision || !o.Geometry.valid() {
			return ErrInvalid
		}
		previous = o.ID
	}
	if p.NextAfter != "" && (len(p.Objects) != req.Limit || p.NextAfter != previous) {
		return ErrInvalid
	}
	return nil
}

// ReadSnapshot does not create a board or touch private reference tables. A
// short shared board lock serializes metadata+page with structural mutations
// while allowing other readers. Continuations for a changed revision fail
// rather than mix pages; the caller must restart from page one.
func (r *Repository) ReadSnapshot(ctx context.Context, scope Scope, req SnapshotRequest) (SnapshotPage, error) {
	if req.Validate() != nil {
		return SnapshotPage{}, ErrInvalid
	}
	var result SnapshotPage
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		v, policy, err := r.lockScope(ctx, tx, scope)
		if err != nil {
			return err
		}
		b, err := readBoard(ctx, tx, scope.SpaceID, false)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrForbidden
		}
		if err != nil {
			return err
		}
		permissions := Permissions(b, v, policy)
		if !r.boundBoardMatches(b) || permissions&View == 0 {
			return ErrForbidden
		}
		if req.BoardID != "" {
			if req.BoardID != b.ID {
				return ErrForbidden
			}
			if req.Generation != b.Generation || req.Revision != b.Revision {
				return ErrConflict
			}
			var exists bool
			err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM phara_board_objects WHERE board_id=$1::uuid AND id=$2::uuid AND deleted_at IS NULL)`, string(b.ID), string(req.After)).Scan(&exists)
			if err != nil {
				return err
			}
			if !exists {
				return ErrConflict
			}
		}
		page := SnapshotPage{Board: b, Access: SnapshotAccess{CanComment: permissions&Comment != 0, CanEdit: permissions&Edit != 0}, Objects: make([]SnapshotObject, 0, req.Limit)}
		rows, err := tx.Query(ctx, `SELECT id::text,COALESCE(parent_id::text,''),kind,revision,x,y,width,height,rotation FROM phara_board_objects WHERE board_id=$1::uuid AND deleted_at IS NULL AND ($2='' OR id>NULLIF($2,'')::uuid) ORDER BY id LIMIT $3`, string(b.ID), string(req.After), req.Limit+1)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			// Lookahead only determines whether a next page exists. No extra
			// object is serialized, even when the caller reaches the page cap.
			if len(page.Objects) == req.Limit {
				page.NextAfter = page.Objects[len(page.Objects)-1].ID
				break
			}
			var o SnapshotObject
			var id, parent, kind string
			o.BoardID = b.ID
			if err = rows.Scan(&id, &parent, &kind, &o.Revision, &o.Geometry.X, &o.Geometry.Y, &o.Geometry.Width, &o.Geometry.Height, &o.Geometry.Rotation); err != nil {
				return err
			}
			o.ID = ID(id)
			o.ParentID = ID(parent)
			o.Kind = Kind(kind)
			page.Objects = append(page.Objects, o)
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return err
		}
		if err = page.Validate(scope.SpaceID, req); err != nil {
			return err
		}
		result = page
		return nil
	})
	if err != nil {
		return SnapshotPage{}, err
	}
	return result, nil
}
