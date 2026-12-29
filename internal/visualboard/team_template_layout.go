package visualboard

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"sort"
)

const MaxTeamTemplatesPerBoard = 20
const MaxTeamTemplateBytes = 256 << 10

// Anonymous native layout. Slots are local ordinals, not original board,
// object, source, actor, media or comment IDs. No external/free anchor.
type TeamTemplateObject struct {
	Slot     int      `json:"slot"`
	Parent   int      `json:"parent"`
	Kind     Kind     `json:"kind"`
	Geometry Geometry `json:"geometry"`
}
type TeamTemplateLabel struct {
	Slot  int    `json:"slot"`
	Label string `json:"label"`
	Color Color  `json:"color"`
}
type TeamTemplateLine struct {
	From     int   `json:"from"`
	FromSide Side  `json:"fromSide"`
	To       int   `json:"to"`
	ToSide   Side  `json:"toSide"`
	Color    Color `json:"color"`
	Arrow    bool  `json:"arrow"`
}
type TeamTemplateLayout struct {
	Objects []TeamTemplateObject `json:"objects"`
	Labels  []TeamTemplateLabel  `json:"labels"`
	Lines   []TeamTemplateLine   `json:"lines"`
	Omitted bool                 `json:"omitted"`
}

func templateSlotID(i int) ID { return ID(fmt.Sprintf("10000000-0000-4000-8000-%012x", i)) }
func (s TeamTemplateLayout) Validate(includeText bool) error {
	if s.Objects == nil || s.Labels == nil || s.Lines == nil || len(s.Objects) < 1 || len(s.Objects)+len(s.Lines) > MaxOperationTargets || len(s.Labels) > len(s.Objects) {
		return ErrInvalid
	}
	b := Board{ID: templateSlotID(1000), SpaceID: 1, Schema: SchemaVersion, Generation: 1, Revision: 1}
	objects := []Object{}
	p := Presentation{Labels: []LabelStyle{}, Lines: []Line{}}
	for i, o := range s.Objects {
		if o.Slot != i+1 || !nativeVersionKind(o.Kind) || o.Parent < 0 || o.Parent >= o.Slot {
			return ErrInvalid
		}
		if i == 0 {
			if o.Kind != Frame || o.Parent != 0 || o.Geometry.X != 0 || o.Geometry.Y != 0 || o.Geometry.Rotation != 0 {
				return ErrInvalid
			}
		} else if o.Parent == 0 {
			return ErrInvalid
		}
		var parent ID
		if o.Parent > 0 {
			parent = templateSlotID(o.Parent)
		}
		objects = append(objects, Object{ID: templateSlotID(o.Slot), BoardID: b.ID, ParentID: parent, Kind: o.Kind, Revision: 1, Geometry: o.Geometry})
	}
	prev := 0
	for _, l := range s.Labels {
		if l.Slot <= prev || l.Slot > len(objects) || (!includeText && l.Label != "") {
			return ErrInvalid
		}
		prev = l.Slot
		p.Labels = append(p.Labels, LabelStyle{ObjectID: templateSlotID(l.Slot), Label: l.Label, Color: l.Color})
	}
	for i, l := range s.Lines {
		if l.From < 1 || l.From > len(objects) || l.To < 1 || l.To > len(objects) {
			return ErrInvalid
		}
		p.Lines = append(p.Lines, Line{ID: templateSlotID(len(objects) + i + 1), From: Endpoint{Anchor: &Anchor{ObjectID: templateSlotID(l.From), Side: l.FromSide}}, To: Endpoint{Anchor: &Anchor{ObjectID: templateSlotID(l.To), Side: l.ToSide}}, Color: l.Color, Arrow: l.Arrow})
	}
	return ValidatePresentation(b, objects, p)
}
func captureTeamTemplate(b Board, objects map[ID]Object, p PresentationSnapshot, frame ID, includeText bool) (TeamTemplateLayout, error) {
	if validateStoredPresentation(b, objects, p) != nil {
		return TeamTemplateLayout{}, ErrInvalid
	}
	root, ok := objects[frame]
	if !ok || root.Kind != Frame {
		return TeamTemplateLayout{}, ErrForbidden
	}
	for parent := root.ParentID; parent != ""; {
		o, ok := objects[parent]
		if !ok || !nativeVersionKind(o.Kind) {
			return TeamTemplateLayout{}, ErrForbidden
		}
		parent = o.ParentID
	}
	children := map[ID][]ID{}
	for id, o := range objects {
		children[o.ParentID] = append(children[o.ParentID], id)
	}
	for parent := range children {
		sort.Slice(children[parent], func(i, j int) bool { return children[parent][i] < children[parent][j] })
	}
	out := TeamTemplateLayout{Objects: []TeamTemplateObject{}, Labels: []TeamTemplateLabel{}, Lines: []TeamTemplateLine{}}
	slots := map[ID]int{}
	var visit func(ID, int) error
	visit = func(id ID, parent int) error {
		o := objects[id]
		if !nativeVersionKind(o.Kind) {
			out.Omitted = true
			return nil
		}
		if len(out.Objects) >= MaxOperationTargets {
			return ErrConflict
		}
		slot := len(out.Objects) + 1
		slots[id] = slot
		g := o.Geometry
		if parent == 0 {
			g.X = 0
			g.Y = 0
			g.Rotation = 0
		}
		out.Objects = append(out.Objects, TeamTemplateObject{Slot: slot, Parent: parent, Kind: o.Kind, Geometry: g})
		for _, child := range children[id] {
			if e := visit(child, slot); e != nil {
				return e
			}
		}
		return nil
	}
	if e := visit(frame, 0); e != nil {
		return TeamTemplateLayout{}, e
	}
	for _, l := range p.Labels {
		if slot := slots[l.ObjectID]; slot > 0 {
			text := l.Label
			if !includeText && text != "" {
				text = ""
				out.Omitted = true
			}
			out.Labels = append(out.Labels, TeamTemplateLabel{Slot: slot, Label: text, Color: l.Color})
		}
	}
	sort.Slice(out.Labels, func(i, j int) bool { return out.Labels[i].Slot < out.Labels[j].Slot })
	for _, l := range p.Lines {
		from, to := 0, 0
		if l.From.Anchor != nil {
			from = slots[l.From.Anchor.ObjectID]
		}
		if l.To.Anchor != nil {
			to = slots[l.To.Anchor.ObjectID]
		}
		if from == 0 || to == 0 {
			if from > 0 || to > 0 {
				out.Omitted = true
			}
			continue
		}
		if len(out.Objects)+len(out.Lines) >= MaxOperationTargets {
			return TeamTemplateLayout{}, ErrConflict
		}
		out.Lines = append(out.Lines, TeamTemplateLine{From: from, FromSide: l.From.Anchor.Side, To: to, ToSide: l.To.Anchor.Side, Color: l.Color, Arrow: l.Arrow})
	}
	return out, out.Validate(includeText)
}
func encodeTeamTemplate(layout TeamTemplateLayout, includeText bool) ([]byte, [32]byte, error) {
	if e := layout.Validate(includeText); e != nil {
		return nil, [32]byte{}, e
	}
	raw, e := json.Marshal(layout)
	if e != nil || len(raw) > MaxTeamTemplateBytes {
		return nil, [32]byte{}, ErrInvalid
	}
	return raw, sha256.Sum256(raw), nil
}
func decodeTeamTemplate(raw, digest []byte, includeText bool) (TeamTemplateLayout, error) {
	if len(raw) < 1 || len(raw) > MaxTeamTemplateBytes || len(digest) != 32 {
		return TeamTemplateLayout{}, ErrInvalid
	}
	sum := sha256.Sum256(raw)
	if !bytes.Equal(sum[:], digest) {
		return TeamTemplateLayout{}, ErrInvalid
	}
	var out TeamTemplateLayout
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&out) != nil || d.Decode(new(any)) != io.EOF || out.Validate(includeText) != nil {
		return TeamTemplateLayout{}, ErrInvalid
	}
	return out, nil
}
