package visualboard

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func testHostedBoardPolicy(t *testing.T, ctx context.Context, pool *pgxpool.Pool, repo *Repository) {
	t.Helper()
	_, e := pool.Exec(ctx, `INSERT INTO phara_spaces VALUES(3); INSERT INTO fixture_members(space_id,account_id,role,can_manage) VALUES(3,1,'editor',true),(3,2,'reader',false),(3,5,'editor',true),(3,4,'',true)`)
	wantErr(t, e, nil)
	manager := Scope{AccountID: 1, SpaceID: 3}
	reader := Scope{AccountID: 2, SpaceID: 3}
	audit := func(context.Context, pgx.Tx, Scope, PolicyState, PolicyState) error { return nil }
	before, e := repo.ReadBoardPolicy(ctx, manager)
	wantErr(t, e, nil)
	if before.Revision != 0 || before.Enabled {
		t.Fatal(before)
	}
	enable := PolicyChange{ExpectedRevision: 0, Enabled: true, AllowView: true, AllowComment: true, Confirm: true}
	for _, denied := range []Scope{reader, {AccountID: 4, SpaceID: 3}, {AccountID: 5, SpaceID: 3}} {
		_, e = repo.ChangeBoardPolicy(ctx, denied, enable, audit)
		wantErr(t, e, ErrForbidden)
	}
	fail := errors.New("synthetic audit failure")
	_, e = repo.ChangeBoardPolicy(ctx, manager, enable, func(context.Context, pgx.Tx, Scope, PolicyState, PolicyState) error { return fail })
	wantErr(t, e, fail)
	var count int
	wantErr(t, pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM phara_board_policy WHERE space_id=3)+(SELECT count(*) FROM phara_visual_boards WHERE space_id=3)+(SELECT count(*) FROM phara_board_policy_history WHERE space_id=3)`).Scan(&count), nil)
	if count != 0 {
		t.Fatal("audit rollback left rows")
	}
	p, e := repo.ChangeBoardPolicy(ctx, manager, enable, audit)
	wantErr(t, e, nil)
	if p.Revision != 1 || !p.AllowComment || p.AllowEdit {
		t.Fatal(p)
	}
	_, e = repo.ChangeBoardPolicy(ctx, manager, enable, audit)
	wantErr(t, e, ErrConflict)
	page, e := repo.ReadSnapshot(ctx, reader, SnapshotRequest{Limit: 1})
	wantErr(t, e, nil)
	if !page.Access.CanComment || page.Access.CanEdit {
		t.Fatal(page)
	}
	b := page.Board
	req := StructuralRequest{Operation: OperationIdentity{Protocol: 1, BoardID: b.ID, Generation: b.Generation, BaseSeq: 0, ClientID: testID(1200), OpID: testID(1201)}, Changes: []StructuralChange{{Action: Created, ID: testID(1202), Kind: Shape, Geometry: Geometry{Width: 100, Height: 100}}}}
	_, e = repo.Apply(ctx, manager, req)
	wantErr(t, e, ErrForbidden)
	c := CommentRequest{BoardID: b.ID, Generation: b.Generation, OpID: testID(1203), ThreadID: testID(1204), Action: "create", Anchor: &CommentAnchor{Point: &CommentPoint{X: 1, Y: 1}}, Body: "Synthetic permitted comment"}
	_, e = repo.ApplyComment(ctx, reader, c)
	wantErr(t, e, nil)
	editable := PolicyChange{ExpectedRevision: 1, Enabled: true, AllowView: true, AllowEdit: true, Confirm: true}
	p, e = repo.ChangeBoardPolicy(ctx, manager, editable, audit)
	wantErr(t, e, nil)
	if p.Revision != 2 || p.AllowComment || !p.AllowEdit {
		t.Fatal(p)
	}
	_, e = repo.ApplyComment(ctx, reader, c)
	wantErr(t, e, ErrForbidden)
	_, e = repo.Apply(ctx, manager, req)
	wantErr(t, e, nil)
	// Pause an actual policy transaction after exclusive workspace lock and
	// policy mutation, before COMMIT. Competing structural operation must block
	// and observe revoked permissions after the decision.
	entered, release := make(chan int, 1), make(chan struct{})
	done := make(chan error, 1)
	disable := PolicyChange{ExpectedRevision: 2, Confirm: true}
	go func() {
		_, e := repo.ChangeBoardPolicy(ctx, manager, disable, func(ctx context.Context, tx pgx.Tx, _ Scope, _, _ PolicyState) error {
			var pid int
			if e := tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid); e != nil {
				return e
			}
			entered <- pid
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		done <- e
	}()
	var pid int
	select {
	case pid = <-entered:
	case e := <-done:
		t.Fatalf("policy did not reach audit fence: %v", e)
	case <-ctx.Done():
		t.Fatal("policy deadline")
	}
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	next := req
	next.Operation.BaseSeq = 1
	next.Operation.OpID = testID(1205)
	next.Changes = append([]StructuralChange(nil), req.Changes...)
	next.Changes[0].ID = testID(1206)
	decision := make(chan error, 1)
	go func() { _, e := repo.Apply(ctx, manager, next); decision <- e }()
	blocked := false
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		var waiting bool
		wantErr(t, pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE wait_event_type='Lock' AND $1=ANY(pg_blocking_pids(pid)))`, pid).Scan(&waiting), nil)
		if waiting {
			blocked = true
			break
		}
		select {
		case e := <-decision:
			t.Fatalf("write bypassed policy fence: %v", e)
		default:
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !blocked {
		t.Fatal("policy transaction fence not observed")
	}
	close(release)
	wantErr(t, <-done, nil)
	wantErr(t, <-decision, ErrForbidden)
	_, e = repo.ReadSnapshot(ctx, reader, SnapshotRequest{Limit: 1})
	wantErr(t, e, ErrForbidden)
	_, e = repo.Apply(ctx, manager, req)
	wantErr(t, e, ErrForbidden)
	var history, geometry int
	wantErr(t, pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM phara_board_policy_history WHERE space_id=3),(SELECT count(*) FROM phara_board_objects WHERE board_id=$1::uuid)`, string(b.ID)).Scan(&history, &geometry), nil)
	if history != 3 || geometry != 1 {
		t.Fatal("policy history or existing geometry lost", history, geometry)
	}
	if _, e = pool.Exec(ctx, `DELETE FROM phara_board_policy_history WHERE space_id=3`); e == nil {
		t.Fatal("mutable policy history")
	}
}
