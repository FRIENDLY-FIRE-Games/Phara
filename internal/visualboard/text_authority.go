package visualboard

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// Draft authorization for the future plain-text CRDT service. Never a token,
// client-granted permission, raw-update validation or durable text write.
type TextObjectRequest struct {
	BoardID    ID
	Generation int64
	ObjectID   ID
	Kind       Kind
}
type TextObjectAdmission struct {
	BoardID        ID
	Generation     int64
	ObjectID       ID
	Kind           Kind
	ObjectRevision int64
	CanEdit        bool
}

func (q TextObjectRequest) Validate() error {
	if !q.BoardID.Valid() || q.Generation < 1 || q.Generation > MaxWireInteger || !q.ObjectID.Valid() || !(q.Kind == Sticky || q.Kind == Text || q.Kind == Frame) {
		return ErrInvalid
	}
	return nil
}

// Caller supplies the existing trusted server-side workspace/session authorizer,
// never actor/permissions from an update body. Future text authority must run
// the edit decision in its actual commit transaction and retain these locks
// through durable commit; a prior successful call is not a write capability.
func (r *Repository) lockTextObject(ctx context.Context, tx pgx.Tx, scope Scope, q TextObjectRequest, write bool, expectedObjectRevision int64) (TextObjectAdmission, error) {
	if q.Validate() != nil || write && (expectedObjectRevision < 1 || expectedObjectRevision > MaxWireInteger) {
		return TextObjectAdmission{}, ErrInvalid
	}
	v, p, e := r.lockScope(ctx, tx, scope)
	if e != nil {
		return TextObjectAdmission{}, e
	}
	b, e := readBoard(ctx, tx, scope.SpaceID, write)
	if errors.Is(e, pgx.ErrNoRows) {
		e = ErrForbidden
	}
	if e != nil {
		return TextObjectAdmission{}, e
	}
	perm := Permissions(b, v, p)
	if !v.Human || perm&View == 0 || write && perm&Edit == 0 || !r.boundBoardMatches(b) || b.ID != q.BoardID {
		return TextObjectAdmission{}, ErrForbidden
	}
	if b.Generation != q.Generation {
		return TextObjectAdmission{}, ErrConflict
	}
	lock := " FOR SHARE"
	if write {
		lock = " FOR UPDATE"
	}
	var kind Kind
	var revision int64
	e = tx.QueryRow(ctx, `SELECT kind,revision FROM phara_board_objects WHERE board_id=$1::uuid AND id=$2::uuid AND deleted_at IS NULL`+lock, string(b.ID), string(q.ObjectID)).Scan(&kind, &revision)
	if errors.Is(e, pgx.ErrNoRows) {
		e = ErrForbidden
	}
	if e != nil {
		return TextObjectAdmission{}, e
	}
	if kind != q.Kind {
		return TextObjectAdmission{}, ErrForbidden
	}
	if revision < 1 || revision > b.Revision || revision > MaxWireInteger {
		return TextObjectAdmission{}, ErrInvalid
	}
	if write && revision != expectedObjectRevision {
		return TextObjectAdmission{}, ErrConflict
	}
	return TextObjectAdmission{BoardID: b.ID, Generation: b.Generation, ObjectID: q.ObjectID, Kind: kind, ObjectRevision: revision, CanEdit: perm&Edit != 0}, nil
}

// Safe metadata-only read. No text state, source projections, Yjs data,
// connection registration or update receipt. Not an HTTP route.
func (r *Repository) ReadTextObjectAdmission(ctx context.Context, scope Scope, q TextObjectRequest) (TextObjectAdmission, error) {
	if q.Validate() != nil {
		return TextObjectAdmission{}, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var out TextObjectAdmission
	e := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		var err error
		out, err = r.lockTextObject(ctx, tx, scope, q, false, 0)
		return err
	})
	if e != nil {
		return TextObjectAdmission{}, e
	}
	return out, nil
}
