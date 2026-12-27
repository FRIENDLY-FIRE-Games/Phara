package visualboard

import (
	"context"
	"errors"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Only exact current board projection IDs, never a caller-provided source
// target or private slot. A stale board/object must refresh before resolve.
type ReferenceReadRequest struct {
	BoardID                   ID
	Generation, BoardRevision int64
	ObjectID                  ID
	ObjectRevision            int64
}
type LinkedSource struct {
	Binding       SourceBinding
	Title         string
	Version       int64
	Task          *LinkedTask
	CanEditSource bool
}
type LinkedTask struct {
	Number    string `json:"number"`
	Status    string `json:"status"`
	Archived  bool   `json:"archived"`
	Completed bool   `json:"completed"`
}
type LinkedTarget struct {
	Kind          SourceKind  `json:"kind"`
	SpaceID       int64       `json:"spaceId"`
	TargetID      int64       `json:"targetId"`
	Title         string      `json:"title"`
	Version       int64       `json:"version"`
	Task          *LinkedTask `json:"task,omitempty"`
	CanEditSource bool        `json:"canEditSource"`
}
type LinkedReferenceView struct {
	BoardID        ID            `json:"boardId"`
	Generation     int64         `json:"generation"`
	BoardRevision  int64         `json:"boardRevision"`
	ObjectID       ID            `json:"objectId"`
	ObjectRevision int64         `json:"objectRevision"`
	Available      bool          `json:"available"`
	Target         *LinkedTarget `json:"target,omitempty"`
}

// Trusted, transaction-bound existing workspace source ACL adapter only. Missing
// or denied source returns ErrForbidden/pgx.ErrNoRows. No external fetch or
// caller-supplied lookup. Sources cannot be resolved outside board admission.
type LinkedSourceLookup func(context.Context, pgx.Tx, Viewer, SourceBinding) (LinkedSource, error)

func (q ReferenceReadRequest) Validate() error {
	if !q.BoardID.Valid() || q.Generation < 1 || q.Generation > MaxWireInteger || q.BoardRevision < 1 || q.BoardRevision > MaxWireInteger || !q.ObjectID.Valid() || q.ObjectRevision < 1 || q.ObjectRevision > q.BoardRevision {
		return ErrInvalid
	}
	return nil
}
func validReferenceLiteral(value string, limit int) bool {
	if value == "" || len(value) > limit || !utf8.ValidString(value) {
		return false
	}
	for _, c := range value {
		if c < 32 || c >= 127 && c <= 159 {
			return false
		}
	}
	return true
}
func validLinkedSource(s LinkedSource, expected SourceBinding) bool {
	if s.Binding != expected || !expected.valid() || expected.SpaceID > MaxWireInteger || expected.TargetID > MaxWireInteger || s.Version < 1 || s.Version > MaxWireInteger || !validReferenceLiteral(s.Title, 1024) {
		return false
	}
	switch expected.Kind {
	case TaskSource:
		return s.Task != nil && validReferenceLiteral(s.Task.Number, 64) && validReferenceLiteral(s.Task.Status, 256)
	case DocumentSource:
		return s.Task == nil && !s.CanEditSource
	}
	return false
}

func (v LinkedReferenceView) Validate(q ReferenceReadRequest, space int64) error {
	if q.Validate() != nil || space < 1 || space > MaxWireInteger || v.BoardID != q.BoardID || v.Generation != q.Generation || v.BoardRevision != q.BoardRevision || v.ObjectID != q.ObjectID || v.ObjectRevision != q.ObjectRevision || v.Available != (v.Target != nil) {
		return ErrInvalid
	}
	if !v.Available {
		return nil
	}
	t := v.Target
	if t.SpaceID != space || !validLinkedSource(LinkedSource{Binding: SourceBinding{Kind: t.Kind, SpaceID: t.SpaceID, TargetID: t.TargetID}, Title: t.Title, Version: t.Version, Task: t.Task, CanEditSource: t.CanEditSource}, SourceBinding{Kind: t.Kind, SpaceID: space, TargetID: t.TargetID}) {
		return ErrInvalid
	}
	return nil
}

// Read-only same-space native source projection. Cross-space bindings are
// deliberately locked even if policy allows them; production target lock
// ordering and independent workspace authorization must be reviewed first.
// This does not create bindings, mutate tasks/documents, or issue a write grant.
func (r *Repository) ReadLinkedReference(ctx context.Context, scope Scope, q ReferenceReadRequest, lookup LinkedSourceLookup) (LinkedReferenceView, error) {
	if q.Validate() != nil || lookup == nil {
		return LinkedReferenceView{}, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var out LinkedReferenceView
	e := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		v, perm, admitted, binding, e := r.lockLinkedBinding(ctx, tx, scope, q, false)
		if e != nil {
			return e
		}
		out = admitted
		if !binding.valid() {
			return nil
		}
		found, e := lookup(ctx, tx, v, binding)
		if errors.Is(e, ErrForbidden) || errors.Is(e, pgx.ErrNoRows) {
			return nil
		}
		if e != nil {
			return e
		}
		if !validLinkedSource(found, binding) {
			return nil
		}
		var task *LinkedTask
		if found.Task != nil {
			copy := *found.Task
			task = &copy
		}
		out.Available = true
		out.Target = &LinkedTarget{Kind: binding.Kind, SpaceID: binding.SpaceID, TargetID: binding.TargetID, Title: found.Title, Version: found.Version, Task: task, CanEditSource: binding.Kind == TaskSource && found.CanEditSource && perm&Edit != 0}
		return nil
	})
	if e != nil {
		return LinkedReferenceView{}, e
	}
	return out, nil
}

