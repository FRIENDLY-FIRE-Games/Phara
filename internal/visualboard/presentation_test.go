package visualboard

import (
	"strings"
	"testing"
)

func TestDraftPresentation(t *testing.T) {
	b := Board{ID: "10000000-0000-4000-8000-000000000001", SpaceID: 1, Schema: 1, Generation: 1}
	a := Object{ID: "10000000-0000-4000-8000-000000000002", BoardID: b.ID, Kind: Shape, Revision: 1, Geometry: Geometry{Width: 20, Height: 10, Rotation: 90}}
	c := a
	c.ID = "10000000-0000-4000-8000-000000000003"
	c.Kind = Sticky
	c.Geometry.X = 100
	line := Line{ID: "10000000-0000-4000-8000-000000000004", From: Endpoint{Anchor: &Anchor{a.ID, Right}}, To: Endpoint{Anchor: &Anchor{c.ID, Left}}, Color: Sky, Arrow: true}
	p := Presentation{Labels: []LabelStyle{{a.ID, "<img src=x>\nnotes", Sand}}, Lines: []Line{line}}
	if e := ValidatePresentation(b, []Object{a, c}, p); e != nil {
		t.Fatal(e)
	}
	for _, mut := range []func(*Presentation){
		func(p *Presentation) { p.Labels[0].Label = strings.Repeat("a", 501) },
		func(p *Presentation) { p.Labels[0].Label = "\x00" },
		func(p *Presentation) { p.Labels[0].Color = "url(x)" },
		func(p *Presentation) { p.Lines[0].To.Anchor = &Anchor{line.ID, Left} },
		func(p *Presentation) { p.Lines[0].To.Anchor = &Anchor{a.ID, Bottom} },
		func(p *Presentation) { p.Lines[0].To.Anchor = &Anchor{c.ID, "center"} },
		func(p *Presentation) { p.Lines[0].To.Point = &Point{0, 0} },
		func(p *Presentation) { p.Lines[0].ID = a.ID },
	} {
		q := Presentation{Labels: append([]LabelStyle(nil), p.Labels...), Lines: append([]Line(nil), p.Lines...)}
		mut(&q)
		if ValidatePresentation(b, []Object{a, c}, q) == nil {
			t.Fatalf("invalid presentation accepted: %+v", q)
		}
	}
	if ValidatePresentation(b, []Object{a}, p) == nil {
		t.Fatal("dangling line")
	}
	rev := line
	rev.ID = "10000000-0000-4000-8000-000000000005"
	rev.From, rev.To = rev.To, rev.From
	p.Lines = append(p.Lines, rev)
	if ValidatePresentation(b, []Object{a, c}, p) != nil {
		t.Fatal("ordinary diagram loop rejected")
	}
}
