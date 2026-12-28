package visualboard

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type TeamTemplateTransfer struct {
	SourceBoardID, TemplateID                ID
	SourceGeneration, SourceRevision, TeamID int64
	LayoutSHA256                             string            // exact digest returned by current authorized read
	Operation                                OperationIdentity // destination only
	X, Y                                     float64
	FreshIDs                                 []ID // one per local object followed by one per line
	ShareIntoDestination                     bool
}

func (q TeamTemplateTransfer) Validate() error {
	op := q.Operation
	if !q.SourceBoardID.Valid() || !q.TemplateID.Valid() || q.SourceBoardID == op.BoardID || q.SourceGeneration < 1 || q.SourceGeneration > MaxWireInteger || q.SourceRevision < 1 || q.SourceRevision > MaxWireInteger || q.TeamID < 1 || q.TeamID > MaxWireInteger || !q.ShareIntoDestination || op.Protocol != SchemaVersion || !op.BoardID.Valid() || !op.ClientID.Valid() || !op.OpID.Valid() || op.Generation < 1 || op.Generation > MaxWireInteger || op.BaseSeq < 0 || op.BaseSeq > MaxWireInteger || len(q.FreshIDs) < 1 || len(q.FreshIDs) > MaxOperationTargets || !bounded(q.X, -MaxCoordinate, MaxCoordinate) || !bounded(q.Y, -MaxCoordinate, MaxCoordinate) {
		return ErrInvalid
	}
	if _, e := ParseRequestHash(q.LayoutSHA256); e != nil {
		return e
	}
	seen := map[ID]bool{q.SourceBoardID: true, q.TemplateID: true, op.BoardID: true, op.OpID: true, op.ClientID: true}
	for _, id := range q.FreshIDs {
		if !id.Valid() || seen[id] {
			return ErrInvalid
		}
		seen[id] = true
	}
	return nil
}
func planTemplateTransfer(q TeamTemplateTransfer, layout TeamTemplateLayout, includeText bool) (StructuralRequest, *nativeTemplatePlan, error) {
	if q.Validate() != nil || layout.Validate(includeText) != nil || len(q.FreshIDs) != len(layout.Objects)+len(layout.Lines) {
		return StructuralRequest{}, nil, ErrInvalid
	}
	req := StructuralRequest{Operation: q.Operation, Changes: []StructuralChange{}}
	p := &nativeTemplatePlan{presentation: Presentation{Labels: []LabelStyle{}, Lines: []Line{}}}
	for _, o := range layout.Objects {
		g := o.Geometry
		var parent ID
		if o.Parent == 0 {
			g.X = q.X
			g.Y = q.Y
		} else {
			parent = q.FreshIDs[o.Parent-1]
		}
		req.Changes = append(req.Changes, StructuralChange{Action: Created, ID: q.FreshIDs[o.Slot-1], Kind: o.Kind, ParentID: parent, Geometry: g})
	}
	for _, l := range layout.Labels {
		p.presentation.Labels = append(p.presentation.Labels, LabelStyle{ObjectID: q.FreshIDs[l.Slot-1], Label: l.Label, Color: l.Color})
	}
	for i, l := range layout.Lines {
		p.presentation.Lines = append(p.presentation.Lines, Line{ID: q.FreshIDs[len(layout.Objects)+i], From: Endpoint{Anchor: &Anchor{ObjectID: q.FreshIDs[l.From-1], Side: l.FromSide}}, To: Endpoint{Anchor: &Anchor{ObjectID: q.FreshIDs[l.To-1], Side: l.ToSide}}, Color: l.Color, Arrow: l.Arrow})
	}
	return req, p, req.Validate()
}
func teamTransferDigest(source, destination Scope, q TeamTemplateTransfer) (RequestHash, error) {
	raw, e := json.Marshal(struct {
		Source, Destination Scope
		Request             TeamTemplateTransfer
	}{source, destination, q})
	if e != nil {
		return RequestHash{}, ErrInvalid
	}
	return RequestHash(sha256.Sum256(append([]byte("team-template-transfer-v1\x00"), raw...))), nil
}

// Lock the actual common parent rows in ascending order before using the
// existing single-space authorization checks. Their later space/team locks
// are repeats, not a second space lock acquired after account/session locks.
// These are SHARED locks: no mutation to teams, spaces or identities.
func lockTransferParents(ctx context.Context, tx pgx.Tx, first, second int64) error {
	for _, space := range []int64{first, second} {
		var id int64
		e := tx.QueryRow(ctx, `SELECT id FROM phara_spaces WHERE id=$1 FOR SHARE`, space).Scan(&id)
		if errors.Is(e, pgx.ErrNoRows) {
			return ErrForbidden
		}
		if e != nil {
			return e
		}
	}
	rows, e := tx.Query(ctx, `SELECT t.id FROM phara_teams t WHERE EXISTS(SELECT 1 FROM phara_space_teams g WHERE g.team_id=t.id AND g.space_id IN ($1,$2)) ORDER BY t.id FOR SHARE OF t`, first, second)
	if e != nil {
		return e
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if e = rows.Scan(&id); e != nil {
			return e
		}
	}
	return rows.Err()
}

type transferAuthority struct {
	board  Board
	viewer Viewer
	policy Policy
}

