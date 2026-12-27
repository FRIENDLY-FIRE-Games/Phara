package visualboard

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const (
	MaxNamedVersions     = 10
	MaxNamedVersionBytes = 2 << 20
)

type NamedVersionRequest struct {
	BoardID, VersionID   ID
	Generation, Revision int64
	Name                 string
}
type NamedVersionMeta struct {
	ID              ID        `json:"id"`
	BoardID         ID        `json:"boardId"`
	Generation      int64     `json:"generation"`
	Revision        int64     `json:"revision"`
	CreatorID       int64     `json:"creatorId"`
	Name            string    `json:"name"`
	CreatedAt       time.Time `json:"createdAt"`
	OmittedGeometry bool      `json:"omittedGeometry"`
}
type NamedVersionSnapshot struct {
	Board           Board            `json:"board"`
	OmittedGeometry bool             `json:"omittedGeometry"`
	Objects         []SnapshotObject `json:"objects"`
	Labels          []LabelStyle     `json:"labels"`
	Lines           []VersionedLine  `json:"lines"`
}
type NamedVersion struct {
	Meta     NamedVersionMeta     `json:"meta"`
	Snapshot NamedVersionSnapshot `json:"snapshot"`
}

// Read response validation for the unregistered HTTP adapter. Historical
// generation may be older than admission generation, never newer.
func (m NamedVersionMeta) Validate(board ID, currentGeneration int64) error {
	if !m.ID.Valid() || m.BoardID != board || m.Generation < 1 || m.Generation > currentGeneration || m.Revision < 0 || m.Revision > MaxWireInteger || m.CreatorID < 1 || m.CreatorID > MaxWireInteger || !validVersionName(m.Name) || m.CreatedAt.IsZero() {
		return ErrInvalid
	}
	return nil
}
func (v NamedVersion) Validate(space int64, board ID, currentGeneration int64, id ID) error {
	if v.Meta.Validate(board, currentGeneration) != nil || v.Meta.ID != id || v.Snapshot.Validate() != nil || v.Snapshot.Board.ID != board || v.Snapshot.Board.SpaceID != space || v.Snapshot.Board.Generation != v.Meta.Generation || v.Snapshot.Board.Revision != v.Meta.Revision || v.Snapshot.OmittedGeometry != v.Meta.OmittedGeometry {
		return ErrInvalid
	}
	return nil
}
func validVersionName(s string) bool {
	return validLabel(s) && len(s) <= 480 && utf8.RuneCountInString(s) <= 120 && strings.TrimSpace(s) == s && s != "" && !strings.Contains(s, "\n")
}
func (q NamedVersionRequest) Validate() error {
	if !q.BoardID.Valid() || !q.VersionID.Valid() || q.Generation < 1 || q.Generation > MaxWireInteger || q.Revision < 0 || q.Revision > MaxWireInteger || !validVersionName(q.Name) {
		return ErrInvalid
	}
	return nil
}
func nativeVersionKind(k Kind) bool {
	return k == Frame || k == Group || k == Sticky || k == Text || k == Shape
}

