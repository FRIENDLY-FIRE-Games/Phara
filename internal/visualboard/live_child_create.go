package visualboard

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
)

// A fresh single native child may be inserted into a current frame/group.
// This is not a generic structural write: existing hierarchy and object data
// cannot change. Parent revision is an independent, read-only CAS target.
type LiveChildCreateRequest struct {
	Operation         OperationIdentity
	ChildID, ParentID ID
	ParentExpected    int64
	Kind              Kind
	Geometry          Geometry
}

func (q LiveChildCreateRequest) structural() StructuralRequest {
	return StructuralRequest{Operation: q.Operation, Changes: []StructuralChange{{Action: Created, ID: q.ChildID, Expected: 0, Kind: q.Kind, ParentID: q.ParentID, Geometry: q.Geometry}}}
}

func (q LiveChildCreateRequest) Validate() error {
	if q.structural().Validate() != nil || !q.ParentID.Valid() || q.ParentID == q.ChildID || q.ParentExpected < 1 || q.ParentExpected >= MaxWireInteger || !(q.Kind == Frame || q.Kind == Sticky || q.Kind == Text || q.Kind == Shape) {
		return ErrInvalid
	}
	return nil
}

func liveChildCreateDigest(q LiveChildCreateRequest) (RequestHash, error) {
	if e := q.Validate(); e != nil {
		return RequestHash{}, e
	}
	raw, e := json.Marshal(q)
	if e != nil {
		return RequestHash{}, ErrInvalid
	}
	return RequestHash(sha256.Sum256(append([]byte("live-child-create-v1\x00"), raw...))), nil
}

func childCreateTarget(objects map[ID]Object, q LiveChildCreateRequest) (TargetVersion, error) {
	parent, ok := objects[q.ParentID]
	if !ok || parent.Revision != q.ParentExpected {
		return TargetVersion{}, ErrConflict
	}
	if parent.Kind != Frame && parent.Kind != Group {
		return TargetVersion{}, ErrForbidden
	}
	if _, ok = objects[q.ChildID]; ok {
		return TargetVersion{}, ErrConflict
	}
	return TargetVersion{ID: parent.ID, Expected: parent.Revision}, nil
}

func (r *Repository) ApplyLiveChildCreate(ctx context.Context, scope Scope, q LiveChildCreateRequest, a TransformAdmission) (StructuralAck, error) {
	if r == nil || r.runtime == nil || r.collaboration == nil || scope.SpaceID != r.collaboration.board.SpaceID || !a.Session.Valid() || !a.Connection.Valid() || !a.ClientID.Valid() || q.Operation.ClientID != a.ClientID || !validSequence(a.Participant) || a.Fence > maxTransientSequence || a.rootCreate {
		return StructuralAck{}, ErrForbidden
	}
	digest, e := liveChildCreateDigest(q)
	if e != nil {
		return StructuralAck{}, e
	}
	op := q.Operation
	ctx, cancel := context.WithTimeout(ctx, transformDecisionTimeout)
	defer cancel()
	var ack StructuralAck
	var release func()
	defer func() {
		if release != nil {
			release()
		}
	}()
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
		if b.ID != op.BoardID || !r.boundBoardMatches(b) || !v.Human || Permissions(b, v, p)&Edit == 0 {
			return ErrForbidden
		}
		if b.Generation != op.Generation || b.Generation > MaxWireInteger || b.Revision > MaxWireInteger || op.BaseSeq > b.Revision {
			return ErrConflict
		}
		admission := CollaborationAdmission{Board: b, Viewer: v, Policy: p, Session: a.Session, Connection: a.Connection, ClientID: a.ClientID}
		stored, found, e := readReceipt(ctx, tx, OperationKey{AccountID: v.AccountID, BoardID: b.ID, Generation: b.Generation, OpID: op.OpID})
		if e != nil {
			return e
		}
		if found {
			release, e = r.collaboration.holdReceiptParticipant(admission, a.Participant)
			if e != nil {
				return e
			}
			ack, e = ReplayStructuralReceipt(b, v, p, op, digest, stored)
			return e
		}
		if b.Revision >= MaxWireInteger || op.BaseSeq != b.Revision {
			return ErrConflict
		}
		objects, e := readObjects(ctx, tx, b)
		if e != nil {
			return e
		}
		presentation, e := readPresentation(ctx, tx, b)
		if e != nil {
			return e
		}
		if e = validateStoredPresentation(b, objects, presentation); e != nil {
			return e
		}
		target, e := childCreateTarget(objects, q)
		if e != nil {
			return e
		}
		taken, e := reservedEntity(ctx, tx, b, q.ChildID)
		if e != nil {
			return e
		}
		if taken {
			return ErrConflict
		}
		current := make([]Object, 0, len(objects))
		for _, o := range objects {
			current = append(current, o)
		}
		objects[q.ChildID] = Object{ID: q.ChildID, BoardID: b.ID, ParentID: q.ParentID, Kind: q.Kind, Revision: 1, Geometry: q.Geometry}
		if e = validateStoredPresentation(b, objects, presentation); e != nil {
			return e
		}
		release, e = r.collaboration.holdTransform(admission, a.Participant, a.Fence, op, []TargetVersion{target}, current)
		if e != nil {
			return e
		}
		ack, e = writeStructuralDecision(ctx, tx, b, v, q.structural(), digest, objects, nil)
		return e
	})
	if e != nil {
		return StructuralAck{}, e
	}
	return ack, nil
}
