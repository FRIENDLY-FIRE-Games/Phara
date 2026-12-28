package visualboard

import (
	"context"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"reflect"
	"testing"
	"time"
)

func seedBlankRootDeleteFixtures(t *testing.T, ctx context.Context, repo *Repository, s Scope) {
	t.Helper()
	page, e := repo.ReadSnapshot(ctx, s, SnapshotRequest{Limit: 1})
	wantErr(t, e, nil)
	b := page.Board
	op := func(n int, base int64) OperationIdentity {
		return OperationIdentity{Protocol: 1, BoardID: b.ID, Generation: b.Generation, BaseSeq: base, ClientID: testID(1314), OpID: testID(n)}
	}
	create := StructuralRequest{Operation: op(1315, b.Revision)}
	for _, n := range []int{1300, 1301, 1302, 1303, 1304, 1305, 1306} {
		kind := Shape
		if n == 1302 {
			kind = Sticky
		}
		if n == 1303 {
			kind = Frame
		}
		create.Changes = append(create.Changes, StructuralChange{Action: Created, ID: testID(n), Kind: kind, Geometry: Geometry{Width: 100, Height: 70}})
	}
	a, e := repo.Apply(ctx, s, create)
	wantErr(t, e, nil)
	line := func(n, target int) Line {
		return Line{ID: testID(n), From: Endpoint{Anchor: &Anchor{ObjectID: testID(target), Side: Right}}, To: Endpoint{Point: &Point{X: 200, Y: 200}}, Color: Slate, Arrow: true}
	}
	l1, l2 := line(1307, 1301), line(1308, 1304)
	a, e = repo.ApplyPresentation(ctx, s, PresentationRequest{Operation: op(1316, a.Seq), Changes: []PresentationChange{{Entity: LineEntity, Action: Created, ID: l1.ID, Line: &l1}, {Entity: LineEntity, Action: Created, ID: l2.ID, Line: &l2}}})
	wantErr(t, e, nil)
	a, e = repo.ApplyPresentation(ctx, s, PresentationRequest{Operation: op(1309, a.Seq), Changes: []PresentationChange{{Entity: LineEntity, Action: Deleted, ID: l2.ID, Expected: 1}}})
	wantErr(t, e, nil)
	_, e = repo.ApplyComment(ctx, s, CommentRequest{BoardID: b.ID, Generation: b.Generation, OpID: testID(1310), ThreadID: testID(1311), Action: "create", Anchor: &CommentAnchor{ObjectID: testID(1302)}, Body: "Synthetic anchored comment"})
	wantErr(t, e, nil)
	_, e = repo.SaveTeamTemplate(ctx, s, TeamTemplateRequest{BoardID: b.ID, FrameID: testID(1303), TemplateID: testID(1312), TeamID: 1, Generation: b.Generation, Revision: a.Seq, Name: "Synthetic empty template", ShareNativeContent: true})
	wantErr(t, e, nil)
}
func testHostedBlankRootDelete(t *testing.T, ctx context.Context, pool *pgxpool.Pool, repo, bound *Repository, hub *Collaboration, s, other Scope, a, c CollaborationAdmission, p, q uint64) {
	t.Helper()
	_, e := pool.Exec(ctx, `UPDATE fixture_members SET role='editor' WHERE space_id=$1 AND account_id=$2`, s.SpaceID, s.AccountID)
	wantErr(t, e, nil)
	var b Board
	var objects []Object
	current := map[ID]Object{}
	refresh := func() {
		t.Helper()
		wantErr(t, pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			var e error
			b, e = readBoard(ctx, tx, s.SpaceID, false)
			if e != nil {
				return e
			}
			current, e = readObjects(ctx, tx, b)
			if e != nil {
				return e
			}
			objects = nil
			for _, o := range current {
				objects = append(objects, o)
			}
			return nil
		}), nil)
		a.Board = b
		c.Board = b
	}
	refresh()
	auth := func(f uint64) TransformAdmission {
		return TransformAdmission{Session: a.Session, Connection: a.Connection, ClientID: a.ClientID, Participant: p, Fence: f}
	}
	cmd := func(n int, id ID) LiveRootDeleteRequest {
		return LiveRootDeleteRequest{Operation: OperationIdentity{Protocol: 1, BoardID: b.ID, Generation: b.Generation, BaseSeq: b.Revision, ClientID: a.ClientID, OpID: testID(n)}, ObjectID: id, ExpectedRevision: current[id].Revision, Confirm: true}
	}
	seq := uint64(5)
	var grant TransformGrant
	acquire := func(id ID) { seq++; grant = mustAcquire(t, hub, a, p, seq, []ID{id}, objects) }
	release := func() { seq++; wantErr(t, hub.Release(a, p, seq, grant.Fence), nil) }
	// Actual valid lease for every dependency. No false-positive denial from a
	// missing lease: label, live/historical lines, child, comment, source capture.
	initialRev := b.Revision
	historyBefore, e := repo.ReadNamedVersion(ctx, s, b.ID, b.Generation, testID(350))
	wantErr(t, e, nil)
	for i, id := range []ID{testID(1190), testID(1195), testID(1301), testID(1302), testID(1303), testID(1304)} {
		acquire(id)
		r := cmd(1320+i, id)
		_, e = bound.ApplyLiveRootDelete(ctx, s, r, auth(grant.Fence))
		wantErr(t, e, ErrConflict)
		release()
		refresh()
		if _, ok := current[id]; !ok || b.Revision != initialRev {
			t.Fatal("dependency deletion changed state", id, b.Revision)
		}
	}
	nested := cmd(1330, testID(1194))
	_, e = bound.ApplyLiveRootDelete(ctx, s, nested, auth(0))
	wantErr(t, e, ErrForbidden)
	// Current voting choice is a live dependency even when no durable links.
	_, e = hub.StartVoting(a, p, 1, []ID{testID(1305), testID(1301)}, objects)
	wantErr(t, e, nil)
	acquire(testID(1305))
	_, e = bound.ApplyLiveRootDelete(ctx, s, cmd(1331, testID(1305)), auth(grant.Fence))
	wantErr(t, e, ErrConflict)
	release()
	// Race an actual new comment anchor against an admitted delete. Comment
	// obtains exclusive board lock first; delete must wait then reject dependency.
	raceID := testID(1306)
	acquire(raceID)
	raceDelete := cmd(1332, raceID)
	_, e = pool.Exec(ctx, `CREATE FUNCTION fixture_wait_delete_comment() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN PERFORM pg_advisory_xact_lock(593028744); RETURN NEW; END $$; CREATE TRIGGER fixture_wait_delete_comment BEFORE INSERT ON phara_board_comment_threads FOR EACH ROW EXECUTE FUNCTION fixture_wait_delete_comment();`)
	wantErr(t, e, nil)
	holder, e := pool.Begin(ctx)
	wantErr(t, e, nil)
	defer holder.Rollback(context.Background())
	var pid int
	wantErr(t, holder.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid), nil)
	_, e = holder.Exec(ctx, `SELECT pg_advisory_xact_lock(593028744)`)
	wantErr(t, e, nil)
	commentDone, deleteDone := make(chan error, 1), make(chan error, 1)
	go func() {
		_, e := repo.ApplyComment(ctx, other, CommentRequest{BoardID: b.ID, Generation: b.Generation, OpID: testID(1333), ThreadID: testID(1334), Action: "create", Anchor: &CommentAnchor{ObjectID: raceID}, Body: "Synthetic competing anchor"})
		commentDone <- e
	}()
	blocked := func(blocker int, done <-chan error) int {
		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) {
			var wait int
			wantErr(t, pool.QueryRow(ctx, `SELECT COALESCE(min(pid),0) FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid))`, blocker).Scan(&wait), nil)
			if wait > 0 {
				return wait
			}
			select {
			case e := <-done:
				t.Fatalf("decision did not wait: %v", e)
			default:
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("expected actual DB lock")
		return 0
	}
	commentPID := blocked(pid, commentDone)
	raceAdmission := auth(grant.Fence)
	go func() { _, e := bound.ApplyLiveRootDelete(ctx, s, raceDelete, raceAdmission); deleteDone <- e }()
	blocked(commentPID, deleteDone)
	wantErr(t, holder.Commit(ctx), nil)
	wantErr(t, <-commentDone, nil)
	wantErr(t, <-deleteDone, ErrConflict)
	_, e = pool.Exec(ctx, `DROP TRIGGER fixture_wait_delete_comment ON phara_board_comment_threads`)
	wantErr(t, e, nil)
	release()
	refresh()
	if _, ok := current[raceID]; !ok || b.Revision != initialRev {
		t.Fatal("competing anchor was lost")
	}
	deleteID := testID(1300)
	r := cmd(1340, deleteID)
	unconfirmed := r
	unconfirmed.Confirm = false
	_, e = bound.ApplyLiveRootDelete(ctx, s, unconfirmed, auth(0))
	wantErr(t, e, ErrInvalid)
	_, e = bound.ApplyLiveRootDelete(ctx, s, r, auth(0))
	wantErr(t, e, ErrConflict)
	acquire(deleteID)
	stale := r
	stale.Operation.BaseSeq--
	stale.Operation.OpID = testID(1341)
	_, e = bound.ApplyLiveRootDelete(ctx, s, stale, auth(grant.Fence))
	wantErr(t, e, ErrConflict)
	_, e = pool.Exec(ctx, `CREATE FUNCTION fixture_fail_root_delete() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic tombstone failure'; END $$; CREATE TRIGGER fixture_fail_root_delete BEFORE UPDATE ON phara_board_objects FOR EACH ROW WHEN(NEW.deleted_at IS NOT NULL AND NEW.id='10000000-0000-4000-8000-000000000514') EXECUTE FUNCTION fixture_fail_root_delete();`)
	wantErr(t, e, nil)
	failed, e := bound.ApplyLiveRootDelete(ctx, s, r, auth(grant.Fence))
	if e == nil || !reflect.DeepEqual(failed, StructuralAck{}) {
		t.Fatal("failed delete acknowledged")
	}
	var live bool
	var count, revision int64
	wantErr(t, pool.QueryRow(ctx, `SELECT (SELECT deleted_at IS NULL AND revision=1 FROM phara_board_objects WHERE board_id=$1::uuid AND id=$2::uuid),(SELECT count(*) FROM phara_board_operations WHERE board_id=$1::uuid AND op_id=$3::uuid),revision FROM phara_visual_boards WHERE id=$1::uuid`, string(b.ID), string(deleteID), string(r.Operation.OpID)).Scan(&live, &count, &revision), nil)
	if !live || count != 0 || revision != initialRev {
		t.Fatal("failed delete mutated data", live, count, revision)
	}
	_, e = pool.Exec(ctx, `DROP TRIGGER fixture_fail_root_delete ON phara_board_objects`)
	wantErr(t, e, nil)
	ack, e := bound.ApplyLiveRootDelete(ctx, s, r, auth(grant.Fence))
	wantErr(t, e, nil)
	if ack.Seq != initialRev+1 || len(ack.Targets) != 1 || ack.Targets[0].Action != Deleted {
		t.Fatal(ack)
	}
	release()
	exact, e := bound.ApplyLiveRootDelete(ctx, s, r, auth(0))
	wantErr(t, e, nil)
	if !reflect.DeepEqual(exact, ack) {
		t.Fatal("delete receipt changed")
	}
	var tombstone bool
	wantErr(t, pool.QueryRow(ctx, `SELECT deleted_at IS NOT NULL AND revision=2 AND width=100 AND height=70 FROM phara_board_objects WHERE board_id=$1::uuid AND id=$2::uuid`, string(b.ID), string(deleteID)).Scan(&tombstone), nil)
	if !tombstone {
		t.Fatal("tombstone geometry/identity lost")
	}
	history, e := repo.ReadNamedVersion(ctx, s, b.ID, b.Generation, testID(350))
	wantErr(t, e, nil)
	if !reflect.DeepEqual(historyBefore, history) {
		t.Fatal("immutable existing named history changed")
	}

	recreate := StructuralRequest{Operation: OperationIdentity{Protocol: 1, BoardID: b.ID, Generation: b.Generation, BaseSeq: ack.Seq, ClientID: a.ClientID, OpID: testID(1342)}, Changes: []StructuralChange{{Action: Created, ID: deleteID, Kind: Shape, Geometry: Geometry{Width: 20, Height: 20}}}}
	_, e = bound.ApplyRootCreate(ctx, s, recreate, auth(0))
	wantErr(t, e, ErrConflict)
	_, e = pool.Exec(ctx, `UPDATE fixture_members SET role='reader' WHERE space_id=$1 AND account_id=$2`, s.SpaceID, s.AccountID)
	wantErr(t, e, nil)
	_, e = bound.ApplyLiveRootDelete(ctx, s, r, auth(0))
	wantErr(t, e, ErrForbidden)
	t.Log("actual blank root deletion: children/labels/lines/history/comment/template/vote denied, concurrent anchor fence, rollback/tombstone/replay/revoke PASS")
}
