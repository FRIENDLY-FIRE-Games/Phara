package visualboard

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPresentationRepositoryPlan(t *testing.T) {
	b := Board{ID: testID(1), SpaceID: 1, Schema: 1, Generation: 1, Revision: 3}
	o := Object{ID: testID(2), BoardID: b.ID, Kind: Shape, Geometry: Geometry{Width: 10, Height: 10}, Revision: 1}
	other := o
	other.ID = testID(3)
	label := LabelStyle{ObjectID: o.ID, Label: "literal <b>", Color: Sand}
	line := Line{ID: testID(4), From: Endpoint{Anchor: &Anchor{o.ID, Right}}, To: Endpoint{Anchor: &Anchor{other.ID, Left}}, Color: Sky, Arrow: true}
	old := PresentationSnapshot{Board: b, Labels: []LabelStyle{label}, Lines: []VersionedLine{{Line: line, Revision: 1}}}
	req := PresentationRequest{Operation: OperationIdentity{Protocol: 1, BoardID: b.ID, ClientID: testID(20), OpID: testID(21), Generation: 1, BaseSeq: 3}, Changes: []PresentationChange{{Entity: ObjectEntity, Action: Deleted, ID: o.ID, Expected: 1}}}
	if _, e := planPresentation(b, map[ID]Object{o.ID: o, other.ID: other}, old, req); e == nil {
		t.Fatal("dangling line deletion accepted")
	}
	req.Changes = append(req.Changes, PresentationChange{Entity: LineEntity, Action: Deleted, ID: line.ID, Expected: 1})
	objects := map[ID]Object{o.ID: o, other.ID: other}
	p, e := planPresentation(b, objects, old, req)
	if e != nil || len(p.Labels) != 0 || len(p.Lines) != 0 || len(objects) != 1 {
		t.Fatal(p, e)
	}
	hash, e := presentationDigest(req)
	if e != nil {
		t.Fatal(e)
	}
	req.Changes[1].Expected = 2
	changed, e := presentationDigest(req)
	if e != nil || hash == changed {
		t.Fatal("changed expected revision identical digest")
	}
	req.Changes[1].Line = &line
	if _, e := presentationDigest(req); !errors.Is(e, ErrInvalid) {
		t.Fatal("delete with payload accepted")
	}
}

