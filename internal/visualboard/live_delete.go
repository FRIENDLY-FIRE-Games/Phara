package visualboard

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
)

// LiveRootDeleteRequest is deliberately restricted to a blank/unlabelled
// native root with no durable or active voting dependencies. Tombstone keeps
// identity/geometry; no children, content, other entities or history removed.
type LiveRootDeleteRequest struct {
	Operation        OperationIdentity
	ObjectID         ID
	ExpectedRevision int64
	Confirm          bool
}

func (q LiveRootDeleteRequest) Validate() error {
	op := q.Operation
	if !q.Confirm || op.Protocol != SchemaVersion || !op.BoardID.Valid() || !op.ClientID.Valid() || !op.OpID.Valid() || op.Generation < 1 || op.Generation > MaxWireInteger || op.BaseSeq < 0 || op.BaseSeq > MaxWireInteger || !q.ObjectID.Valid() || q.ExpectedRevision < 1 || q.ExpectedRevision >= MaxWireInteger {
		return ErrInvalid
	}
	return nil
}
func liveRootDeleteDigest(q LiveRootDeleteRequest) (RequestHash, error) {
	if e := q.Validate(); e != nil {
		return RequestHash{}, e
	}
	raw, e := json.Marshal(q)
	if e != nil {
		return RequestHash{}, ErrInvalid
	}
	return RequestHash(sha256.Sum256(append([]byte("live-root-delete-v1\x00"), raw...))), nil
}

// Caller holds the exact board row exclusively. Comment and template writers
// also lock that row; no dependency can be inserted concurrently through a
// registered authority. Historical children/lines/comments are intentionally
// counted too. Own label/color is excluded from deletion until archival exists.
func lockBlankRootDependencies(ctx context.Context, tx pgx.Tx, b Board, id ID) error {
	var dependent bool
	e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM phara_board_objects WHERE board_id=$1::uuid AND parent_id=$2::uuid) OR EXISTS(SELECT 1 FROM phara_board_labels WHERE board_id=$1::uuid AND object_id=$2::uuid) OR EXISTS(SELECT 1 FROM phara_board_lines WHERE board_id=$1::uuid AND (from_object=$2::uuid OR to_object=$2::uuid)) OR EXISTS(SELECT 1 FROM phara_board_references WHERE board_id=$1::uuid AND object_id=$2::uuid) OR EXISTS(SELECT 1 FROM phara_board_comment_threads WHERE board_id=$1::uuid AND object_id=$2::uuid)`, string(b.ID), string(id)).Scan(&dependent)
	if e != nil {
		return e
	}
	if dependent {
		return ErrConflict
	}
	// Team-template draft is optional/unregistered today. If installed, preserve
	// even withdrawn source-frame captures; malformed schema fails closed.
	var templates bool
	if e = tx.QueryRow(ctx, `SELECT to_regclass('phara_board_team_templates') IS NOT NULL`).Scan(&templates); e != nil {
		return e
	}
	if templates {
		if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM phara_board_team_templates WHERE source_board_id=$1::uuid AND source_frame_id=$2::uuid)`, string(b.ID), string(id)).Scan(&dependent); e != nil {
			return e
		}
		if dependent {
			return ErrConflict
		}
	}
	return nil
}
func (r *Repository) ApplyLiveRootDelete(ctx context.Context, scope Scope, q LiveRootDeleteRequest, a TransformAdmission) (StructuralAck, error) {
	if r == nil || r.runtime == nil || r.collaboration == nil || scope.SpaceID != r.collaboration.board.SpaceID || !a.Session.Valid() || !a.Connection.Valid() || !a.ClientID.Valid() || q.Operation.ClientID != a.ClientID || !validSequence(a.Participant) || a.Fence > maxTransientSequence || a.rootCreate {
		return StructuralAck{}, ErrForbidden
	}
	digest, e := liveRootDeleteDigest(q)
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
		if o.ParentID != "" || o.ReferenceSlot != "" || !presentationKind(o.Kind) {
			return ErrForbidden
		}
		if e = lockBlankRootDependencies(ctx, tx, b, o.ID); e != nil {
			return e
		}
		old, e := readPresentation(ctx, tx, b)
		if e != nil {
			return e
		}
		if e = validateStoredPresentation(b, objects, old); e != nil {
			return e
		}
		req := PresentationRequest{Operation: op, Changes: []PresentationChange{{Entity: ObjectEntity, Action: Deleted, ID: o.ID, Expected: o.Revision}}}
		graph := make([]Object, 0, len(objects))
		for _, o := range objects {
			graph = append(graph, o)
		}
		if _, e = planPresentation(b, objects, old, req); e != nil {
			return e
		}
		release, e = r.collaboration.holdRootDelete(admission, a.Participant, a.Fence, op, TargetVersion{ID: o.ID, Expected: o.Revision}, graph)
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
