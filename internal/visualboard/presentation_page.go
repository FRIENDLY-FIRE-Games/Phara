package visualboard

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
)

const MaxPresentationPage = 32

type PresentationPageRequest struct {
	BoardID              ID
	Generation, Revision int64
	Kind                 string
	After                ID
	Limit                int
}

func (q PresentationPageRequest) Validate() error {
	if !q.BoardID.Valid() || q.Generation < 1 || q.Generation > MaxWireInteger || q.Revision < 0 || q.Revision > MaxWireInteger || (q.Kind != "labels" && q.Kind != "lines") || (q.After != "" && !q.After.Valid()) || q.Limit < 1 || q.Limit > MaxPresentationPage {
		return ErrInvalid
	}
	return nil
}

type PresentationPage struct {
	Board     Board           `json:"board"`
	Kind      string          `json:"kind"`
	Labels    []LabelStyle    `json:"labels"`
	Lines     []VersionedLine `json:"lines"`
	NextAfter ID              `json:"nextAfter,omitempty"`
}

func (p PresentationPage) Validate(space int64, q PresentationPageRequest) error {
	if q.Validate() != nil || p.Board.Validate() != nil || p.Board.SpaceID != space || p.Board.ID != q.BoardID || p.Board.Generation != q.Generation || p.Board.Revision != q.Revision || p.Kind != q.Kind || p.Labels == nil || p.Lines == nil || len(p.Labels)+len(p.Lines) > q.Limit || (q.Kind == "labels" && len(p.Lines) != 0) || (q.Kind == "lines" && len(p.Labels) != 0) {
		return ErrInvalid
	}
	previous := q.After
	for _, l := range p.Labels {
		if !l.ObjectID.Valid() || l.ObjectID <= previous || !validLabel(l.Label) || !l.Color.valid() {
			return ErrInvalid
		}
		previous = l.ObjectID
	}
	for _, l := range p.Lines {
		if !l.ID.Valid() || l.ID <= previous || l.Revision < 1 || l.Revision > p.Board.Revision || !l.Color.valid() || !validEndpointShape(l.From) || !validEndpointShape(l.To) || (l.From.Anchor != nil && l.To.Anchor != nil && l.From.Anchor.ObjectID == l.To.Anchor.ObjectID) || (l.From.Point != nil && l.To.Point != nil && *l.From.Point == *l.To.Point) {
			return ErrInvalid
		}
		previous = l.ID
	}
	if p.NextAfter != "" && (len(p.Labels)+len(p.Lines) != q.Limit || p.NextAfter != previous) {
		return ErrInvalid
	}
	return nil
}

// ReadPresentationPage is independent from structural snapshots. Each small
// page reauthorizes the current human, scope and exact board revision before
// reading. No reference or attachment fields are selected. SQL checks native
// live anchors; client validates them against its complete pinned geometry.
func (r *Repository) ReadPresentationPage(ctx context.Context, scope Scope, q PresentationPageRequest) (PresentationPage, error) {
	if q.Validate() != nil {
		return PresentationPage{}, ErrInvalid
	}
	var out PresentationPage
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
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
		if !v.Human || !r.boundBoardMatches(b) || b.ID != q.BoardID || Permissions(b, v, p)&View == 0 {
			return ErrForbidden
		}
		if b.Generation != q.Generation || b.Revision != q.Revision {
			return ErrConflict
		}
		out = PresentationPage{Board: b, Kind: q.Kind, Labels: []LabelStyle{}, Lines: []VersionedLine{}}
		if q.After != "" {
			var exists bool
			sql := `SELECT EXISTS(SELECT 1 FROM phara_board_labels WHERE board_id=$1::uuid AND object_id=$2::uuid)`
			if q.Kind == "lines" {
				sql = `SELECT EXISTS(SELECT 1 FROM phara_board_lines WHERE board_id=$1::uuid AND id=$2::uuid AND deleted_at IS NULL)`
			}
			if e = tx.QueryRow(ctx, sql, string(b.ID), string(q.After)).Scan(&exists); e != nil {
				return e
			}
			if !exists {
				return ErrConflict
			}
		}
		if q.Kind == "labels" {
			rows, e := tx.Query(ctx, `SELECT l.object_id::text,l.label,l.color, COALESCE(o.kind,'') FROM phara_board_labels l LEFT JOIN phara_board_objects o ON o.board_id=l.board_id AND o.id=l.object_id AND o.deleted_at IS NULL WHERE l.board_id=$1::uuid AND ($2='' OR l.object_id>NULLIF($2,'')::uuid) ORDER BY l.object_id LIMIT $3`, string(b.ID), string(q.After), q.Limit+1)
			if e != nil {
				return e
			}
			defer rows.Close()
			for rows.Next() {
				if len(out.Labels) == q.Limit {
					out.NextAfter = out.Labels[len(out.Labels)-1].ObjectID
					break
				}
				var l LabelStyle
				var id, color, kind string
				if e = rows.Scan(&id, &l.Label, &color, &kind); e != nil {
					return e
				}
				if !presentationKind(Kind(kind)) {
					return ErrInvalid
				}
				l.ObjectID = ID(id)
				l.Color = Color(color)
				out.Labels = append(out.Labels, l)
			}
			if e = rows.Err(); e != nil {
				return e
			}
		} else {
			rows, e := tx.Query(ctx, `SELECT l.id::text,l.revision,l.color,l.arrow,COALESCE(l.from_object::text,''),COALESCE(l.from_side,''),l.from_x,l.from_y,COALESCE(l.to_object::text,''),COALESCE(l.to_side,''),l.to_x,l.to_y,COALESCE(a.kind,''),COALESCE(z.kind,'') FROM phara_board_lines l LEFT JOIN phara_board_objects a ON a.board_id=l.board_id AND a.id=l.from_object AND a.deleted_at IS NULL LEFT JOIN phara_board_objects z ON z.board_id=l.board_id AND z.id=l.to_object AND z.deleted_at IS NULL WHERE l.board_id=$1::uuid AND l.deleted_at IS NULL AND ($2='' OR l.id>NULLIF($2,'')::uuid) ORDER BY l.id LIMIT $3`, string(b.ID), string(q.After), q.Limit+1)
			if e != nil {
				return e
			}
			defer rows.Close()
			for rows.Next() {
				if len(out.Lines) == q.Limit {
					out.NextAfter = out.Lines[len(out.Lines)-1].ID
					break
				}
				var l VersionedLine
				var id, color, a, z, as, zs, ak, zk string
				var ax, ay, zx, zy *float64
				if e = rows.Scan(&id, &l.Revision, &color, &l.Arrow, &a, &as, &ax, &ay, &z, &zs, &zx, &zy, &ak, &zk); e != nil {
					return e
				}
				if (a != "" && !presentationKind(Kind(ak))) || (z != "" && !presentationKind(Kind(zk))) {
					return ErrInvalid
				}
				l.ID = ID(id)
				l.Color = Color(color)
				l.From, e = endpointFromColumns(a, as, ax, ay)
				if e != nil {
					return e
				}
				l.To, e = endpointFromColumns(z, zs, zx, zy)
				if e != nil {
					return e
				}
				out.Lines = append(out.Lines, l)
			}
			if e = rows.Err(); e != nil {
				return e
			}
		}
		return out.Validate(scope.SpaceID, q)
	})
	if err != nil {
		return PresentationPage{}, err
	}
	return out, nil
}
