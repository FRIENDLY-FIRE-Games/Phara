package visualboard

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
)

func testID(n int) ID { return ID(fmt.Sprintf("10000000-0000-4000-8000-%012x", n)) }
func testBoard() Board {
	return Board{ID: testID(1), SpaceID: 10, Schema: SchemaVersion, Generation: 1, Revision: 8}
}
func testObject(n int, kind Kind, parent ID) Object {
	return Object{ID: testID(n), BoardID: testBoard().ID, ParentID: parent, Kind: kind, Revision: 1, Geometry: Geometry{Width: 100, Height: 100}}
}
func wantErr(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("got %v, want %v", err, want)
	}
}

func TestBoardIdentityAndUniqueSpace(t *testing.T) {
	b := testBoard()
	second := b
	second.ID = testID(2)
	second.SpaceID++
	wantErr(t, ValidateBoards([]Board{b, second}), nil)
	second.SpaceID = b.SpaceID
	wantErr(t, ValidateBoards([]Board{b, second}), ErrInvalid)
	second.SpaceID++
	second.ID = b.ID
	wantErr(t, ValidateBoards([]Board{b, second}), ErrInvalid)
	for _, id := range []ID{"", "00000000-0000-0000-0000-000000000000", "10000000-0000-4000-8000-00000000000A", "10000000-0000-4000-8000-00000000z012"} {
		invalid := b
		invalid.ID = id
		wantErr(t, invalid.Validate(), ErrInvalid)
	}
	for _, mutate := range []func(*Board){func(b *Board) { b.SpaceID = 0 }, func(b *Board) { b.Schema++ }, func(b *Board) { b.Generation = 0 }, func(b *Board) { b.Revision = -1 }} {
		invalid := b
		mutate(&invalid)
		wantErr(t, invalid.Validate(), ErrInvalid)
	}
}

func TestNestedFramesAndObjectLimits(t *testing.T) {
	b := testBoard()
	root := testObject(2, Frame, "")
	child := testObject(3, Group, root.ID)
	leaf := testObject(4, Sticky, child.ID)
	wantErr(t, ValidateObjects(b, []Object{leaf, root, child}), nil)
	for name, change := range map[string]func([]Object){
		"cycle":                func(o []Object) { o[0].ParentID = o[1].ID }, // root -> child -> root
		"self":                 func(o []Object) { o[0].ParentID = o[0].ID },
		"missing parent":       func(o []Object) { o[2].ParentID = testID(99) },
		"non-container parent": func(o []Object) { o[1].ParentID = o[2].ID },
		"foreign board":        func(o []Object) { o[2].BoardID = testID(99) },
		"duplicate":            func(o []Object) { o[2].ID = o[0].ID },
		"unknown kind":         func(o []Object) { o[2].Kind = "html" },
		"invalid revision":     func(o []Object) { o[2].Revision = 0 },
		"NaN":                  func(o []Object) { o[2].Geometry.X = math.NaN() },
		"infinity":             func(o []Object) { o[2].Geometry.Rotation = math.Inf(1) },
		"zero size":            func(o []Object) { o[2].Geometry.Width = 0 },
		"oversize":             func(o []Object) { o[2].Geometry.Height = MaxCoordinate + 1 },
		"composed bounds":      func(o []Object) { o[0].Geometry.X = MaxCoordinate - 1000; o[1].Geometry.X = 1000 },
		"nonref slot":          func(o []Object) { o[2].ReferenceSlot = testID(10) },
		"ref without slot":     func(o []Object) { o[2].Kind = Reference },
	} {
		t.Run(name, func(t *testing.T) {
			objects := []Object{root, child, leaf}
			change(objects)
			wantErr(t, ValidateObjects(b, objects), ErrInvalid)
		})
	}
	deep := make([]Object, MaxDepth+1)
	for i := range deep {
		parent := ID("")
		if i > 0 {
			parent = deep[i-1].ID
		}
		deep[i] = testObject(100+i, Frame, parent)
	}
	wantErr(t, ValidateObjects(b, deep[:MaxDepth]), nil)
	wantErr(t, ValidateObjects(b, deep), ErrInvalid)
	many := make([]Object, MaxObjects+1)
	for i := range many {
		many[i] = testObject(1000+i, Shape, "")
	}
	wantErr(t, ValidateObjects(b, many[:MaxObjects]), nil)
	wantErr(t, ValidateObjects(b, many), ErrInvalid)
	ref1, ref2 := testObject(60, Reference, root.ID), testObject(61, Reference, root.ID)
	ref1.ReferenceSlot = testID(62)
	ref2.ReferenceSlot = ref1.ReferenceSlot
	wantErr(t, ValidateObjects(b, []Object{root, ref1}), nil)
	wantErr(t, ValidateObjects(b, []Object{root, ref1, ref2}), ErrInvalid)
}

