package visualboard

import (
	"context"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestTeamTemplateTransferPlan(t *testing.T) {
	b := Board{ID: testID(1), SpaceID: 1, Schema: 1, Generation: 1, Revision: 3}
	layout := TeamTemplateLayout{Objects: []TeamTemplateObject{{Slot: 1, Kind: Frame, Geometry: Geometry{Width: 100, Height: 100}}, {Slot: 2, Parent: 1, Kind: Shape, Geometry: Geometry{X: 10, Y: 10, Width: 10, Height: 10}}, {Slot: 3, Parent: 1, Kind: Sticky, Geometry: Geometry{X: 50, Y: 10, Width: 10, Height: 10}}}, Labels: []TeamTemplateLabel{{Slot: 2, Label: "Shared", Color: Sky}}, Lines: []TeamTemplateLine{{From: 2, FromSide: Right, To: 3, ToSide: Left, Color: Slate, Arrow: true}}}
	q := TeamTemplateTransfer{SourceBoardID: testID(2), TemplateID: testID(3), SourceGeneration: 1, SourceRevision: 3, TeamID: 1, LayoutSHA256: strings.Repeat("a", 64), Operation: OperationIdentity{Protocol: 1, BoardID: b.ID, Generation: 1, BaseSeq: 3, ClientID: testID(4), OpID: testID(5)}, X: 300, Y: 400, FreshIDs: []ID{testID(6), testID(7), testID(8), testID(9)}, ShareIntoDestination: true}
	req, p, e := planTemplateTransfer(q, layout, true)
	wantErr(t, e, nil)
	if req.Changes[0].Geometry.X != 300 || req.Changes[1].ParentID != q.FreshIDs[0] || p.presentation.Labels[0].ObjectID != q.FreshIDs[1] || p.presentation.Lines[0].From.Anchor.ObjectID != q.FreshIDs[1] || p.presentation.Lines[0].To.Anchor.ObjectID != q.FreshIDs[2] {
		t.Fatal(req, p)
	}
	source, dest := Scope{1, 1}, Scope{1, 2}
	hash, e := teamTransferDigest(source, dest, q)
	wantErr(t, e, nil)
	q.X++
	other, e := teamTransferDigest(source, dest, q)
	wantErr(t, e, nil)
	if hash == other {
		t.Fatal("change not committed")
	}
	q.FreshIDs[3] = q.FreshIDs[1]
	_, _, e = planTemplateTransfer(q, layout, true)
	wantErr(t, e, ErrInvalid)
}
func testHostedTeamTransfer(t *testing.T, ctx context.Context, pool *pgxpool.Pool, repo *Repository, source Scope) {
	t.Helper()
	dest := Scope{AccountID: source.AccountID, SpaceID: 2}
	_, e := pool.Exec(ctx, `INSERT INTO fixture_members(space_id,account_id,role) VALUES(2,1,'editor'); UPDATE phara_board_policy SET enabled=true,allow_view=true,allow_edit=true WHERE space_id=2`)
	wantErr(t, e, nil)
	src, e := repo.ReadSnapshot(ctx, source, SnapshotRequest{Limit: 1})
	wantErr(t, e, nil)
	dst, e := repo.Open(ctx, dest)
	wantErr(t, e, nil)
	captured, e := repo.ReadTeamTemplate(ctx, source, src.Board.ID, src.Board.Generation, 1, testID(970))
	wantErr(t, e, nil)
	q := TeamTemplateTransfer{SourceBoardID: src.Board.ID, TemplateID: testID(970), SourceGeneration: src.Board.Generation, SourceRevision: src.Board.Revision, TeamID: 1, LayoutSHA256: captured.LayoutSHA256, Operation: OperationIdentity{Protocol: 1, BoardID: dst.ID, Generation: dst.Generation, BaseSeq: dst.Revision, ClientID: testID(980), OpID: testID(981)}, X: 300, Y: 400, FreshIDs: []ID{testID(982), testID(983), testID(984), testID(985)}, ShareIntoDestination: true}
	_, e = repo.ApplyTeamTemplateTransfer(ctx, source, Scope{AccountID: 3, SpaceID: 2}, q)
	wantErr(t, e, ErrForbidden)
	bad := q
	bad.LayoutSHA256 = strings.Repeat("a", 64)
	_, e = repo.ApplyTeamTemplateTransfer(ctx, source, dest, bad)
	wantErr(t, e, ErrConflict)
	bad = q
	bad.SourceRevision--
	_, e = repo.ApplyTeamTemplateTransfer(ctx, source, dest, bad)
	wantErr(t, e, ErrConflict)
	bad = q
	bad.Operation.BaseSeq++
	_, e = repo.ApplyTeamTemplateTransfer(ctx, source, dest, bad)
	wantErr(t, e, ErrConflict)
	bad = q
	bad.FreshIDs = append([]ID(nil), q.FreshIDs...)
	bad.FreshIDs[0] = testID(961)
	_, e = repo.ApplyTeamTemplateTransfer(ctx, source, dest, bad)
	wantErr(t, e, ErrConflict)
	// Real transaction has revoked source team grant but not yet committed.
	// The transfer must wait on the common parent row, then deny.
	holder, e := pool.Begin(ctx)
	wantErr(t, e, nil)
	defer holder.Rollback(ctx)
	var pid int
	wantErr(t, holder.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid), nil)
	_, e = holder.Exec(ctx, `SELECT id FROM phara_spaces WHERE id=1 FOR UPDATE`)
	wantErr(t, e, nil)
	_, e = holder.Exec(ctx, `DELETE FROM phara_space_teams WHERE space_id=1 AND team_id=1`)
	wantErr(t, e, nil)
	done := make(chan error, 1)
	go func() { _, e := repo.ApplyTeamTemplateTransfer(ctx, source, dest, q); done <- e }()
	blocked := false
	deadline := time.Now().Add(1500 * time.Millisecond)
	for time.Now().Before(deadline) {
		var waiting bool
		wantErr(t, pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE wait_event_type='Lock' AND $1=ANY(pg_blocking_pids(pid)))`, pid).Scan(&waiting), nil)
		if waiting {
			blocked = true
			break
		}
		select {
		case e := <-done:
			t.Fatalf("transfer did not wait: %v", e)
		default:
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !blocked {
		t.Fatal("source revoke lock not observed")
	}
	wantErr(t, holder.Commit(ctx), nil)
	wantErr(t, <-done, ErrForbidden)
	_, e = pool.Exec(ctx, `INSERT INTO phara_space_teams VALUES(1,1,'reader'); UPDATE fixture_members SET role='reader' WHERE space_id=2 AND account_id=1`)
	wantErr(t, e, nil)
	_, e = repo.ApplyTeamTemplateTransfer(ctx, source, dest, q)
	wantErr(t, e, ErrForbidden)
	_, e = pool.Exec(ctx, `UPDATE fixture_members SET role='editor' WHERE space_id=2 AND account_id=1; CREATE FUNCTION fixture_fail_transfer_arrow() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic transfer fault'; END $$; CREATE TRIGGER fixture_fail_transfer_arrow BEFORE INSERT ON phara_board_lines FOR EACH ROW EXECUTE FUNCTION fixture_fail_transfer_arrow()`)
	wantErr(t, e, nil)
	a, e := repo.ApplyTeamTemplateTransfer(ctx, source, dest, q)
	if e == nil || !reflect.DeepEqual(a, StructuralAck{}) {
		t.Fatal("partial failure acknowledged")
	}
	var rev, count int64
	e = pool.QueryRow(ctx, `SELECT revision,(SELECT count(*) FROM phara_board_operations WHERE board_id=$1::uuid AND op_id=$2::uuid) FROM phara_visual_boards WHERE id=$1::uuid`, string(dst.ID), string(q.Operation.OpID)).Scan(&rev, &count)
	wantErr(t, e, nil)
	if rev != dst.Revision || count != 0 {
		t.Fatal("rollback failed")
	}
	var residual int
	e = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM phara_board_objects WHERE board_id=$1::uuid AND id::text=ANY($2::text[]))+(SELECT count(*) FROM phara_board_labels WHERE board_id=$1::uuid AND object_id::text=ANY($2::text[]))+(SELECT count(*) FROM phara_board_lines WHERE board_id=$1::uuid AND id::text=ANY($2::text[]))`, string(dst.ID), []string{string(q.FreshIDs[0]), string(q.FreshIDs[1]), string(q.FreshIDs[2]), string(q.FreshIDs[3])}).Scan(&residual)
	wantErr(t, e, nil)
	if residual != 0 {
		t.Fatal("partial destination objects or presentation survived rollback")
	}

	_, e = pool.Exec(ctx, `DROP TRIGGER fixture_fail_transfer_arrow ON phara_board_lines; DROP FUNCTION fixture_fail_transfer_arrow()`)
	wantErr(t, e, nil)
	var wg sync.WaitGroup
	var acks [2]StructuralAck
	var errs [2]error
	for i := range acks {
		wg.Add(1)
		go func(i int) { defer wg.Done(); acks[i], errs[i] = repo.ApplyTeamTemplateTransfer(ctx, source, dest, q) }(i)
	}
	wg.Wait()
	for _, e := range errs {
		wantErr(t, e, nil)
	}
	if !reflect.DeepEqual(acks[0], acks[1]) || acks[0].Seq != dst.Revision+1 || len(acks[0].Targets) != 4 {
		t.Fatal(acks)
	}
	for i, target := range acks[0].Targets {
		if target.ID != q.FreshIDs[i] || target.Revision != 1 || target.Action != Created {
			t.Fatal(target)
		}
	}
	p, e := repo.ReadPresentation(ctx, dest, dst.ID, dst.Generation, dst.Revision+1)
	wantErr(t, e, nil)
	if len(p.Labels) != 3 || len(p.Lines) != 1 || p.Lines[0].From.Anchor == nil || p.Lines[0].From.Anchor.ObjectID != q.FreshIDs[1] || p.Lines[0].To.Anchor == nil || p.Lines[0].To.Anchor.ObjectID != q.FreshIDs[2] {
		t.Fatal(p)
	}
	srcAfter, e := repo.ReadSnapshot(ctx, source, SnapshotRequest{Limit: 1})
	wantErr(t, e, nil)
	if srcAfter.Board.Revision != src.Board.Revision {
		t.Fatal("source mutated")
	}
	bad = q
	bad.X++
	_, e = repo.ApplyTeamTemplateTransfer(ctx, source, dest, bad)
	wantErr(t, e, ErrConflict)
	_, e = pool.Exec(ctx, `DELETE FROM phara_team_members WHERE team_id=1 AND account_id=1`)
	wantErr(t, e, nil)
	_, e = repo.ApplyTeamTemplateTransfer(ctx, source, dest, q)
	wantErr(t, e, ErrForbidden)
	_, e = pool.Exec(ctx, `INSERT INTO phara_team_members VALUES(1,1); UPDATE fixture_members SET role='reader' WHERE space_id=2 AND account_id=1`)
	wantErr(t, e, nil)
	_, e = repo.ApplyTeamTemplateTransfer(ctx, source, dest, q)
	wantErr(t, e, ErrForbidden)
	_, e = pool.Exec(ctx, `UPDATE fixture_members SET role='editor' WHERE space_id=2 AND account_id=1; DELETE FROM phara_space_teams WHERE space_id=2 AND team_id=1`)
	wantErr(t, e, nil)
	_, e = repo.ApplyTeamTemplateTransfer(ctx, source, dest, q)
	wantErr(t, e, ErrForbidden)
	_, e = pool.Exec(ctx, `INSERT INTO phara_space_teams VALUES(2,1,'editor'); UPDATE phara_board_policy SET enabled=false WHERE space_id=2`)
	wantErr(t, e, nil)
}