// Cross-space draft only. Request-bound authorizer MUST admit exactly this
// same current human/session in both scopes. Production scope adapter factory
// is separate from ordinary Board tools; no registered API or bound live writer.
func (r *Repository) ApplyTeamTemplateTransfer(ctx context.Context, source, destination Scope, q TeamTemplateTransfer) (StructuralAck, error) {
	if q.Validate() != nil {
		return StructuralAck{}, ErrInvalid
	}
	if r.collaboration != nil || source.AccountID < 1 || source.AccountID != destination.AccountID || source.SpaceID < 1 || destination.SpaceID < 1 || source.SpaceID == destination.SpaceID {
		return StructuralAck{}, ErrForbidden
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var ack StructuralAck
	e := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		if e := r.lockStructuralAuthority(ctx, tx); e != nil {
			return e
		}
		first, second := source, destination
		if first.SpaceID > second.SpaceID {
			first, second = second, first
		}
		if e := lockTransferParents(ctx, tx, first.SpaceID, second.SpaceID); e != nil {
			return e
		}
		scopes := []Scope{first, second}
		admitted := map[int64]transferAuthority{}
		for _, s := range scopes {
			v, p, e := r.lockScope(ctx, tx, s)
			if e != nil {
				return e
			}
			if !v.Human {
				return ErrForbidden
			}
			admitted[s.SpaceID] = transferAuthority{viewer: v, policy: p}
		}
		for _, s := range scopes {
			a := admitted[s.SpaceID]
			b, e := readBoard(ctx, tx, s.SpaceID, s == destination)
			if errors.Is(e, pgx.ErrNoRows) {
				return ErrForbidden
			}
			if e != nil {
				return e
			}
			a.board = b
			admitted[s.SpaceID] = a
		}
		src, dst := admitted[source.SpaceID], admitted[destination.SpaceID]
		op := q.Operation
		if src.board.ID != q.SourceBoardID || dst.board.ID != op.BoardID || Permissions(src.board, src.viewer, src.policy)&View == 0 || Permissions(dst.board, dst.viewer, dst.policy)&Edit == 0 {
			return ErrForbidden
		}
		if src.board.Generation != q.SourceGeneration || dst.board.Generation != op.Generation || q.SourceRevision > src.board.Revision || op.BaseSeq > dst.board.Revision {
			return ErrConflict
		}
		for _, s := range scopes {
			if e := lockTemplateTeam(ctx, tx, s, q.TeamID); e != nil {
				return e
			}
		}
		var raw, digest []byte
		var includeText, omitted bool
		e := tx.QueryRow(ctx, `SELECT t.payload,t.payload_sha256,t.include_text,t.omitted FROM phara_board_team_templates t WHERE t.source_board_id=$1::uuid AND t.team_id=$2 AND t.id=$3::uuid AND t.generation=$4 AND `+activeTemplatePredicate+``, string(src.board.ID), q.TeamID, string(q.TemplateID), q.SourceGeneration).Scan(&raw, &digest, &includeText, &omitted)
		if errors.Is(e, pgx.ErrNoRows) {
			return ErrForbidden
		}
		if e != nil {
			return e
		}
		if hex.EncodeToString(digest) != q.LayoutSHA256 {
			return ErrConflict
		}
		layout, e := decodeTeamTemplate(raw, digest, includeText)
		if e != nil {
			return e
		}
		if layout.Omitted != omitted {
			return ErrInvalid
		}
		req, plan, e := planTemplateTransfer(q, layout, includeText)
		if e != nil {
			return e
		}
		hash, e := teamTransferDigest(source, destination, q)
		if e != nil {
			return e
		}
		stored, found, e := readReceipt(ctx, tx, OperationKey{AccountID: dst.viewer.AccountID, BoardID: dst.board.ID, Generation: dst.board.Generation, OpID: op.OpID})
		if e != nil {
			return e
		}
		if found {
			ack, e = ReplayStructuralReceipt(dst.board, dst.viewer, dst.policy, op, hash, stored)
			return e
		}
		if src.board.Revision != q.SourceRevision || dst.board.Revision != op.BaseSeq || dst.board.Revision >= MaxWireInteger {
			return ErrConflict
		}
		objects, e := readObjects(ctx, tx, dst.board)
		if e != nil {
			return e
		}
		presentation, e := readPresentation(ctx, tx, dst.board)
		if e != nil {
			return e
		}
		if e = validateStoredPresentation(dst.board, objects, presentation); e != nil {
			return e
		}
		// All fresh IDs checked against source/destination reserved entities,
		// including tombstones. Only anonymous slot mapping is written.
		for _, id := range q.FreshIDs {
			for _, b := range []Board{src.board, dst.board} {
				exists, e := reservedEntity(ctx, tx, b, id)
				if e != nil {
					return e
				}
				if exists {
					return ErrConflict
				}
			}
		}
		for _, c := range req.Changes {
			objects[c.ID] = Object{ID: c.ID, BoardID: dst.board.ID, ParentID: c.ParentID, Kind: c.Kind, Revision: 1, Geometry: c.Geometry}
		}
		presentation.Labels = append(presentation.Labels, plan.presentation.Labels...)
		for _, l := range plan.presentation.Lines {
			presentation.Lines = append(presentation.Lines, VersionedLine{Line: l, Revision: 1})
		}
		if e = validateStoredPresentation(dst.board, objects, presentation); e != nil {
			return e
		}
		ack, e = writeStructuralDecision(ctx, tx, dst.board, dst.viewer, req, hash, objects, plan)
		return e
	})
	if e != nil {
		return StructuralAck{}, e
	}
	return ack, nil
}
