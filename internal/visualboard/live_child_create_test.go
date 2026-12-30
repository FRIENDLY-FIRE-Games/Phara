package visualboard

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLiveChildCreateCAS(t *testing.T) {
	p := ID("10000000-0000-4000-8000-000000000001")
	child := ID("10000000-0000-4000-8000-000000000002")
	board := ID("10000000-0000-4000-8000-000000000003")
	q := LiveChildCreateRequest{Operation: OperationIdentity{Protocol: SchemaVersion, BoardID: board, ClientID: p, OpID: child, Generation: 1, BaseSeq: 2}, ChildID: child, ParentID: p, ParentExpected: 2, Kind: Sticky, Geometry: Geometry{X: 1, Y: 2, Width: 120, Height: 80, Rotation: 0}}
	hash, e := liveChildCreateDigest(q)
	if e != nil {
		t.Fatal(e)
	}
	objects := map[ID]Object{p: {ID: p, BoardID: board, Kind: Frame, Revision: 2}}
	target, e := childCreateTarget(objects, q)
	if e != nil || target.ID != p || target.Expected != 2 {
		t.Fatalf("parent lease target: %v %v", target, e)
	}
	changed := q
	changed.ParentExpected++
	if _, e = childCreateTarget(objects, changed); !errors.Is(e, ErrConflict) {
		t.Fatalf("stale parent CAS: %v", e)
	}
	other, e := liveChildCreateDigest(changed)
	if e != nil || hash == other {
		t.Fatal("parent version missing in digest", e)
	}
	o := objects[p]
	o.Kind = Group
	objects[p] = o
	if _, e = childCreateTarget(objects, q); e != nil {
		t.Fatal("group parent denied", e)
	}
	o.Kind = Shape
	objects[p] = o
	if _, e = childCreateTarget(objects, q); !errors.Is(e, ErrForbidden) {
		t.Fatalf("noncontainer parent admitted: %v", e)
	}
	o.Kind = Frame
	objects[p] = o
	objects[child] = Object{ID: child}
	if _, e = childCreateTarget(objects, q); !errors.Is(e, ErrConflict) {
		t.Fatalf("existing child admitted: %v", e)
	}
	for _, bad := range []LiveChildCreateRequest{func() LiveChildCreateRequest { x := q; x.ParentID = ""; return x }(), func() LiveChildCreateRequest { x := q; x.ParentID = x.ChildID; return x }(), func() LiveChildCreateRequest { x := q; x.ParentExpected = 0; return x }(), func() LiveChildCreateRequest { x := q; x.Kind = Group; return x }(), func() LiveChildCreateRequest { x := q; x.Geometry.Width = 0; return x }()} {
		if e := bad.Validate(); !errors.Is(e, ErrInvalid) {
			t.Fatalf("invalid creation admitted: %v", e)
		}
	}
}

func TestLiveChildCreateStrictWire(t *testing.T) {
	const body = `{"action":"child-create","boardId":"10000000-0000-4000-8000-000000000001","generation":1,"clientId":"10000000-0000-4000-8000-000000000002","connection":"10000000-0000-4000-8000-000000000003","participant":1,"fence":2,"childOperation":{"protocol":1,"boardId":"10000000-0000-4000-8000-000000000001","generation":1,"baseSeq":1,"clientId":"10000000-0000-4000-8000-000000000002","opId":"10000000-0000-4000-8000-000000000004","childId":"10000000-0000-4000-8000-000000000005","parentId":"10000000-0000-4000-8000-000000000006","parentExpectedRevision":1,"kind":"sticky","geometry":{"x":0,"y":0,"width":120,"height":80,"rotation":0}}}`
	decode := func(raw string) (liveWire, int) {
		r := httptest.NewRequest("POST", "https://fixture.test/x", strings.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		return decodeLive(httptest.NewRecorder(), r)
	}
	w, status := decode(body)
	if status != 0 {
		t.Fatal(status)
	}
	if _, e := w.ChildOperation.domain(); e != nil {
		t.Fatal(e)
	}
	for _, raw := range []string{strings.Replace(body, `"parentExpectedRevision":1`, `"parentExpectedRevision":null`, 1), strings.Replace(body, `"parentExpectedRevision":1,`, ``, 1), strings.Replace(body, `"parentExpectedRevision":1`, `"parentExpectedRevision":1,"parentExpectedRevision":1`, 1), strings.Replace(body, `"rotation":0`, `"rotation":null`, 1), strings.Replace(body, `"rotation":0`, `"rotation":0,"x":0`, 1), strings.Replace(body, `"kind":"sticky"`, `"kind":"sticky","label":"injected"`, 1)} {
		if _, status = decode(raw); status != 400 {
			t.Fatalf("malformed nested wire accepted: %d", status)
		}
	}
}
