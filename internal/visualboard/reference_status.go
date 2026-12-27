package visualboard

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// Status-only task change, scoped by an admitted reference, never a task ID.
// This is a task CAS, not a geometry operation or a new Board revision.
type TaskStatusRequest struct {
	Reference               ReferenceReadRequest
	SourceVersion, StatusID int64
}

func (q TaskStatusRequest) Validate() error {
	if q.Reference.Validate() != nil || q.SourceVersion < 1 || q.SourceVersion >= MaxWireInteger || q.StatusID < 1 || q.StatusID > MaxWireInteger {
		return ErrInvalid
	}
	return nil
}

// Callback must perform the existing task mutation in THIS transaction, with
// current source role and the supplied actor, expected version and status.
type LinkedTaskStatusUpdate func(context.Context, pgx.Tx, Viewer, SourceBinding, int64, int64) (int64, error)

func (r *Repository) UpdateLinkedTaskStatus(ctx context.Context, scope Scope, q TaskStatusRequest, update LinkedTaskStatusUpdate) (int64, error) {
	if q.Validate() != nil || update == nil {
		return 0, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var version int64
	e := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		viewer, _, _, binding, e := r.lockLinkedBinding(ctx, tx, scope, q.Reference, true)
		if e != nil {
			return e
		}
		if binding.Kind != TaskSource || !binding.valid() {
			return ErrForbidden
		}
		version, e = update(ctx, tx, viewer, binding, q.SourceVersion, q.StatusID)
		if errors.Is(e, pgx.ErrNoRows) {
			return ErrForbidden
		}
		if e != nil {
			return e
		}
		if version != q.SourceVersion+1 {
			return ErrInvalid
		}
		return nil
	})
	if e != nil {
		return 0, e
	}
	return version, nil
}
