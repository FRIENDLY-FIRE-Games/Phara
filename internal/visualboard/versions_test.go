package visualboard

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestDraftNamedVersionNativeProjection(t *testing.T) {
	b := testBoard()
	b.Revision = 3
	mk := func(id int, k Kind, parent ID) Object {
		return Object{ID: testID(id), BoardID: b.ID, Kind: k, ParentID: parent, Revision: 1, Geometry: Geometry{Width: 40, Height: 30}}
	}
	frame, sticky, ref, media, container, child := mk(10, Frame, ""), mk(11, Sticky, testID(10)), mk(12, Reference, ""), mk(13, Media, ""), mk(14, MindMap, ""), mk(15, Sticky, testID(14))
	ref.ReferenceSlot = testID(92)
	objects := map[ID]Object{}
	for _, o := range []Object{frame, sticky, ref, media, container, child} {
		objects[o.ID] = o
	}
	endpoint := func(id ID) Endpoint { return Endpoint{Anchor: &Anchor{ObjectID: id, Side: Left}} }
	line := func(n int, a, c ID) VersionedLine {
		return VersionedLine{Line: Line{ID: testID(n), From: endpoint(a), To: endpoint(c), Color: Sky}, Revision: 1}
	}
	p := PresentationSnapshot{Board: b, Labels: []LabelStyle{{ObjectID: sticky.ID, Label: "literal <script>", Color: Rose}, {ObjectID: child.ID, Label: "hidden descendant", Color: Mint}}, Lines: []VersionedLine{line(20, frame.ID, sticky.ID), line(21, sticky.ID, child.ID)}}
	s, e := buildNamedVersion(b, objects, p)
	wantErr(t, e, nil)
	if len(s.Objects) != 2 || len(s.Labels) != 1 || len(s.Lines) != 1 || !s.OmittedGeometry {
		t.Fatal("unsupported graph leaked")
	}
	raw, digest, e := encodeNamedVersion(s)
	wantErr(t, e, nil)
	for _, secret := range []string{string(ref.ID), string(ref.ReferenceSlot), string(media.ID), string(child.ID), "referenceSlot", "hidden descendant"} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("private projection leaked")
		}
	}
	m := NamedVersionMeta{BoardID: b.ID, Generation: b.Generation, Revision: b.Revision, OmittedGeometry: true}
	decoded, e := decodeNamedVersion(raw, digest[:], m, b.SpaceID)
	wantErr(t, e, nil)
	if !reflect.DeepEqual(decoded, s) {
		t.Fatal("snapshot roundtrip")
	}
	raw[0] = '!'
	_, e = decodeNamedVersion(raw, digest[:], m, b.SpaceID)
	wantErr(t, e, ErrInvalid)
	// A large valid native board may exceed the explicit history byte budget;
	// refuse rather than silently truncate objects or labels.
	large := NamedVersionSnapshot{Board: b, Objects: []SnapshotObject{}, Labels: []LabelStyle{}, Lines: []VersionedLine{}}
	for i := 0; i < 1000; i++ {
		o := mk(100+i, Sticky, "")
		large.Objects = append(large.Objects, SnapshotObject{ID: o.ID, BoardID: b.ID, Kind: o.Kind, Revision: 1, Geometry: o.Geometry})
		large.Labels = append(large.Labels, LabelStyle{ObjectID: o.ID, Label: strings.Repeat("&", 500), Color: Sand})
	}
	_, _, e = encodeNamedVersion(large)
	wantErr(t, e, ErrInvalid)
}
func testHostedNamedVersions(t *testing.T, ctx context.Context, pool *pgxpool.Pool, repo *Repository, b Board, editor Scope) {
	reader := Scope{AccountID: 2, SpaceID: 1}
	page, e := repo.ReadSnapshot(ctx, editor, SnapshotRequest{Limit: 1})
	wantErr(t, e, nil)
	b = page.Board
	q := NamedVersionRequest{BoardID: b.ID, VersionID: testID(350), Generation: b.Generation, Revision: b.Revision, Name: "Checkpoint"}
	_, e = repo.SaveNamedVersion(ctx, reader, q)
	wantErr(t, e, ErrForbidden)
	type result struct {
		m NamedVersionMeta
		e error
	}
	out := make(chan result, 2)
	start := make(chan struct{})
	for i := 0; i < 2; i++ {
		go func() { <-start; m, e := repo.SaveNamedVersion(ctx, editor, q); out <- result{m, e} }()
	}
	close(start)
	a, c := <-out, <-out
	wantErr(t, a.e, nil)
	wantErr(t, c.e, nil)
	if a.m != c.m || a.m.CreatorID != editor.AccountID {
		t.Fatal("concurrent exact version receipt")
	}
	capture, e := repo.ReadNamedVersion(ctx, reader, b.ID, b.Generation, q.VersionID)
	wantErr(t, e, nil)
	if capture.Meta != a.m || capture.Snapshot.Board.Revision != b.Revision || len(capture.Snapshot.Objects) == 0 {
		t.Fatal("named snapshot")
	}
	before, _ := json.Marshal(capture)
	// Edit a new native object after capture; the old snapshot remains unchanged.
	add := StructuralRequest{Operation: OperationIdentity{Protocol: 1, BoardID: b.ID, Generation: b.Generation, BaseSeq: b.Revision, ClientID: testID(351), OpID: testID(352)}, Changes: []StructuralChange{{Action: Created, ID: testID(353), Kind: Shape, Geometry: Geometry{Width: 20, Height: 20}}}}
	ack, e := repo.Apply(ctx, editor, add)
	wantErr(t, e, nil)
	if ack.Seq != b.Revision+1 {
		t.Fatal("version capture changed structural sequence")
	}
	again, e := repo.SaveNamedVersion(ctx, editor, q)
	wantErr(t, e, nil)
	if again != a.m {
		t.Fatal("stale exact retry changed capture")
	}
	changed := q
	changed.Name = "Different"
	_, e = repo.SaveNamedVersion(ctx, editor, changed)
	wantErr(t, e, ErrConflict)
	stale := q
	stale.VersionID = testID(354)
	_, e = repo.SaveNamedVersion(ctx, editor, stale)
	wantErr(t, e, ErrConflict)
	after, e := repo.ReadNamedVersion(ctx, reader, b.ID, b.Generation, q.VersionID)
	wantErr(t, e, nil)
	raw, _ := json.Marshal(after)
	if string(raw) != string(before) {
		t.Fatal("named snapshot mutated")
	}
	for _, scope := range []Scope{{AccountID: 3, SpaceID: 2}, {AccountID: 2, SpaceID: 2}, {AccountID: 4, SpaceID: 1}, {AccountID: 5, SpaceID: 1}, {AccountID: 6, SpaceID: 1}} {
		_, e = repo.ReadNamedVersion(ctx, scope, b.ID, b.Generation, q.VersionID)
		wantErr(t, e, ErrForbidden)
		_, e = repo.ListNamedVersions(ctx, scope, b.ID, b.Generation)
		wantErr(t, e, ErrForbidden)
	}
	if _, e = pool.Exec(ctx, `UPDATE phara_board_named_versions SET name='tampered' WHERE board_id=$1::uuid AND id=$2::uuid`, string(b.ID), string(q.VersionID)); e == nil {
		t.Fatal("version mutable")
	}
	if _, e = pool.Exec(ctx, `DELETE FROM phara_board_named_versions WHERE board_id=$1::uuid AND id=$2::uuid`, string(b.ID), string(q.VersionID)); e == nil {
		t.Fatal("version deletable")
	}
	for i := 1; i < MaxNamedVersions; i++ {
		n := q
		n.VersionID = testID(360 + i)
		n.Revision = ack.Seq
		_, e = repo.SaveNamedVersion(ctx, editor, n)
		wantErr(t, e, nil)
	}
	overflow := q
	overflow.VersionID = testID(399)
	overflow.Revision = ack.Seq
	_, e = repo.SaveNamedVersion(ctx, editor, overflow)
	wantErr(t, e, ErrConflict)
	list, e := repo.ListNamedVersions(ctx, reader, b.ID, b.Generation)
	wantErr(t, e, nil)
	if len(list) != MaxNamedVersions {
		t.Fatal("capture quota")
	}
	if _, e = pool.Exec(ctx, `UPDATE phara_accounts SET active=false WHERE id=2`); e != nil {
		t.Fatal(e)
	}
	_, e = repo.ReadNamedVersion(ctx, reader, b.ID, b.Generation, q.VersionID)
	wantErr(t, e, ErrForbidden)
	if _, e = pool.Exec(ctx, `UPDATE phara_accounts SET active=true WHERE id=2; UPDATE phara_board_policy SET allow_edit=false WHERE space_id=1`); e != nil {
		t.Fatal(e)
	}
	_, e = repo.SaveNamedVersion(ctx, editor, q)
	wantErr(t, e, ErrForbidden)
	if _, e = pool.Exec(ctx, `UPDATE phara_board_policy SET allow_edit=true WHERE space_id=1`); e != nil {
		t.Fatal(e)
	}
}
