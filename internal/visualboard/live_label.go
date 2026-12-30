package visualboard

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
)

// LiveRootLabelRequest is literal CAS text, NOT CRDT. Exactly one existing
// native root sticky/text object. No caller-supplied style/color or raw update.
type LiveRootLabelRequest struct {
	Operation        OperationIdentity
	ObjectID         ID
	ExpectedRevision int64
	Label            string
}

func (q LiveRootLabelRequest) Validate() error {
	op := q.Operation
	if op.Protocol != SchemaVersion || !op.BoardID.Valid() || !op.ClientID.Valid() || !op.OpID.Valid() || op.Generation < 1 || op.Generation > MaxWireInteger || op.BaseSeq < 0 || op.BaseSeq > MaxWireInteger || !q.ObjectID.Valid() || q.ExpectedRevision < 1 || q.ExpectedRevision >= MaxWireInteger || !validLabel(q.Label) {
		return ErrInvalid
	}
	return nil
}
func liveRootLabelDigest(q LiveRootLabelRequest) (RequestHash, error) {
	if e := q.Validate(); e != nil {
		return RequestHash{}, e
	}
	raw, e := json.Marshal(q)
	if e != nil {
		return RequestHash{}, ErrInvalid
	}
	return RequestHash(sha256.Sum256(append([]byte("live-root-label-v1\x00"), raw...))), nil
}
func (r *Repository) ApplyLiveRootLabel(ctx context.Context, scope Scope, q LiveRootLabelRequest, a TransformAdmission) (StructuralAck, error) {
	if r == nil || r.runtime == nil || r.collaboration == nil || scope.SpaceID != r.collaboration.board.SpaceID || !a.Session.Valid() || !a.Connection.Valid() || !a.ClientID.Valid() || q.Operation.ClientID != a.ClientID || !validSequence(a.Participant) || a.Fence > maxTransientSequence || a.rootCreate {
		return StructuralAck{}, ErrForbidden
	}
	digest, e := liveRootLabelDigest(q)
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
		o, ok := objects[q.ObjectID]
		if !ok || o.Revision != q.ExpectedRevision {
			return ErrConflict
		}
		if o.ParentID != "" || o.Kind != Sticky && o.Kind != Text {
			return ErrForbidden
		}
		old, e := readPresentation(ctx, tx, b)
		if e != nil {
			return e
		}
		if e = validateStoredPresentation(b, objects, old); e != nil {
			return e
		}
		color := Slate
		if o.Kind == Sticky {
			color = Sand
		}
		for _, l := range old.Labels {
			if l.ObjectID == q.ObjectID {
				color = l.Color
				break
			}
		}
		req := PresentationRequest{Operation: op, Changes: []PresentationChange{{Entity: LabelEntity, Action: Updated, ID: q.ObjectID, Expected: q.ExpectedRevision, Label: &LabelStyle{ObjectID: q.ObjectID, Label: q.Label, Color: color}}}}
		// planPresentation mutates its prospective object map. Capture the
		// CURRENT graph first, so the lease verifies the pre-write revision.
		graph := make([]Object, 0, len(objects))
		for _, o := range objects {
			graph = append(graph, o)
		}
		if _, e = planPresentation(b, objects, old, req); e != nil {
			return e
		}
		release, e = r.collaboration.holdTransform(admission, a.Participant, a.Fence, op, []TargetVersion{{ID: q.ObjectID, Expected: q.ExpectedRevision}}, graph)
		if e != nil {
			return e
		}
		ack, e = writePresentationDecision(ctx, tx, b, v, req, digest)
		return e
	})
	if e != nil {
		return StructuralAck{}, e
	}
	return ack, nil
}
