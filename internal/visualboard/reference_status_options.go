package visualboard

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type TaskStatusOptionsRequest struct {
	Reference     ReferenceReadRequest
	SourceVersion int64
}
type TaskStatusOption struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}
type TaskStatusOptions struct {
	BoardID        ID                 `json:"boardId"`
	Generation     int64              `json:"generation"`
	BoardRevision  int64              `json:"boardRevision"`
	ObjectID       ID                 `json:"objectId"`
	ObjectRevision int64              `json:"objectRevision"`
	SourceVersion  int64              `json:"sourceVersion"`
	Options        []TaskStatusOption `json:"options"`
}

func (q TaskStatusOptionsRequest) Validate() error {
	return (TaskStatusRequest{Reference: q.Reference, SourceVersion: q.SourceVersion, StatusID: 1}).Validate()
}
func (v TaskStatusOptions) Validate(q TaskStatusOptionsRequest) error {
	if q.Validate() != nil || v.BoardID != q.Reference.BoardID || v.Generation != q.Reference.Generation || v.BoardRevision != q.Reference.BoardRevision || v.ObjectID != q.Reference.ObjectID || v.ObjectRevision != q.Reference.ObjectRevision || v.SourceVersion != q.SourceVersion || v.Options == nil || len(v.Options) > 16 {
		return ErrInvalid
	}
	seen := map[int64]bool{}
	for _, option := range v.Options {
		if option.ID < 1 || option.ID > MaxWireInteger || seen[option.ID] || !validReferenceLiteral(option.Name, 256) {
			return ErrInvalid
		}
		seen[option.ID] = true
	}
	return nil
}

type LinkedTaskOptionsLookup func(context.Context, pgx.Tx, Viewer, SourceBinding, int64) ([]TaskStatusOption, error)

func (r *Repository) ReadLinkedTaskStatusOptions(ctx context.Context, scope Scope, q TaskStatusOptionsRequest, lookup LinkedTaskOptionsLookup) (TaskStatusOptions, error) {
	if q.Validate() != nil || lookup == nil {
		return TaskStatusOptions{}, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var out TaskStatusOptions
	e := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		v, _, _, b, e := r.lockLinkedBinding(ctx, tx, scope, q.Reference, true)
		if e != nil {
			return e
		}
		if b.Kind != TaskSource || !b.valid() {
			return ErrForbidden
		}
		opts, e := lookup(ctx, tx, v, b, q.SourceVersion)
		if errors.Is(e, pgx.ErrNoRows) {
			return ErrForbidden
		}
		if e != nil {
			return e
		}
		out = TaskStatusOptions{BoardID: q.Reference.BoardID, Generation: q.Reference.Generation, BoardRevision: q.Reference.BoardRevision, ObjectID: q.Reference.ObjectID, ObjectRevision: q.Reference.ObjectRevision, SourceVersion: q.SourceVersion, Options: opts}
		return out.Validate(q)
	})
	if e != nil {
		return TaskStatusOptions{}, e
	}
	return out, nil
}