func TestOperationFencesAndRetry(t *testing.T) {
	b := testBoard()
	op := OperationIdentity{Protocol: SchemaVersion, BoardID: b.ID, Generation: b.Generation, BaseSeq: 4, ClientID: testID(2), OpID: testID(3)}
	target := TargetVersion{ID: testID(4), Expected: 2}
	current := map[ID]int64{target.ID: 2}
	wantErr(t, ValidateOperation(b, op, []TargetVersion{target, {ID: testID(5), Expected: 0}}, current), nil)
	wantErr(t, ValidateOperation(b, op, []TargetVersion{target, target}, current), ErrInvalid)
	bad := target
	bad.Expected = 1
	wantErr(t, ValidateOperation(b, op, []TargetVersion{bad}, current), ErrConflict)
	bad.Expected = 0
	wantErr(t, ValidateOperation(b, op, []TargetVersion{bad}, current), ErrConflict)
	old := op
	old.Generation++
	wantErr(t, ValidateOperation(b, old, []TargetVersion{target}, current), ErrConflict)
	future := op
	future.BaseSeq = b.Revision + 1
	wantErr(t, ValidateOperation(b, future, []TargetVersion{target}, current), ErrConflict)
	wrong := op
	wrong.BoardID = testID(6)
	wantErr(t, ValidateOperation(b, wrong, []TargetVersion{target}, current), ErrInvalid)
	wrong = op
	wrong.OpID = ""
	wantErr(t, ValidateOperation(b, wrong, []TargetVersion{target}, current), ErrInvalid)
	wantErr(t, ValidateOperation(b, op, nil, current), ErrInvalid)
	wantErr(t, ValidateOperation(b, op, make([]TargetVersion, MaxOperationTargets+1), current), ErrInvalid)
	key := OperationKey{AccountID: 3, BoardID: b.ID, Generation: b.Generation, OpID: op.OpID}
	digest, err := ParseRequestHash(strings.Repeat("a", 64))
	wantErr(t, err, nil)
	different, err := ParseRequestHash(strings.Repeat("b", 64))
	wantErr(t, err, nil)
	wantErr(t, Retry(key, key, digest, digest), nil)
	wantErr(t, Retry(key, key, digest, different), ErrConflict)
	for _, change := range []func(*OperationKey){func(k *OperationKey) { k.AccountID++ }, func(k *OperationKey) { k.BoardID = testID(9) }, func(k *OperationKey) { k.Generation++ }, func(k *OperationKey) { k.OpID = testID(9) }} {
		k := key
		change(&k)
		wantErr(t, Retry(k, key, digest, digest), ErrConflict)
	}
	wantErr(t, Retry(key, key, RequestHash{}, RequestHash{}), ErrInvalid)
	for _, bad := range []string{"", strings.Repeat("A", 64), strings.Repeat("z", 64), strings.Repeat("0", 64)} {
		_, err := ParseRequestHash(bad)
		wantErr(t, err, ErrInvalid)
	}
}