// Shared current reference fence. The source binding is only returned to trusted
// in-transaction adapters; no caller can choose or mutate it. A bound live
// collaboration repository has no source write authority yet.
func (r *Repository) lockLinkedBinding(ctx context.Context, tx pgx.Tx, scope Scope, q ReferenceReadRequest, write bool) (Viewer, Permission, LinkedReferenceView, SourceBinding, error) {
	var out LinkedReferenceView
	var binding SourceBinding
	var perm Permission
	v, p, e := r.lockScope(ctx, tx, scope)
	if e != nil {
		return v, perm, out, binding, e
	}
	b, e := readBoard(ctx, tx, scope.SpaceID, false)
	if errors.Is(e, pgx.ErrNoRows) {
		e = ErrForbidden
	}
	if e != nil {
		return v, perm, out, binding, e
	}
	perm = Permissions(b, v, p)
	if !v.Human || perm&View == 0 || (write && (perm&Edit == 0 || r.collaboration != nil)) || !r.boundBoardMatches(b) || b.ID != q.BoardID {
		return v, perm, out, binding, ErrForbidden
	}
	if b.Generation != q.Generation || b.Revision != q.BoardRevision {
		return v, perm, out, binding, ErrConflict
	}
	var slot string
	var revision int64
	e = tx.QueryRow(ctx, `SELECT reference_slot::text,revision FROM phara_board_objects WHERE board_id=$1::uuid AND id=$2::uuid AND kind='reference' AND deleted_at IS NULL FOR SHARE`, string(b.ID), string(q.ObjectID)).Scan(&slot, &revision)
	if errors.Is(e, pgx.ErrNoRows) {
		return v, perm, out, binding, ErrForbidden
	}
	if e != nil {
		return v, perm, out, binding, e
	}
	if revision != q.ObjectRevision {
		return v, perm, out, binding, ErrConflict
	}
	if !ID(slot).Valid() {
		return v, perm, out, binding, ErrInvalid
	}
	out = LinkedReferenceView{BoardID: b.ID, Generation: b.Generation, BoardRevision: b.Revision, ObjectID: q.ObjectID, ObjectRevision: revision}
	e = tx.QueryRow(ctx, `SELECT source_kind,source_space_id,target_id FROM phara_board_references WHERE board_id=$1::uuid AND object_id=$2::uuid AND slot=$3::uuid FOR SHARE`, string(b.ID), string(q.ObjectID), slot).Scan(&binding.Kind, &binding.SpaceID, &binding.TargetID)
	if errors.Is(e, pgx.ErrNoRows) {
		return v, perm, out, SourceBinding{}, nil
	}
	if e != nil {
		return v, perm, out, binding, e
	}
	if !binding.valid() || binding.SpaceID != b.SpaceID || binding.TargetID > MaxWireInteger {
		return v, perm, out, SourceBinding{}, nil
	}
	return v, perm, out, binding, nil
}
