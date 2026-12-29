package visualboard

import (
	"context"
	"errors"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func testHostedTransformFence(t *testing.T, ctx context.Context, pool *pgxpool.Pool, repo *Repository, base Board, s, other Scope) {
	t.Helper()
	var b Board
	var objects []Object
	readGraph := func() {
		t.Helper()
		e := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			var e error
			b, e = readBoard(ctx, tx, base.SpaceID, false)
			if e != nil {
				return e
			}
			m, e := readObjects(ctx, tx, b)
			if e != nil {
				return e
			}
			objects = nil
			for _, o := range m {
				objects = append(objects, o)
			}
			return nil
		})
		wantErr(t, e, nil)
	}
	readGraph()
	sticky := testID(602)
	var o Object
	for _, candidate := range objects {
		if candidate.ID == sticky {
			o = candidate
		}
	}
	if o.ID != sticky || b.Revision != 8 {
		t.Fatal("wrong isolated predecessor fixture")
	}
	var clock atomic.Int64
	clock.Store(time.Unix(1000, 0).UnixNano())
	hub, e := NewCollaboration(b, func() time.Time { return time.Unix(0, clock.Load()) })
	wantErr(t, e, nil)
	bound, e := repo.WithCollaboration(hub)
	wantErr(t, e, nil)
	admission := func(scope Scope, n int) CollaborationAdmission {
		return CollaborationAdmission{Board: b, Viewer: Viewer{AccountID: scope.AccountID, SpaceID: scope.SpaceID, Active: true, Human: true, Role: Editor}, Policy: Policy{Enabled: true, Allowed: View | Comment | Edit}, Session: testID(n), Connection: testID(n + 1), ClientID: testID(n + 2)}
	}
	a, c := admission(s, 700), admission(other, 710)
	p, q := mustJoin(t, hub, a), mustJoin(t, hub, c)
	grant := mustAcquire(t, hub, a, p, 1, []ID{sticky}, objects)
	auth := func(a CollaborationAdmission, p, fence uint64) TransformAdmission {
		return TransformAdmission{Session: a.Session, Connection: a.Connection, ClientID: a.ClientID, Participant: p, Fence: fence}
	}
	req := StructuralRequest{Operation: OperationIdentity{Protocol: 1, BoardID: b.ID, Generation: b.Generation, BaseSeq: b.Revision, ClientID: a.ClientID, OpID: testID(720)}, Changes: []StructuralChange{{Action: Updated, ID: sticky, Expected: o.Revision, Kind: o.Kind, ParentID: o.ParentID, Geometry: o.Geometry}}}
	req.Changes[0].Geometry.X += 5
	_, e = bound.Open(ctx, s)
	wantErr(t, e, ErrForbidden)
	_, e = bound.Apply(ctx, s, req)
	wantErr(t, e, ErrForbidden)
	_, e = bound.ApplyPresentation(ctx, s, PresentationRequest{})
	wantErr(t, e, ErrForbidden)
	wrong := auth(a, p, grant.Fence)
	wrong.Connection = c.Connection
	_, e = bound.ApplyTransform(ctx, s, req, wrong)
	wantErr(t, e, ErrForbidden)
	noLease := auth(a, p, 0)
	_, e = bound.ApplyTransform(ctx, s, req, noLease)
	wantErr(t, e, ErrConflict)
	// Block the ACTUAL COMMIT with a deferred constraint trigger. A callback-only
	// reservation would release before this trigger and allow an expired fence to
	// be reassigned while transaction outcome is undecided.
	if _, e = pool.Exec(ctx, `CREATE FUNCTION fixture_wait_transform_commit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN PERFORM pg_advisory_xact_lock(593028721); RETURN NULL; END $$; CREATE CONSTRAINT TRIGGER fixture_wait_transform_commit AFTER INSERT ON phara_board_operation_targets DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN(NEW.object_id='10000000-0000-4000-8000-00000000025a') EXECUTE FUNCTION fixture_wait_transform_commit();`); e != nil {
		t.Fatal(e)
	}
	holder, e := pool.Acquire(ctx)
	wantErr(t, e, nil)
	defer holder.Release()
	var holderPID int
	wantErr(t, holder.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&holderPID), nil)
	_, e = holder.Exec(ctx, `SELECT pg_advisory_lock(593028721)`)
	wantErr(t, e, nil)
	locked := true
	defer func() {
		if locked {
			_, _ = holder.Exec(context.Background(), `SELECT pg_advisory_unlock(593028721)`)
		}
	}()
	type result struct {
		ack StructuralAck
		err error
	}
	done := make(chan result, 1)
	go func() { ack, e := bound.ApplyTransform(ctx, s, req, auth(a, p, grant.Fence)); done <- result{ack, e} }()
	observed := false
	deadline := time.Now().Add(1800 * time.Millisecond)
	for time.Now().Before(deadline) {
		var waiting bool
		e = pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE wait_event_type='Lock' AND $1=ANY(pg_blocking_pids(pid)))`, holderPID).Scan(&waiting)
		if e != nil {
			t.Fatal(e)
		}
		if waiting {
			observed = true
			break
		}
		select {
		case r := <-done:
			t.Fatalf("transform returned before actual blocked commit: %+v", r)
		default:
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !observed {
		t.Fatal("did not observe blocked deferred commit")
	}
	clock.Add((TransformTTL + time.Second).Nanoseconds())
	type leaseResult struct {
		grant TransformGrant
		err   error
	}
	contender := make(chan leaseResult, 1)
	entered := make(chan struct{})
	go func() {
		close(entered)
		g, e := hub.Acquire(c, q, 1, []ID{sticky}, objects)
		contender <- leaseResult{g, e}
	}()
	<-entered
	select {
	case r := <-contender:
		t.Fatalf("lease reassigned before deferred transaction commit: %+v", r)
	case <-time.After(30 * time.Millisecond):
	}
	_, e = holder.Exec(ctx, `SELECT pg_advisory_unlock(593028721)`)
	wantErr(t, e, nil)
	locked = false
	var committed result
	select {
	case committed = <-done:
	case <-time.After(4 * time.Second):
		t.Fatal("transform outcome timeout")
	}
	wantErr(t, committed.err, nil)
	if committed.ack.Seq != b.Revision+1 {
		t.Fatal(committed.ack)
	}
	var next leaseResult
	select {
	case next = <-contender:
	case <-time.After(4 * time.Second):
		t.Fatal("contender remained blocked")
	}
	wantErr(t, next.err, nil)
	if next.grant.Fence <= grant.Fence {
		t.Fatal("fence reuse")
	}
	if _, e = pool.Exec(ctx, `DROP TRIGGER fixture_wait_transform_commit ON phara_board_operation_targets`); e != nil {
		t.Fatal(e)
	}
	// Committed exact receipt beats expired lease/current object version, but
	// still requires current verified participant and live workspace edit ACL.
	replay, e := bound.ApplyTransform(ctx, s, req, noLease)
	wantErr(t, e, nil)
	if !reflect.DeepEqual(replay, committed.ack) {
		t.Fatal("receipt changed")
	}
	hub.RevokeSession(a.Session)
	_, e = bound.ApplyTransform(ctx, s, req, noLease)
	wantErr(t, e, ErrForbidden)
	fresh := a
	fresh.Session = testID(730)
	fresh.Connection = testID(731)
	newParticipant := mustJoin(t, hub, fresh)
	replay, e = bound.ApplyTransform(ctx, s, req, auth(fresh, newParticipant, 0))
	wantErr(t, e, nil)
	if !reflect.DeepEqual(replay, committed.ack) {
		t.Fatal("fresh authorized connection cannot recover receipt")
	}
	readGraph()
	if b.Revision != 9 {
		t.Fatal("replay mutated sequence")
	}
	for _, candidate := range objects {
		if candidate.ID == sticky {
			o = candidate
		}
	}
	if o.Revision != 2 || o.Geometry.X != 105 {
		t.Fatal(o)
	}
	req2 := req
	req2.Operation.OpID = testID(732)
	req2.Operation.ClientID = c.ClientID
	req2.Operation.BaseSeq = b.Revision
	req2.Changes = append([]StructuralChange(nil), req.Changes...)
	req2.Changes[0].Expected = o.Revision
	req2.Changes[0].Geometry.X += 5
	// Force a deferred commit error after all operation writes; receipt and shape
	// must roll back, mutex release allows an exact retry under same living fence.
	if _, e = pool.Exec(ctx, `CREATE FUNCTION fixture_fail_transform_commit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic commit failure'; END $$; CREATE CONSTRAINT TRIGGER fixture_fail_transform_commit AFTER INSERT ON phara_board_operation_targets DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN(NEW.object_id='10000000-0000-4000-8000-00000000025a') EXECUTE FUNCTION fixture_fail_transform_commit();`); e != nil {
		t.Fatal(e)
	}
	failed, e := bound.ApplyTransform(ctx, other, req2, auth(c, q, next.grant.Fence))
	if e == nil || !reflect.DeepEqual(failed, StructuralAck{}) {
		t.Fatal("failed commit acknowledged")
	}
	readGraph()
	if b.Revision != 9 {
		t.Fatal("failed commit advanced board")
	}
	if _, e = pool.Exec(ctx, `DROP TRIGGER fixture_fail_transform_commit ON phara_board_operation_targets`); e != nil {
		t.Fatal(e)
	}
	last, e := bound.ApplyTransform(ctx, other, req2, auth(c, q, next.grant.Fence))
	wantErr(t, e, nil)
	if last.Seq != 10 {
		t.Fatal(last)
	}
	if _, e = pool.Exec(ctx, `UPDATE fixture_members SET role='reader' WHERE space_id=1 AND account_id=7`); e != nil {
		t.Fatal(e)
	}
	_, e = bound.ApplyTransform(ctx, other, req2, auth(c, q, 0))
	wantErr(t, e, ErrForbidden)
	if _, e = pool.Exec(ctx, `UPDATE fixture_members SET role='editor' WHERE space_id=1 AND account_id=7`); e != nil {
		t.Fatal(e)
	}
	t.Log("actual deferred commit fence, exact receipt precedence, rollback and revoke PASS")
}

func TestTransformAdmissionRequiresBoundRepository(t *testing.T) {
	r := &Repository{}
	_, e := r.ApplyTransform(context.Background(), Scope{}, StructuralRequest{}, TransformAdmission{})
	if !errors.Is(e, ErrForbidden) {
		t.Fatal(e)
	}
}