// Native-only snapshot: never serialize Object.ReferenceSlot, source binding,
// media metadata, comments, presence, CRDT pending state or private actor data.
// A child of an excluded container is excluded as well; do not reparent it or
// turn an excluded connector endpoint into a point.
func buildNamedVersion(b Board, objects map[ID]Object, p PresentationSnapshot) (NamedVersionSnapshot, error) {
	if err := validateStoredPresentation(b, objects, p); err != nil {
		return NamedVersionSnapshot{}, err
	}
	out := NamedVersionSnapshot{Board: b, Objects: []SnapshotObject{}, Labels: []LabelStyle{}, Lines: []VersionedLine{}}
	keep := map[ID]bool{}
	for id, o := range objects {
		if !nativeVersionKind(o.Kind) {
			continue
		}
		good := true
		parent := o.ParentID
		for depth := 0; parent != ""; depth++ {
			a, ok := objects[parent]
			if !ok || !nativeVersionKind(a.Kind) || depth >= MaxDepth {
				good = false
				break
			}
			parent = a.ParentID
		}
		if good {
			keep[id] = true
			out.Objects = append(out.Objects, SnapshotObject{ID: o.ID, BoardID: b.ID, ParentID: o.ParentID, Kind: o.Kind, Revision: o.Revision, Geometry: o.Geometry})
		}
	}
	sort.Slice(out.Objects, func(i, j int) bool { return out.Objects[i].ID < out.Objects[j].ID })
	for _, l := range p.Labels {
		if keep[l.ObjectID] {
			out.Labels = append(out.Labels, l)
		}
	}
	for _, l := range p.Lines {
		if (l.From.Anchor == nil || keep[l.From.Anchor.ObjectID]) && (l.To.Anchor == nil || keep[l.To.Anchor.ObjectID]) {
			out.Lines = append(out.Lines, l)
		}
	}
	out.OmittedGeometry = len(out.Objects) != len(objects) || len(out.Lines) != len(p.Lines)
	return out, out.Validate()
}
func (s NamedVersionSnapshot) Validate() error {
	if s.Board.Validate() != nil || s.Board.Generation > MaxWireInteger || s.Board.Revision > MaxWireInteger || s.Board.SpaceID > MaxWireInteger || s.Objects == nil || s.Labels == nil || s.Lines == nil || len(s.Objects)+len(s.Lines) > MaxObjects {
		return ErrInvalid
	}
	objects := make([]Object, 0, len(s.Objects))
	prev := ID("")
	for _, o := range s.Objects {
		if !nativeVersionKind(o.Kind) || o.ID <= prev || o.Revision < 1 || o.Revision > s.Board.Revision {
			return ErrInvalid
		}
		prev = o.ID
		objects = append(objects, Object{ID: o.ID, BoardID: o.BoardID, ParentID: o.ParentID, Kind: o.Kind, Revision: o.Revision, Geometry: o.Geometry})
	}
	p := Presentation{Labels: s.Labels, Lines: make([]Line, 0, len(s.Lines))}
	for _, l := range s.Lines {
		if l.Revision < 1 || l.Revision > s.Board.Revision {
			return ErrInvalid
		}
		p.Lines = append(p.Lines, l.Line)
	}
	return ValidatePresentation(s.Board, objects, p)
}
func encodeNamedVersion(s NamedVersionSnapshot) ([]byte, [32]byte, error) {
	if e := s.Validate(); e != nil {
		return nil, [32]byte{}, e
	}
	raw, e := json.Marshal(s)
	if e != nil || len(raw) > MaxNamedVersionBytes {
		return nil, [32]byte{}, ErrInvalid
	}
	return raw, sha256.Sum256(raw), nil
}
func decodeNamedVersion(raw, digest []byte, m NamedVersionMeta, space int64) (NamedVersionSnapshot, error) {
	if len(raw) > MaxNamedVersionBytes || len(raw) == 0 || len(digest) != 32 {
		return NamedVersionSnapshot{}, ErrInvalid
	}
	sum := sha256.Sum256(raw)
	if !bytes.Equal(sum[:], digest) {
		return NamedVersionSnapshot{}, ErrInvalid
	}
	var out NamedVersionSnapshot
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&out) != nil || d.Decode(new(any)) != io.EOF || out.Validate() != nil || out.Board.ID != m.BoardID || out.Board.SpaceID != space || out.Board.Generation != m.Generation || out.Board.Revision != m.Revision || out.OmittedGeometry != m.OmittedGeometry {
		return NamedVersionSnapshot{}, ErrInvalid
	}
	return out, nil
}
func (r *Repository) versionScope(ctx context.Context, tx pgx.Tx, scope Scope, board ID, generation int64, write bool) (Board, Viewer, error) {
	v, p, e := r.lockScope(ctx, tx, scope)
	if e != nil {
		return Board{}, Viewer{}, e
	}
	b, e := readBoard(ctx, tx, scope.SpaceID, write)
	if errors.Is(e, pgx.ErrNoRows) {
		e = ErrForbidden
	}
	if e != nil {
		return Board{}, Viewer{}, e
	}
	perm := Permissions(b, v, p)
	if !v.Human || perm&View == 0 || write && perm&Edit == 0 || !r.boundBoardMatches(b) || b.ID != board {
		return Board{}, Viewer{}, ErrForbidden
	}
	if b.Generation != generation {
		return Board{}, Viewer{}, ErrConflict
	}
	return b, v, nil
}
func scanVersion(row pgx.Row, m *NamedVersionMeta, extra ...any) error {
	var id, board string
	dest := []any{&id, &board, &m.Generation, &m.Revision, &m.CreatorID, &m.Name, &m.CreatedAt, &m.OmittedGeometry}
	dest = append(dest, extra...)
	if e := row.Scan(dest...); e != nil {
		return e
	}
	m.ID, m.BoardID = ID(id), ID(board)
	if !m.ID.Valid() || !m.BoardID.Valid() || m.Generation < 1 || m.Generation > MaxWireInteger || m.Revision < 0 || m.Revision > MaxWireInteger || m.CreatorID < 1 || m.CreatorID > MaxWireInteger || !validVersionName(m.Name) || m.CreatedAt.IsZero() {
		return ErrInvalid
	}
	return nil
}

