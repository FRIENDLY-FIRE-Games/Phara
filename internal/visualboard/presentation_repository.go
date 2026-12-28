package visualboard

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"sort"

	"github.com/jackc/pgx/v5"
)

// Draft-only, separate persistence contract. Uses the same board/object/receipt
// transaction and sequence as structural mutations. No HTTP or migration wiring.
type PresentationEntity string

const (
	LabelEntity  PresentationEntity = "label"
	LineEntity   PresentationEntity = "line"
	ObjectEntity PresentationEntity = "object" // delete only in this contract
)

type PresentationChange struct {
	Entity   PresentationEntity
	Action   ResultAction
	ID       ID
	Expected int64
	Label    *LabelStyle
	Line     *Line
}
type PresentationRequest struct {
	Operation OperationIdentity
	Changes   []PresentationChange
}
type VersionedLine struct {
	Line
	Revision int64 `json:"revision"`
}
type PresentationSnapshot struct {
	Board  Board
	Labels []LabelStyle
	Lines  []VersionedLine
}

func (req PresentationRequest) Validate() error {
	op := req.Operation
	if op.Protocol != SchemaVersion || !op.BoardID.Valid() || !op.ClientID.Valid() || !op.OpID.Valid() || op.Generation <= 0 || op.Generation > MaxWireInteger || op.BaseSeq < 0 || op.BaseSeq > MaxWireInteger || len(req.Changes) == 0 || len(req.Changes) > MaxOperationTargets {
		return ErrInvalid
	}
	seen := map[ID]bool{}
	for _, c := range req.Changes {
		if !c.ID.Valid() || seen[c.ID] || c.Expected < 0 || c.Expected >= MaxWireInteger {
			return ErrInvalid
		}
		seen[c.ID] = true
		switch c.Entity {
		case LabelEntity:
			if c.Action != Updated || c.Expected == 0 || c.Label == nil || c.Line != nil || c.Label.ObjectID != c.ID || !validLabel(c.Label.Label) || !c.Label.Color.valid() {
				return ErrInvalid
			}
		case LineEntity:
			if c.Label != nil || !(c.Action == Created && c.Expected == 0 || c.Action == Updated && c.Expected > 0 || c.Action == Deleted && c.Expected > 0) {
				return ErrInvalid
			}
			if c.Action == Deleted {
				if c.Line != nil {
					return ErrInvalid
				}
			} else if c.Line == nil || c.Line.ID != c.ID || !c.Line.Color.valid() || !validEndpointShape(c.Line.From) || !validEndpointShape(c.Line.To) {
				return ErrInvalid
			}
		case ObjectEntity:
			if c.Action != Deleted || c.Expected == 0 || c.Label != nil || c.Line != nil {
				return ErrInvalid
			}
		default:
			return ErrInvalid
		}
	}
	return nil
}
func validEndpointShape(e Endpoint) bool {
	if (e.Point == nil) == (e.Anchor == nil) {
		return false
	}
	if e.Point != nil {
		return bounded(e.Point.X, -MaxCoordinate, MaxCoordinate) && bounded(e.Point.Y, -MaxCoordinate, MaxCoordinate)
	}
	a := e.Anchor
	return a.ObjectID.Valid() && (a.Side == Top || a.Side == Right || a.Side == Bottom || a.Side == Left)
}
func presentationDigest(req PresentationRequest) (RequestHash, error) {
	if e := req.Validate(); e != nil {
		return RequestHash{}, e
	}
	raw, e := json.Marshal(req)
	if e != nil {
		return RequestHash{}, ErrInvalid
	}
	return RequestHash(sha256.Sum256(append([]byte("board-presentation-v1\x00"), raw...))), nil
}
func endpointFromColumns(object, side string, x, y *float64) (Endpoint, error) {
	if object != "" {
		if x != nil || y != nil {
			return Endpoint{}, ErrInvalid
		}
		e := Endpoint{Anchor: &Anchor{ID(object), Side(side)}}
		if !validEndpointShape(e) {
			return Endpoint{}, ErrInvalid
		}
		return e, nil
	}
	if side != "" || x == nil || y == nil {
		return Endpoint{}, ErrInvalid
	}
	e := Endpoint{Point: &Point{*x, *y}}
	if !validEndpointShape(e) {
		return Endpoint{}, ErrInvalid
	}
	return e, nil
}
func endpointColumns(e Endpoint) (any, any, any, any) {
	if e.Anchor != nil {
		return string(e.Anchor.ObjectID), string(e.Anchor.Side), nil, nil
	}
	return nil, nil, e.Point.X, e.Point.Y
}
func readPresentation(ctx context.Context, tx pgx.Tx, b Board) (PresentationSnapshot, error) {
	p := PresentationSnapshot{Board: b, Labels: []LabelStyle{}, Lines: []VersionedLine{}}
	rows, e := tx.Query(ctx, `SELECT object_id::text,label,color FROM phara_board_labels WHERE board_id=$1::uuid ORDER BY object_id LIMIT $2`, string(b.ID), MaxObjects+1)
	if e != nil {
		return PresentationSnapshot{}, e
	}
	for rows.Next() {
		var l LabelStyle
		var object, color string
		if e = rows.Scan(&object, &l.Label, &color); e != nil {
			rows.Close()
			return PresentationSnapshot{}, e
		}
		l.ObjectID = ID(object)
		l.Color = Color(color)
		p.Labels = append(p.Labels, l)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return PresentationSnapshot{}, e
	}
	rows, e = tx.Query(ctx, `SELECT id::text,revision,color,arrow,COALESCE(from_object::text,''),COALESCE(from_side,''),from_x,from_y,COALESCE(to_object::text,''),COALESCE(to_side,''),to_x,to_y FROM phara_board_lines WHERE board_id=$1::uuid AND deleted_at IS NULL ORDER BY id LIMIT $2`, string(b.ID), MaxObjects+1)
	if e != nil {
		return PresentationSnapshot{}, e
	}
	defer rows.Close()
	for rows.Next() {
		var l VersionedLine
		var a, b, as, bs, lineID, color string
		var ax, ay, bx, by *float64
		if e = rows.Scan(&lineID, &l.Revision, &color, &l.Arrow, &a, &as, &ax, &ay, &b, &bs, &bx, &by); e != nil {
			return PresentationSnapshot{}, e
		}
		l.ID = ID(lineID)
		l.Color = Color(color)
		l.From, e = endpointFromColumns(a, as, ax, ay)
		if e != nil {
			return PresentationSnapshot{}, e
		}
		l.To, e = endpointFromColumns(b, bs, bx, by)
		if e != nil {
			return PresentationSnapshot{}, e
		}
		p.Lines = append(p.Lines, l)
	}
	if e = rows.Err(); e != nil {
		return PresentationSnapshot{}, e
	}
	if len(p.Labels) > MaxObjects || len(p.Lines) > MaxObjects {
		return PresentationSnapshot{}, ErrInvalid
	}
	return p, nil
}
func validateStoredPresentation(b Board, objects map[ID]Object, p PresentationSnapshot) error {
	live := make([]Object, 0, len(objects))
	for _, o := range objects {
		live = append(live, o)
	}
	presentation := Presentation{Labels: p.Labels, Lines: make([]Line, 0, len(p.Lines))}
	for _, l := range p.Lines {
		if l.Revision <= 0 || l.Revision > MaxWireInteger {
			return ErrInvalid
		}
		presentation.Lines = append(presentation.Lines, l.Line)
	}
	return ValidatePresentation(b, live, presentation)
}

