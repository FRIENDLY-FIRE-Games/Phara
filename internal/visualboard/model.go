// Package visualboard defines the private, typed workspace-board model.
// This package is deliberately not registered in HTTP or persistence yet.
package visualboard

import (
	"encoding/hex"
	"errors"
	"math"
)

const (
	SchemaVersion       = 1
	MaxObjects          = 10000
	MaxDepth            = 16
	MaxCoordinate       = 1e7
	MaxOperationTargets = 200
)

var (
	ErrInvalid   = errors.New("invalid board data")
	ErrConflict  = errors.New("board revision conflict")
	ErrForbidden = errors.New("board access denied")
)

type ID string

// IDs on the wire use one canonical UUID spelling. A nil UUID is never an ID.
func (id ID) Valid() bool {
	if len(id) != 36 || id == "00000000-0000-0000-0000-000000000000" {
		return false
	}
	for i, c := range id {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
		} else if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

type Board struct {
	ID         ID    `json:"id"`
	SpaceID    int64 `json:"spaceId"`
	Schema     int   `json:"schema"`
	Generation int64 `json:"generation"`
	Revision   int64 `json:"revision"`
}

func (b Board) Validate() error {
	if !b.ID.Valid() || b.SpaceID <= 0 || b.Schema != SchemaVersion || b.Generation <= 0 || b.Revision < 0 {
		return ErrInvalid
	}
	return nil
}

// ValidateBoards validates registry imports. Persistence must independently
// enforce UNIQUE(space_id) and unique board IDs under concurrent creation.
func ValidateBoards(boards []Board) error {
	spaces := make(map[int64]bool, len(boards))
	ids := make(map[ID]bool, len(boards))
	for _, b := range boards {
		if b.Validate() != nil || spaces[b.SpaceID] || ids[b.ID] {
			return ErrInvalid
		}
		spaces[b.SpaceID], ids[b.ID] = true, true
	}
	return nil
}

type Kind string

const (
	Frame     Kind = "frame"
	Group     Kind = "group"
	Sticky    Kind = "sticky"
	Text      Kind = "text"
	Shape     Kind = "shape"
	Connector Kind = "connector"
	Stroke    Kind = "stroke"
	Media     Kind = "media"
	Reference Kind = "reference" // no source kind, title or ID in common events/snapshots
	MindMap   Kind = "mind-map"
	Table     Kind = "table"
	Kanban    Kind = "kanban"
	Timeline  Kind = "timeline"
)

func (k Kind) valid() bool {
	switch k {
	case Frame, Group, Sticky, Text, Shape, Connector, Stroke, Media, Reference, MindMap, Table, Kanban, Timeline:
		return true
	}
	return false
}
func (k Kind) container() bool {
	switch k {
	case Frame, Group, MindMap, Kanban, Timeline:
		return true
	}
	return false
}

type Geometry struct {
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	Width    float64 `json:"width"`
	Height   float64 `json:"height"`
	Rotation float64 `json:"rotation"` // degrees, local to the parent
}

func bounded(n, min, max float64) bool {
	return !math.IsNaN(n) && !math.IsInf(n, 0) && n >= min && n <= max
}
func (g Geometry) valid() bool {
	return bounded(g.X, -MaxCoordinate, MaxCoordinate) && bounded(g.Y, -MaxCoordinate, MaxCoordinate) &&
		bounded(g.Width, 0, MaxCoordinate) && g.Width > 0 && bounded(g.Height, 0, MaxCoordinate) && g.Height > 0 && bounded(g.Rotation, -360, 360)
}

type Object struct {
	ID            ID       `json:"id"`
	BoardID       ID       `json:"boardId"`
	ParentID      ID       `json:"parentId,omitempty"`
	Kind          Kind     `json:"kind"`
	Revision      int64    `json:"revision"`
	Geometry      Geometry `json:"geometry"`
	ReferenceSlot ID       `json:"referenceSlot,omitempty"`
}

// Live snapshots contain only live objects, never tombstones or source-private
// reference payloads. Validate before committing a structural change.
func ValidateObjects(board Board, objects []Object) error {
	if board.Validate() != nil || len(objects) > MaxObjects {
		return ErrInvalid
	}
	byID := make(map[ID]Object, len(objects))
	slots := make(map[ID]bool)
	for _, o := range objects {
		if !o.ID.Valid() || o.BoardID != board.ID || o.Revision <= 0 || !o.Kind.valid() || !o.Geometry.valid() {
			return ErrInvalid
		}
		if _, exists := byID[o.ID]; exists {
			return ErrInvalid
		}
		if o.Kind == Reference {
			if !o.ReferenceSlot.Valid() || slots[o.ReferenceSlot] {
				return ErrInvalid
			}
			slots[o.ReferenceSlot] = true
		} else if o.ReferenceSlot != "" {
			return ErrInvalid
		}
		byID[o.ID] = o
	}
	// Depth is bounded before traversing further, even on malicious cycles.
	for _, o := range objects {
		chain := [MaxDepth]Object{}
		n := 0
		for {
			if n == MaxDepth {
				return ErrInvalid
			}
			chain[n] = o
			n++
			if o.ParentID == "" {
				break
			}
			p, ok := byID[o.ParentID]
			if !ok || !p.Kind.container() {
				return ErrInvalid
			}
			o = p
		}
		// Bound composed world geometry, not only local coordinates. Parent
		// transforms are translation+rotation; moving a frame moves descendants.
		x, y, angle := 0.0, 0.0, 0.0
		for i := n - 1; i >= 0; i-- {
			g := chain[i].Geometry
			sin, cos := math.Sincos(angle)
			x, y = x+g.X*cos-g.Y*sin, y+g.X*sin+g.Y*cos
			angle += g.Rotation * math.Pi / 180
		}
		g := chain[0].Geometry
		sin, cos := math.Sincos(angle)
		for _, corner := range [4][2]float64{{0, 0}, {g.Width, 0}, {0, g.Height}, {g.Width, g.Height}} {
			px, py := x+corner[0]*cos-corner[1]*sin, y+corner[0]*sin+corner[1]*cos
			if !bounded(px, -MaxCoordinate, MaxCoordinate) || !bounded(py, -MaxCoordinate, MaxCoordinate) {
				return ErrInvalid
			}
		}
	}
	return nil
}

type OperationIdentity struct {
	Protocol   int
	BoardID    ID
	Generation int64
	BaseSeq    int64
	ClientID   ID
	OpID       ID
}

type TargetVersion struct {
	ID       ID
	Expected int64
}

// ValidateOperation fences stale generations and touched object versions. A
// stale board sequence alone is OK for independent objects. A create uses
// version 0 for an absent ID; persistence must also reject reserved tombstones.
// The current map is an internally validated live-object index, not client data.
func ValidateOperation(board Board, op OperationIdentity, targets []TargetVersion, current map[ID]int64) error {
	if board.Validate() != nil || op.Protocol != SchemaVersion || op.BoardID != board.ID || !op.ClientID.Valid() || !op.OpID.Valid() || op.BaseSeq < 0 || len(targets) == 0 || len(targets) > MaxOperationTargets {
		return ErrInvalid
	}
	if op.Generation != board.Generation || op.BaseSeq > board.Revision {
		return ErrConflict
	}
	seen := make(map[ID]bool, len(targets))
	for _, target := range targets {
		if !target.ID.Valid() || target.Expected < 0 || seen[target.ID] {
			return ErrInvalid
		}
		seen[target.ID] = true
		version, exists := current[target.ID]
		if exists && version <= 0 {
			return ErrInvalid
		}
		if version != target.Expected {
			return ErrConflict
		}
	}
	return nil
}

type RequestHash [32]byte

// ParseRequestHash accepts only a full SHA-256 digest of the eventual validated
// canonical payload; no protocol handler accepts a client-supplied hash as proof.
func ParseRequestHash(value string) (RequestHash, error) {
	var result RequestHash
	raw, err := hex.DecodeString(value)
	if err != nil || len(raw) != len(result) || hex.EncodeToString(raw) != value {
		return result, ErrInvalid
	}
	copy(result[:], raw)
	if result == (RequestHash{}) {
		return result, ErrInvalid
	}
	return result, nil
}

type OperationKey struct {
	AccountID  int64
	BoardID    ID
	Generation int64
	OpID       ID
}

// Retry matches only the durable receipt's exact identity and request digest.
// Call after current board authorization, before optimistic revision validation;
// otherwise lost-ACK retries could conflict with their own committed update.
func Retry(key, stored OperationKey, request, accepted RequestHash) error {
	if key.AccountID <= 0 || !key.BoardID.Valid() || key.Generation <= 0 || !key.OpID.Valid() || request == (RequestHash{}) || accepted == (RequestHash{}) {
		return ErrInvalid
	}
	if key != stored || request != accepted {
		return ErrConflict
	}
	return nil
}
