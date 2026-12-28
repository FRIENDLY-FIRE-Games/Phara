package visualboard

import (
	"context"
	_ "embed"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"reflect"
	"testing"
	"time"
)

//go:embed sql/runtime_authority_schema_draft.sql
var runtimeAuthorityDraftSchema string

func testHostedRuntimeAuthority(t *testing.T, ctx context.Context, pool *pgxpool.Pool, repo *Repository, s, other Scope) {
	t.Helper()
	_, e := pool.Exec(ctx, runtimeAuthorityDraftSchema)
	wantErr(t, e, nil)
	authority, e := ClaimRuntimeAuthority(ctx, pool)
	wantErr(t, e, nil)
	if _, e = pool.Exec(ctx, `UPDATE phara_board_runtime_authority SET epoch=0 WHERE singleton`); e == nil {
		t.Fatal("epoch reset permitted")
	}
	var b Board
	var objects []Object
	var selected Object
	wantErr(t, pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var e error
		b, e = readBoard(ctx, tx, s.SpaceID, false)
		if e != nil {
			return e
		}
		m, e := readObjects(ctx, tx, b)
		if e != nil {
			return e
		}
		for _, o := range m {
			objects = append(objects, o)
			if o.ID == testID(602) {
				selected = o
			}
		}
		return nil
	}), nil)
	if selected.ID == "" {
		t.Fatal("expected live synthetic sticky")
	}
	hub, e := authority.Hub(b, time.Now)
	wantErr(t, e, nil)
	noncanonical, e := NewCollaboration(b, time.Now)
	wantErr(t, e, nil)
	_, e = repo.WithRuntimeCollaboration(noncanonical, authority)
	wantErr(t, e, ErrForbidden)
	canonical, e := authority.Hub(b, time.Now)
	wantErr(t, e, nil)
	if canonical != hub {
		t.Fatal("split board hub")
	}
	bound, e := repo.WithRuntimeCollaboration(hub, authority)
	wantErr(t, e, nil)
	admission := func(scope Scope, n int) CollaborationAdmission {
		return CollaborationAdmission{Board: b, Viewer: Viewer{AccountID: scope.AccountID, SpaceID: scope.SpaceID, Active: true, Human: true, Role: Editor}, Policy: Policy{Enabled: true, Allowed: View | Comment | Edit}, Session: testID(n), Connection: testID(n + 1), ClientID: testID(n + 2)}
	}
	a, c := admission(s, 1200), admission(other, 1210)
	p, q := mustJoin(t, hub, a), mustJoin(t, hub, c)
	grant := mustAcquire(t, hub, a, p, 1, []ID{selected.ID}, objects)
	_, e = hub.Acquire(c, q, 1, []ID{selected.ID}, objects)
	wantErr(t, e, ErrConflict)
	auth := func(a CollaborationAdmission, p, f uint64) TransformAdmission {
		return TransformAdmission{Session: a.Session, Connection: a.Connection, ClientID: a.ClientID, Participant: p, Fence: f}
	}
	req := StructuralRequest{Operation: OperationIdentity{Protocol: 1, BoardID: b.ID, Generation: b.Generation, BaseSeq: b.Revision, ClientID: a.ClientID, OpID: testID(1220)}, Changes: []StructuralChange{{Action: Updated, ID: selected.ID, Expected: selected.Revision, Kind: selected.Kind, ParentID: selected.ParentID, Geometry: selected.Geometry}}}
	req.Changes[0].Geometry.X += 2
	_, e = repo.Apply(ctx, s, req)
	wantErr(t, e, ErrForbidden)
	// The trigger also rejects a structural writer accidentally bypassing the Go decision boundary.
	if _, e = pool.Exec(ctx, `UPDATE phara_board_objects SET x=x+3 WHERE board_id=$1::uuid AND id=$2::uuid`, string(b.ID), string(selected.ID)); e == nil {
		t.Fatal("unfenced direct mutation permitted")
	}
	stale := req
	stale.Operation.OpID = testID(1221)
	stale.Operation.BaseSeq--
	_, e = bound.ApplyTransform(ctx, s, stale, auth(a, p, grant.Fence))
	wantErr(t, e, ErrConflict)
	ack, e := bound.ApplyTransform(ctx, s, req, auth(a, p, grant.Fence))
	wantErr(t, e, nil)
	replay, e := bound.ApplyTransform(ctx, s, req, auth(a, p, 0))
	wantErr(t, e, nil)
	if !reflect.DeepEqual(replay, ack) {
		t.Fatal("receipt changed")
	}
	_, e = repo.Apply(ctx, s, req)
	wantErr(t, e, ErrForbidden)
	_, e = pool.Exec(ctx, `UPDATE fixture_members SET role='reader' WHERE space_id=$1 AND account_id=$2`, s.SpaceID, s.AccountID)
	wantErr(t, e, nil)
	_, e = bound.ApplyTransform(ctx, s, req, auth(a, p, 0))
	wantErr(t, e, ErrForbidden)
	_, e = pool.Exec(ctx, `UPDATE fixture_members SET role='editor' WHERE space_id=$1 AND account_id=$2`, s.SpaceID, s.AccountID)
	wantErr(t, e, nil)
	// Real takeover must wait until the old transactions holding the shared
	// authority row lock decide. No clock-only lease or process-local assumption.
	tx, e := pool.Begin(ctx)
	wantErr(t, e, nil)
	defer tx.Rollback(context.Background())
	wantErr(t, bound.lockStructuralAuthority(ctx, tx), nil)
	var pid int
	wantErr(t, tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid), nil)
	type result struct {
		a *RuntimeAuthority
		e error
	}
	done := make(chan result, 1)
	go func() { next, e := ClaimRuntimeAuthority(ctx, pool); done <- result{next, e} }()
	deadline := time.Now().Add(time.Second)
	blocked := false
	for time.Now().Before(deadline) {
		var wait bool
		wantErr(t, pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid)))`, pid).Scan(&wait), nil)
		if wait {
			blocked = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !blocked {
		t.Fatal("epoch takeover did not wait for admitted transaction")
	}
	wantErr(t, tx.Commit(ctx), nil)
	var next result
	select {
	case next = <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("takeover timeout")
	}
	wantErr(t, next.e, nil)
	_, e = bound.ApplyTransform(ctx, s, req, auth(a, p, 0))
	wantErr(t, e, ErrForbidden)
	nextHub, e := next.a.Hub(b, time.Now)
	wantErr(t, e, nil)
	nextBound, e := repo.WithRuntimeCollaboration(nextHub, next.a)
	wantErr(t, e, nil)
	a.Connection = testID(1230)
	p = mustJoin(t, nextHub, a)
	replay, e = nextBound.ApplyTransform(ctx, s, req, auth(a, p, 0))
	wantErr(t, e, nil)
	if !reflect.DeepEqual(replay, ack) {
		t.Fatal("current epoch did not recover exact durable receipt")
	}
	var revision, count int64
	wantErr(t, pool.QueryRow(ctx, `SELECT revision,(SELECT count(*) FROM phara_board_operations WHERE board_id=$1::uuid AND generation=$2 AND op_id=$3::uuid) FROM phara_visual_boards WHERE id=$1::uuid`, string(b.ID), b.Generation, string(req.Operation.OpID)).Scan(&revision, &count), nil)
	if revision != ack.Seq || count != 1 {
		t.Fatal(revision, count, ack)
	}
	t.Log("actual global runtime epoch takeover/transaction fence, current role and exact receipt, unbound bypass denied PASS")
}