// Internal bounded repository read, pinned to exact current structural snapshot.
// A future HTTP projection must page and byte-limit these results independently.
func (r *Repository) ReadPresentation(ctx context.Context, scope Scope, boardID ID, generation, revision int64) (PresentationSnapshot, error) {
	if !boardID.Valid() || generation <= 0 || generation > MaxWireInteger || revision < 0 || revision > MaxWireInteger {
		return PresentationSnapshot{}, ErrInvalid
	}
	var out PresentationSnapshot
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
		if !r.boundBoardMatches(b) || b.ID != boardID || Permissions(b, v, p)&View == 0 {
			return ErrForbidden
		}
		if b.Generation != generation || b.Revision != revision {
			return ErrConflict
		}
		objects, e := readObjects(ctx, tx, b)
		if e != nil {
			return e
		}
		out, e = readPresentation(ctx, tx, b)
		if e != nil {
			return e
		}
		return validateStoredPresentation(b, objects, out)
	})
	if e != nil {
		return PresentationSnapshot{}, e
	}
	return out, nil
}
func reservedEntity(ctx context.Context, tx pgx.Tx, b Board, id ID) (bool, error) {
	var exists bool
	e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM phara_board_objects WHERE board_id=$1::uuid AND id=$2::uuid UNION ALL SELECT 1 FROM phara_board_lines WHERE board_id=$1::uuid AND id=$2::uuid)`, string(b.ID), string(id)).Scan(&exists)
	return exists, e
}

// Prospective mutation. Deleting an object requires all live descendants and
// anchored lines explicitly deleted in the same or earlier receipts; no silent
// cascade can hide concurrent connector edits from expected-version checks.
func planPresentation(b Board, objects map[ID]Object, old PresentationSnapshot, req PresentationRequest) (PresentationSnapshot, error) {
	labels := map[ID]LabelStyle{}
	lines := map[ID]VersionedLine{}
	versions := map[ID]int64{}
	for id, o := range objects {
		versions[id] = o.Revision
	}
	for _, l := range old.Labels {
		labels[l.ObjectID] = l
	}
	for _, l := range old.Lines {
		lines[l.ID] = l
		versions[l.ID] = l.Revision
	}
	targets := make([]TargetVersion, 0, len(req.Changes))
	for _, c := range req.Changes {
		targets = append(targets, TargetVersion{ID: c.ID, Expected: c.Expected})
	}
	if e := ValidateOperation(b, req.Operation, targets, versions); e != nil {
		return PresentationSnapshot{}, e
	}
	for _, c := range req.Changes {
		switch c.Entity {
		case LabelEntity:
			o, ok := objects[c.ID]
			if !ok || !presentationKind(o.Kind) {
				return PresentationSnapshot{}, ErrConflict
			}
			o.Revision++
			objects[c.ID] = o
			labels[c.ID] = *c.Label
		case LineEntity:
			_, exists := lines[c.ID]
			if (c.Action == Created) == exists {
				return PresentationSnapshot{}, ErrConflict
			}
			if c.Action == Deleted {
				delete(lines, c.ID)
			} else {
				lines[c.ID] = VersionedLine{Line: *c.Line, Revision: c.Expected + 1}
			}
		case ObjectEntity:
			o, ok := objects[c.ID]
			if !ok || !transformable(o) {
				return PresentationSnapshot{}, ErrConflict
			}
			delete(objects, c.ID)
			delete(labels, c.ID)
		}
	}
	out := PresentationSnapshot{Board: b, Labels: []LabelStyle{}, Lines: []VersionedLine{}}
	for _, l := range labels {
		out.Labels = append(out.Labels, l)
	}
	for _, l := range lines {
		out.Lines = append(out.Lines, l)
	}
	sort.Slice(out.Labels, func(i, j int) bool { return out.Labels[i].ObjectID < out.Labels[j].ObjectID })
	sort.Slice(out.Lines, func(i, j int) bool { return out.Lines[i].ID < out.Lines[j].ID })
	if e := validateStoredPresentation(b, objects, out); e != nil {
		return PresentationSnapshot{}, e
	}
	return out, nil
}
func (r *Repository) ApplyPresentation(ctx context.Context, scope Scope, req PresentationRequest) (StructuralAck, error) {
	if r.collaboration != nil {
		return StructuralAck{}, ErrForbidden
	}
	digest, e := presentationDigest(req)
	if e != nil {
		return StructuralAck{}, e
	}
	op := req.Operation
	var ack StructuralAck
	e = pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		if e := r.lockStructuralAuthority(ctx, tx); e != nil {
			return e
		}
		v, p, e := r.lockScope(ctx, tx, scope)
		if e != nil {
			return e
		}
		b, e := readBoard(ctx, tx, scope.SpaceID, true)
		if errors.Is(e, pgx.ErrNoRows) {
			return ErrForbidden
		}
		if e != nil {
			return e
		}
		if b.ID != op.BoardID || Permissions(b, v, p)&Edit == 0 {
			return ErrForbidden
		}
		if b.Generation != op.Generation || b.Generation > MaxWireInteger || b.Revision > MaxWireInteger || op.BaseSeq > b.Revision {
			return ErrConflict
		}
		stored, found, e := readReceipt(ctx, tx, OperationKey{AccountID: v.AccountID, BoardID: b.ID, Generation: b.Generation, OpID: op.OpID})
		if e != nil {
			return e
		}
		if found {
			ack, e = ReplayStructuralReceipt(b, v, p, op, digest, stored)
			return e
		}
		if b.Revision >= MaxWireInteger {
			return ErrConflict
		}
		objects, e := readObjects(ctx, tx, b)
		if e != nil {
			return e
		}
		old, e := readPresentation(ctx, tx, b)
		if e != nil {
			return e
		}
		if e = validateStoredPresentation(b, objects, old); e != nil {
			return e
		}
		if _, e = planPresentation(b, objects, old, req); e != nil {
			return e
		}
		for _, c := range req.Changes {
			if c.Action == Created {
				exists, e := reservedEntity(ctx, tx, b, c.ID)
				if e != nil {
					return e
				}
				if exists {
					return ErrConflict
				}
			}
		}
		ack, e = writePresentationDecision(ctx, tx, b, v, req, digest)
		return e
	})
	if e != nil {
		return StructuralAck{}, e
	}
	return ack, nil
}

// Shared canonical presentation persistence, called only after the caller has
// locked the scope/board and validated the complete prospective presentation.
func writePresentationDecision(ctx context.Context, tx pgx.Tx, b Board, v Viewer, req PresentationRequest, digest RequestHash) (StructuralAck, error) {
	op := req.Operation
	var e error
	seq := b.Revision + 1
	if _, e = tx.Exec(ctx, `INSERT INTO phara_board_operations(board_id,seq,generation,actor_id,client_id,op_id,request_sha256) VALUES($1::uuid,$2,$3,$4,$5::uuid,$6::uuid,$7)`, string(b.ID), seq, b.Generation, v.AccountID, string(op.ClientID), string(op.OpID), digest[:]); e != nil {
		return StructuralAck{}, e
	}
	// Update/delete line endpoints first, before deleting any anchored object.
	for _, c := range req.Changes {
		if c.Entity == LineEntity {
			if e = writePresentationLine(ctx, tx, b, c); e != nil {
				return StructuralAck{}, e
			}
		}
	}
	for _, c := range req.Changes {
		switch c.Entity {
		case LabelEntity:
			command, e := tx.Exec(ctx, `UPDATE phara_board_objects SET revision=$3 WHERE board_id=$1::uuid AND id=$2::uuid AND revision=$4 AND deleted_at IS NULL`, string(b.ID), string(c.ID), c.Expected+1, c.Expected)
			if e != nil {
				return StructuralAck{}, e
			}
			if command.RowsAffected() != 1 {
				return StructuralAck{}, ErrConflict
			}
			if _, e = tx.Exec(ctx, `INSERT INTO phara_board_labels(board_id,object_id,label,color) VALUES($1::uuid,$2::uuid,$3,$4) ON CONFLICT(board_id,object_id) DO UPDATE SET label=EXCLUDED.label,color=EXCLUDED.color`, string(b.ID), string(c.ID), c.Label.Label, string(c.Label.Color)); e != nil {
				return StructuralAck{}, e
			}
		case ObjectEntity:
			if _, e = tx.Exec(ctx, `DELETE FROM phara_board_labels WHERE board_id=$1::uuid AND object_id=$2::uuid`, string(b.ID), string(c.ID)); e != nil {
				return StructuralAck{}, e
			}
			command, e := tx.Exec(ctx, `UPDATE phara_board_objects SET deleted_at=now(),revision=$3 WHERE board_id=$1::uuid AND id=$2::uuid AND revision=$4 AND deleted_at IS NULL`, string(b.ID), string(c.ID), c.Expected+1, c.Expected)
			if e != nil {
				return StructuralAck{}, e
			}
			if command.RowsAffected() != 1 {
				return StructuralAck{}, ErrConflict
			}
		}
	}
	results := make([]TargetResult, 0, len(req.Changes))
	for i, c := range req.Changes {
		if _, e = tx.Exec(ctx, `INSERT INTO phara_board_operation_targets(board_id,seq,position,object_id,object_revision,action) VALUES($1::uuid,$2,$3,$4::uuid,$5,$6)`, string(b.ID), seq, i+1, string(c.ID), c.Expected+1, string(c.Action)); e != nil {
			return StructuralAck{}, e
		}
		results = append(results, TargetResult{ID: c.ID, Revision: c.Expected + 1, Action: c.Action})
	}
	ack := StructuralAck{OpID: op.OpID, Generation: op.Generation, Seq: seq, Targets: results}
	return ack, nil
}
func writePresentationLine(ctx context.Context, tx pgx.Tx, b Board, c PresentationChange) error {
	if c.Action == Deleted {
		command, e := tx.Exec(ctx, `UPDATE phara_board_lines SET deleted_at=now(),revision=$3 WHERE board_id=$1::uuid AND id=$2::uuid AND revision=$4 AND deleted_at IS NULL`, string(b.ID), string(c.ID), c.Expected+1, c.Expected)
		if e != nil {
			return e
		}
		if command.RowsAffected() != 1 {
			return ErrConflict
		}
		return nil
	}
	l := c.Line
	fo, fs, fx, fy := endpointColumns(l.From)
	to, ts, txv, ty := endpointColumns(l.To)
	args := []any{string(b.ID), string(c.ID), c.Expected + 1, string(l.Color), l.Arrow, fo, fs, fx, fy, to, ts, txv, ty}
	if c.Action == Created {
		_, e := tx.Exec(ctx, `INSERT INTO phara_board_lines(board_id,id,revision,color,arrow,from_object,from_side,from_x,from_y,to_object,to_side,to_x,to_y) VALUES($1::uuid,$2::uuid,$3,$4,$5,$6::uuid,$7,$8,$9,$10::uuid,$11,$12,$13)`, args...)
		return e
	}
	args = append(args, c.Expected)
	command, e := tx.Exec(ctx, `UPDATE phara_board_lines SET revision=$3,color=$4,arrow=$5,from_object=$6::uuid,from_side=$7,from_x=$8,from_y=$9,to_object=$10::uuid,to_side=$11,to_x=$12,to_y=$13 WHERE board_id=$1::uuid AND id=$2::uuid AND revision=$14 AND deleted_at IS NULL`, args...)
	if e != nil {
		return e
	}
	if command.RowsAffected() != 1 {
		return ErrConflict
	}
	return nil
}
