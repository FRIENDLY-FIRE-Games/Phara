package visualboard

import (
	"unicode/utf8"
)

// Draft presentation-only model. Not part of structural snapshots, receipts,
// persistence or active HTTP routes. No HTML, URL, source or arbitrary styles.
const MaxLabelRunes = 500
const MaxLabelBytes = 2000

type Color string

const (
	Sand  Color = "sand"
	Sky   Color = "sky"
	Mint  Color = "mint"
	Rose  Color = "rose"
	Slate Color = "slate"
)

func (c Color) valid() bool {
	switch c {
	case Sand, Sky, Mint, Rose, Slate:
		return true
	}
	return false
}
func presentationKind(k Kind) bool {
	switch k {
	case Frame, Sticky, Text, Shape:
		return true
	}
	return false
}

type LabelStyle struct {
	ObjectID ID     `json:"objectId"`
	Label    string `json:"label"`
	Color    Color  `json:"color"`
}

func validLabel(s string) bool {
	if !utf8.ValidString(s) || len(s) > MaxLabelBytes || utf8.RuneCountInString(s) > MaxLabelRunes {
		return false
	}
	for _, r := range s {
		if (r < 32 && r != '\n') || (r >= 127 && r <= 159) {
			return false
		}
	}
	return true
}

type Point struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}
type Side string

const (
	Top    Side = "top"
	Right  Side = "right"
	Bottom Side = "bottom"
	Left   Side = "left"
)

type Anchor struct {
	ObjectID ID   `json:"objectId"`
	Side     Side `json:"side"`
}

// Exactly one endpoint variant. Free points use board world coordinates.
type Endpoint struct {
	Point  *Point  `json:"point,omitempty"`
	Anchor *Anchor `json:"anchor,omitempty"`
}
type Line struct {
	ID    ID       `json:"id"`
	From  Endpoint `json:"from"`
	To    Endpoint `json:"to"`
	Color Color    `json:"color"`
	Arrow bool     `json:"arrow"`
}
type Presentation struct {
	Labels []LabelStyle `json:"labels"`
	Lines  []Line       `json:"lines"`
}

func validEndpoint(e Endpoint, byID map[ID]Object) bool {
	if (e.Point == nil) == (e.Anchor == nil) {
		return false
	}
	if p := e.Point; p != nil {
		return bounded(p.X, -MaxCoordinate, MaxCoordinate) && bounded(p.Y, -MaxCoordinate, MaxCoordinate)
	}
	a := e.Anchor
	o, ok := byID[a.ObjectID]
	if !ok || !presentationKind(o.Kind) {
		return false
	}
	switch a.Side {
	case Top, Right, Bottom, Left:
		return true
	}
	return false
}

// ValidatePresentation shares board scope and live graph validation. Lines are
// separate root entities in this draft; they cannot anchor to other lines or
// source references, so recursive/dangling geometry is impossible. Ordinary
// diagram loops between distinct shapes are allowed (not a dependency graph).
func ValidatePresentation(board Board, objects []Object, p Presentation) error {
	if ValidateObjects(board, objects) != nil || len(p.Labels) > len(objects) || len(p.Lines) > MaxObjects-len(objects) {
		return ErrInvalid
	}
	byID := make(map[ID]Object, len(objects))
	for _, o := range objects {
		if o.Kind == Connector {
			return ErrInvalid
		}
		byID[o.ID] = o
	}
	labels := map[ID]bool{}
	lines := map[ID]bool{}
	for _, l := range p.Labels {
		o, ok := byID[l.ObjectID]
		if !ok || labels[l.ObjectID] || !presentationKind(o.Kind) || !l.Color.valid() || !validLabel(l.Label) {
			return ErrInvalid
		}
		labels[l.ObjectID] = true
	}
	for _, l := range p.Lines {
		_, exists := byID[l.ID]
		if !l.ID.Valid() || exists || lines[l.ID] || !l.Color.valid() || !validEndpoint(l.From, byID) || !validEndpoint(l.To, byID) {
			return ErrInvalid
		}
		if l.From.Anchor != nil && l.To.Anchor != nil && l.From.Anchor.ObjectID == l.To.Anchor.ObjectID {
			return ErrInvalid
		}
		if l.From.Point != nil && l.To.Point != nil && *l.From.Point == *l.To.Point {
			return ErrInvalid
		}
		lines[l.ID] = true
	}
	return nil
}