// Runs inside exact existing disposable hosted fixture/transaction guard; no
// standalone DB connection or production data. Every assertion is real SQL.
func testHostedPresentation(t *testing.T, ctx context.Context, pool *pgxpool.Pool, repo *Repository, b Board, s, other Scope) {
	t.Helper()
	op := func(n int, base int64) OperationIdentity {
		return OperationIdentity{Protocol: 1, BoardID: b.ID, Generation: b.Generation, BaseSeq: base, ClientID: testID(901), OpID: testID(n)}
	}
	shape, sticky := testID(601), testID(602)
	create := StructuralRequest{Operation: op(600, 3), Changes: []StructuralChange{{Action: Created, ID: shape, Kind: Shape, Geometry: Geometry{Width: 20, Height: 20}}, {Action: Created, ID: sticky, Kind: Sticky, Geometry: Geometry{X: 100, Width: 20, Height: 20}}}}
	a, e := repo.Apply(ctx, s, create)
	wantErr(t, e, nil)
	if a.Seq != 4 {
		t.Fatal(a)
	}
	l := LabelStyle{ObjectID: shape, Label: "literal <img>\ntext", Color: Sand}
	line := Line{ID: testID(603), From: Endpoint{Anchor: &Anchor{shape, Right}}, To: Endpoint{Anchor: &Anchor{sticky, Left}}, Color: Sky, Arrow: true}
	req := PresentationRequest{Operation: op(604, 4), Changes: []PresentationChange{{Entity: LabelEntity, Action: Updated, ID: shape, Expected: 1, Label: &l}, {Entity: LineEntity, Action: Created, ID: line.ID, Line: &line}}}
	// Two actual concurrent exact retries: one receipt/sequence and same results.
	var wg sync.WaitGroup
	var acks [2]StructuralAck
	var errs [2]error
	for i := range acks {
		wg.Add(1)
		go func(i int) { defer wg.Done(); acks[i], errs[i] = repo.ApplyPresentation(ctx, s, req) }(i)
	}
	wg.Wait()
	for _, e := range errs {
		wantErr(t, e, nil)
	}
	if !reflect.DeepEqual(acks[0], acks[1]) || acks[0].Seq != 5 || len(acks[0].Targets) != 2 {
		t.Fatal(acks)
	}
	reader := Scope{AccountID: 2, SpaceID: 1}
	present, e := repo.ReadPresentation(ctx, reader, b.ID, 1, 5)
	wantErr(t, e, nil)
	if len(present.Labels) != 1 || present.Labels[0] != l || len(present.Lines) != 1 || present.Lines[0].Revision != 1 || *present.Lines[0].To.Anchor != *line.To.Anchor {
		t.Fatal(present)
	}
	_, e = repo.ReadPresentation(ctx, reader, b.ID, 1, 4)
	wantErr(t, e, ErrConflict)
	_, e = repo.ReadPresentation(ctx, reader, testID(999), 1, 5)
	wantErr(t, e, ErrForbidden)
	_, e = repo.ApplyPresentation(ctx, reader, req)
	wantErr(t, e, ErrForbidden)
	altered := req
	altered.Changes = append([]PresentationChange(nil), req.Changes...)
	changed := l
	changed.Label = "different"
	altered.Changes[0].Label = &changed
	_, e = repo.ApplyPresentation(ctx, s, altered)
	wantErr(t, e, ErrConflict)
	// Durable operation key is shared, but presentation digest is domain
	// separated: one endpoint cannot replay a receipt from the other contract.
	cross := req
	cross.Operation = op(600, 4)
	_, e = repo.ApplyPresentation(ctx, s, cross)
	wantErr(t, e, ErrConflict)
	crossStructural := create
	crossStructural.Operation = op(604, 4)
	_, e = repo.Apply(ctx, s, crossStructural)
	wantErr(t, e, ErrConflict)
	// Structural and presentation operations share object versions and reserved IDs.
	stale := create.Changes[0]
	stale.Action = Updated
	stale.Expected = 1
	_, e = repo.Apply(ctx, s, StructuralRequest{Operation: op(605, 5), Changes: []StructuralChange{stale}})
	wantErr(t, e, ErrConflict)
	collision := create.Changes[0]
	collision.ID = line.ID
	_, e = repo.Apply(ctx, s, StructuralRequest{Operation: op(606, 5), Changes: []StructuralChange{collision}})
	wantErr(t, e, ErrConflict)
	move := stale
	move.Expected = 2
	move.Geometry.X = 10
	a, e = repo.Apply(ctx, other, StructuralRequest{Operation: op(607, 5), Changes: []StructuralChange{move}})
	wantErr(t, e, nil)
	if a.Seq != 6 {
		t.Fatal(a)
	}
	present, e = repo.ReadPresentation(ctx, s, b.ID, 1, 6)
	wantErr(t, e, nil)
	if present.Lines[0].Revision != 1 {
		t.Fatal("moving anchor mutated line")
	}
	// Actual endpoint update also increments its own revision and is idempotent.
	changedLine := line
	changedLine.To = Endpoint{Point: &Point{200, 40}}
	changedLine.Color = Mint
	update := PresentationRequest{Operation: op(608, 6), Changes: []PresentationChange{{Entity: LineEntity, Action: Updated, ID: line.ID, Expected: 1, Line: &changedLine}}}
	a, e = repo.ApplyPresentation(ctx, s, update)
	wantErr(t, e, nil)
	if a.Seq != 7 || a.Targets[0].Revision != 2 {
		t.Fatal(a)
	}
	present, e = repo.ReadPresentation(ctx, s, b.ID, 1, 7)
	wantErr(t, e, nil)
	if present.Lines[0].To.Point == nil || *present.Lines[0].To.Point != *changedLine.To.Point || present.Lines[0].Color != Mint {
		t.Fatal(present)
	}
	// DB guard rejects dangling tombstone, incorrect live anchor and label target.
	for _, sql := range []string{`UPDATE phara_board_objects SET deleted_at=now() WHERE board_id=$1::uuid AND id=$2::uuid`, `INSERT INTO phara_board_labels(board_id,object_id,label,color) VALUES($1::uuid,$2::uuid,'bad','sky')`} {
		id := shape
		if sql[0] == 'I' {
			id = testID(102)
		}
		if _, e := pool.Exec(ctx, sql, string(b.ID), string(id)); e == nil {
			t.Fatal("direct database guard accepted invalid write")
		}
	}
	// Actual same-board anchor guard for a live connector: group cannot be an
	// endpoint; a missing/foreign ID also fails without changing stored line.
	// Create an actually live object on a different board using its own member.
	if _, e = pool.Exec(ctx, `UPDATE phara_board_policy SET enabled=true,allow_view=true,allow_edit=true WHERE space_id=2`); e != nil {
		t.Fatal(e)
	}
	foreignScope := Scope{AccountID: 3, SpaceID: 2}
	foreignBoard, e := repo.Open(ctx, foreignScope)
	wantErr(t, e, nil)
	foreignObject := testID(620)
	foreignOp := op(621, 0)
	foreignOp.BoardID = foreignBoard.ID
	_, e = repo.Apply(ctx, foreignScope, StructuralRequest{Operation: foreignOp, Changes: []StructuralChange{{Action: Created, ID: foreignObject, Kind: Shape, Geometry: Geometry{Width: 10, Height: 10}}}})
	wantErr(t, e, nil)
	_, e = repo.ReadPresentation(ctx, foreignScope, b.ID, 1, 7)
	wantErr(t, e, ErrForbidden)
	foreignLine := changedLine
	foreignLine.From = Endpoint{Anchor: &Anchor{foreignObject, Right}}
	_, e = repo.ApplyPresentation(ctx, s, PresentationRequest{Operation: op(622, 7), Changes: []PresentationChange{{Entity: LineEntity, Action: Updated, ID: line.ID, Expected: 2, Line: &foreignLine}}})
	wantErr(t, e, ErrInvalid)
	if _, e = pool.Exec(ctx, `UPDATE phara_board_policy SET enabled=false WHERE space_id=2`); e != nil {
		t.Fatal(e)
	}
	for _, bad := range []ID{testID(102), testID(999), foreignObject} {
		if _, e := pool.Exec(ctx, `UPDATE phara_board_lines SET from_object=$3::uuid WHERE board_id=$1::uuid AND id=$2::uuid`, string(b.ID), string(line.ID), string(bad)); e == nil {
			t.Fatal("invalid direct live anchor accepted")
		}
	}
	del := PresentationRequest{Operation: op(609, 7), Changes: []PresentationChange{{Entity: ObjectEntity, Action: Deleted, ID: shape, Expected: 3}}}
	_, e = repo.ApplyPresentation(ctx, s, del)
	wantErr(t, e, ErrInvalid)
	// Force actual failure after label/line/object changes but before receipt target;
	// rollback must restore both live projections and board revision.
	if _, e = pool.Exec(ctx, `CREATE FUNCTION fixture_fail_presentation_target() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic presentation target failure'; END $$; CREATE TRIGGER fixture_fail_presentation_target BEFORE INSERT ON phara_board_operation_targets FOR EACH ROW WHEN(NEW.object_id='10000000-0000-4000-8000-00000000025b') EXECUTE FUNCTION fixture_fail_presentation_target();`); e != nil {
		t.Fatal(e)
	}
	del.Changes = append(del.Changes, PresentationChange{Entity: LineEntity, Action: Deleted, ID: line.ID, Expected: 2})
	a, e = repo.ApplyPresentation(ctx, s, del)
	if e == nil || !reflect.DeepEqual(a, StructuralAck{}) {
		t.Fatal("partial failed mutation acknowledged", a, e)
	}
	present, e = repo.ReadPresentation(ctx, s, b.ID, 1, 7)
	wantErr(t, e, nil)
	if len(present.Labels) != 1 || len(present.Lines) != 1 {
		t.Fatal("rollback lost projection")
	}
	if _, e = pool.Exec(ctx, `DROP TRIGGER fixture_fail_presentation_target ON phara_board_operation_targets`); e != nil {
		t.Fatal(e)
	}
	a, e = repo.ApplyPresentation(ctx, s, del)
	wantErr(t, e, nil)
	if a.Seq != 8 || a.Targets[0].Action != Deleted || a.Targets[1].Action != Deleted {
		t.Fatal(a)
	}
	again, e := repo.ApplyPresentation(ctx, s, del)
	wantErr(t, e, nil)
	if !reflect.DeepEqual(a, again) {
		t.Fatal("delete replay mismatch")
	}
	present, e = repo.ReadPresentation(ctx, s, b.ID, 1, 8)
	wantErr(t, e, nil)
	if len(present.Labels) != 0 || len(present.Lines) != 0 {
		t.Fatal("stale/dangling presentation survived")
	}
	var count int
	wantErr(t, pool.QueryRow(ctx, `SELECT count(*) FROM phara_board_objects WHERE board_id=$1::uuid AND id=$2::uuid AND deleted_at IS NULL`, string(b.ID), string(shape)).Scan(&count), nil)
	if count != 0 {
		t.Fatal("deleted object still live")
	}
	if _, e = pool.Exec(ctx, `UPDATE phara_board_lines SET deleted_at=NULL WHERE board_id=$1::uuid AND id=$2::uuid`, string(b.ID), string(line.ID)); e == nil {
		t.Fatal("direct tombstone resurrection")
	}
	wantErr(t, pool.QueryRow(ctx, `SELECT count(*) FROM phara_board_lines WHERE board_id=$1::uuid AND id=$2::uuid AND deleted_at IS NOT NULL AND revision=3`, string(b.ID), string(line.ID)).Scan(&count), nil)
	if count != 1 {
		t.Fatal("line tombstone not reserved")
	}
	_, e = repo.Apply(ctx, s, StructuralRequest{Operation: op(610, 8), Changes: []StructuralChange{collision}})
	wantErr(t, e, ErrConflict)
	recreate := req
	recreate.Operation = op(611, 8)
	validReplacement := changedLine
	validReplacement.From = Endpoint{Anchor: &Anchor{sticky, Right}}
	recreate.Changes = []PresentationChange{{Entity: LineEntity, Action: Created, ID: line.ID, Line: &validReplacement}}
	_, e = repo.ApplyPresentation(ctx, s, recreate)
	wantErr(t, e, ErrConflict)
	if _, e = pool.Exec(ctx, `UPDATE fixture_members SET role='reader' WHERE space_id=1 AND account_id=1`); e != nil {
		t.Fatal(e)
	}
	_, e = repo.ApplyPresentation(ctx, s, del)
	wantErr(t, e, ErrForbidden)
	if _, e = pool.Exec(ctx, `UPDATE fixture_members SET role='editor' WHERE space_id=1 AND account_id=1`); e != nil {
		t.Fatal(e)
	}
	t.Log("persisted labels/lines, same-version receipts, explicit deletion and rollback PASS")
}