const versionMetaColumns = `id::text,board_id::text,generation,revision,creator_id,name,created_at,omitted_geometry`

// Save an immutable named capture under current human Edit. Scope/board lock
// serializes quota and snapshot; exact accepted retry precedes revision check.
// No board structural sequence advance; no restore/reset or source projection.
func (r *Repository) SaveNamedVersion(ctx context.Context, scope Scope, q NamedVersionRequest) (NamedVersionMeta, error) {
	if e := q.Validate(); e != nil {
		return NamedVersionMeta{}, e
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var m NamedVersionMeta
	e := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		b, v, e := r.versionScope(ctx, tx, scope, q.BoardID, q.Generation, true)
		if e != nil {
			return e
		}
		board := string(b.ID)
		e = scanVersion(tx.QueryRow(ctx, `SELECT `+versionMetaColumns+` FROM phara_board_named_versions WHERE board_id=$1::uuid AND id=$2::uuid`, board, string(q.VersionID)), &m)
		if e == nil {
			if m.CreatorID != v.AccountID || m.Name != q.Name || m.Generation != q.Generation || m.Revision != q.Revision {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		if b.Revision != q.Revision {
			return ErrConflict
		}
		var count int
		if e = tx.QueryRow(ctx, `SELECT count(*) FROM phara_board_named_versions WHERE board_id=$1::uuid`, board).Scan(&count); e != nil {
			return e
		}
		if count >= MaxNamedVersions {
			return ErrConflict
		}
		objects, e := readObjects(ctx, tx, b)
		if e != nil {
			return e
		}
		p, e := readPresentation(ctx, tx, b)
		if e != nil {
			return e
		}
		snapshot, e := buildNamedVersion(b, objects, p)
		if e != nil {
			return e
		}
		raw, digest, e := encodeNamedVersion(snapshot)
		if e != nil {
			return e
		}
		return scanVersion(tx.QueryRow(ctx, `INSERT INTO phara_board_named_versions(board_id,id,generation,revision,creator_id,name,payload,payload_sha256,omitted_geometry) VALUES($1::uuid,$2::uuid,$3,$4,$5,$6,$7,$8,$9) RETURNING `+versionMetaColumns, board, string(q.VersionID), b.Generation, b.Revision, v.AccountID, q.Name, raw, digest[:], snapshot.OmittedGeometry), &m)
	})
	if e != nil {
		return NamedVersionMeta{}, e
	}
	return m, nil
}

// History includes prior generations only after current board authorization.
// The requested generation pins CURRENT admission, not a stale grant to a
// historic capture. Returned snapshots are read-only native projections.
func (r *Repository) ListNamedVersions(ctx context.Context, scope Scope, board ID, currentGeneration int64) ([]NamedVersionMeta, error) {
	if !board.Valid() || currentGeneration < 1 || currentGeneration > MaxWireInteger {
		return nil, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	result := []NamedVersionMeta{}
	e := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		b, _, e := r.versionScope(ctx, tx, scope, board, currentGeneration, false)
		if e != nil {
			return e
		}
		rows, e := tx.Query(ctx, `SELECT `+versionMetaColumns+` FROM phara_board_named_versions WHERE board_id=$1::uuid ORDER BY created_at,id LIMIT $2`, string(b.ID), MaxNamedVersions+1)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var m NamedVersionMeta
			if e = scanVersion(rows, &m); e != nil {
				return e
			}
			result = append(result, m)
			if len(result) > MaxNamedVersions {
				return ErrInvalid
			}
		}
		return rows.Err()
	})
	if e != nil {
		return nil, e
	}
	return result, nil
}
func (r *Repository) ReadNamedVersion(ctx context.Context, scope Scope, board ID, currentGeneration int64, version ID) (NamedVersion, error) {
	if !board.Valid() || currentGeneration < 1 || currentGeneration > MaxWireInteger || !version.Valid() {
		return NamedVersion{}, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var out NamedVersion
	e := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		b, _, e := r.versionScope(ctx, tx, scope, board, currentGeneration, false)
		if e != nil {
			return e
		}
		var raw, digest []byte
		e = scanVersion(tx.QueryRow(ctx, `SELECT `+versionMetaColumns+`,payload,payload_sha256 FROM phara_board_named_versions WHERE board_id=$1::uuid AND id=$2::uuid`, string(b.ID), string(version)), &out.Meta, &raw, &digest)
		if errors.Is(e, pgx.ErrNoRows) {
			return ErrForbidden
		}
		if e != nil {
			return e
		}
		out.Snapshot, e = decodeNamedVersion(raw, digest, out.Meta, scope.SpaceID)
		return e
	})
	if e != nil {
		return NamedVersion{}, e
	}
	return out, nil
}
