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
	// Seed one current native root text with a non-default existing color using
	// the canonical draft writer before runtime epoch activation (synthetic only).
	seedPage, e := repo.ReadSnapshot(ctx, s, SnapshotRequest{Limit: 1})
	wantErr(t, e, nil)
	seedBoard := seedPage.Board
	textID := testID(1190)
	seedRoot := StructuralRequest{Operation: OperationIdentity{Protocol: 1, BoardID: seedBoard.ID, Generation: seedBoard.Generation, BaseSeq: seedBoard.Revision, ClientID: testID(1191), OpID: testID(1192)}, Changes: []StructuralChange{{Action: Created, ID: textID, Kind: Text, Geometry: Geometry{X: 20, Y: 20, Width: 100, Height: 50}}, {Action: Created, ID: testID(1195), Kind: Frame, Geometry: Geometry{X: 200, Y: 200, Width: 120, Height: 100}}, {Action: Created, ID: testID(1194), Kind: Text, ParentID: testID(1195), Geometry: Geometry{X: 5, Y: 5, Width: 50, Height: 30}}}}
	seeded, e := repo.Apply(ctx, s, seedRoot)
	wantErr(t, e, nil)
	seedStyle := PresentationRequest{Operation: OperationIdentity{Protocol: 1, BoardID: seedBoard.ID, Generation: seedBoard.Generation, BaseSeq: seeded.Seq, ClientID: testID(1191), OpID: testID(1193)}, Changes: []PresentationChange{{Entity: LabelEntity, Action: Updated, ID: textID, Expected: 1, Label: &LabelStyle{ObjectID: textID, Label: "Existing literal", Color: Mint}}}}
	_, e = repo.ApplyPresentation(ctx, s, seedStyle)
	wantErr(t, e, nil)
	seedBlankRootDeleteFixtures(t, ctx, repo, s)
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
	// Root-only creation uses the same durable decision and exact current epoch,
	// but no existing object/ancestor is affected. Two peers with one base cannot
	// both create, even though their fresh root IDs differ.
	c.Connection = testID(1231)
	q = mustJoin(t, nextHub, c)
	makeRoot := func(a CollaborationAdmission, n int, base int64, kind Kind) StructuralRequest {
		return StructuralRequest{Operation: OperationIdentity{Protocol: 1, BoardID: b.ID, Generation: b.Generation, BaseSeq: base, ClientID: a.ClientID, OpID: testID(n)}, Changes: []StructuralChange{{Action: Created, ID: testID(n + 1), Kind: kind, Geometry: Geometry{X: 120, Y: 140, Width: 90, Height: 70}}}}
	}
	create := makeRoot(a, 1240, revision, Sticky)
	wrongActor := auth(a, p, 0)
	wrongActor.Connection = c.Connection
	_, e = nextBound.ApplyRootCreate(ctx, s, create, wrongActor)
	wantErr(t, e, ErrForbidden)
	// The existing participant's own transform must be released before root create.
	// Other users may still hold unrelated object leases; no global edit lock.
	a.Board.Revision = revision
	grant = mustAcquire(t, nextHub, a, p, 1, []ID{selected.ID}, objects)
	_, e = nextBound.ApplyRootCreate(ctx, s, create, auth(a, p, 0))
	wantErr(t, e, ErrConflict)
	wantErr(t, nextHub.Release(a, p, 2, grant.Fence), nil)

	_, e = repo.ApplyRootCreate(ctx, s, create, auth(a, p, 0))
	wantErr(t, e, ErrForbidden)
	_, e = bound.ApplyRootCreate(ctx, s, create, auth(a, p, 0))
	wantErr(t, e, ErrForbidden)
	_, e = nextBound.ApplyTransform(ctx, s, create, auth(a, p, 0))
	wantErr(t, e, ErrForbidden)
	nested := create
	nested.Changes = append([]StructuralChange(nil), create.Changes...)
	nested.Changes[0].ParentID = selected.ID
	_, e = nextBound.ApplyRootCreate(ctx, s, nested, auth(a, p, 0))
	wantErr(t, e, ErrInvalid)
	group := create
	group.Changes = append([]StructuralChange(nil), create.Changes...)
	group.Changes[0].Kind = Group
	_, e = nextBound.ApplyRootCreate(ctx, s, group, auth(a, p, 0))
	wantErr(t, e, ErrInvalid)
	collision := create
	collision.Changes = append([]StructuralChange(nil), create.Changes...)
	collision.Changes[0].ID = testID(103)
	_, e = nextBound.ApplyRootCreate(ctx, s, collision, auth(a, p, 0))
	wantErr(t, e, ErrConflict)
	coexist := makeRoot(c, 1250, revision, Shape)
	type creation struct {
		scope     Scope
		req       StructuralRequest
		admission TransformAdmission
		ack       StructuralAck
		e         error
	}
	results := make(chan creation, 2)
	start := make(chan struct{})
	for _, job := range []creation{{scope: s, req: create, admission: auth(a, p, 0)}, {scope: other, req: coexist, admission: auth(c, q, 0)}} {
		go func(j creation) {
			<-start
			j.ack, j.e = nextBound.ApplyRootCreate(ctx, j.scope, j.req, j.admission)
			results <- j
		}(job)
	}
	close(start)
	first, second := <-results, <-results
	if first.e != nil {
		first, second = second, first
	}
	wantErr(t, first.e, nil)
	wantErr(t, second.e, ErrConflict)
	if first.ack.Seq != revision+1 || len(first.ack.Targets) != 1 {
		t.Fatal(first.ack)
	}
	exact, e := nextBound.ApplyRootCreate(ctx, first.scope, first.req, first.admission)
	wantErr(t, e, nil)
	if !reflect.DeepEqual(exact, first.ack) {
		t.Fatal("root receipt changed")
	}
	second.req.Operation.BaseSeq = first.ack.Seq
	second.req.Operation.OpID = testID(1260)
	nextAck, e := nextBound.ApplyRootCreate(ctx, second.scope, second.req, second.admission)
	wantErr(t, e, nil)
	if nextAck.Seq != first.ack.Seq+1 {
		t.Fatal(nextAck)
	}
	exact, e = nextBound.ApplyRootCreate(ctx, first.scope, first.req, first.admission)
	wantErr(t, e, nil)
	if !reflect.DeepEqual(exact, first.ack) {
		t.Fatal("intervening root invalidated exact receipt")
	}
	_, e = pool.Exec(ctx, `UPDATE fixture_members SET role='reader' WHERE space_id=$1 AND account_id=$2`, first.scope.SpaceID, first.scope.AccountID)
	wantErr(t, e, nil)
	_, e = nextBound.ApplyRootCreate(ctx, first.scope, first.req, first.admission)
	wantErr(t, e, ErrForbidden)
	var roots int
	wantErr(t, pool.QueryRow(ctx, `SELECT count(*) FROM phara_board_objects WHERE board_id=$1::uuid AND id IN($2::uuid,$3::uuid) AND parent_id IS NULL AND revision=1 AND deleted_at IS NULL`, string(b.ID), string(first.req.Changes[0].ID), string(second.req.Changes[0].ID)).Scan(&roots), nil)
	if roots != 2 {
		t.Fatal("root creation not atomic", roots)
	}
	t.Log("actual bounded current epoch root creation: CAS contention, exact receipt, tombstone/ancestor/revoke denial PASS")
	// Literal root text CAS shares geometry lease and canonical receipt sequence.
	_, e = pool.Exec(ctx, `UPDATE fixture_members SET role='editor' WHERE space_id=$1 AND account_id=$2`, first.scope.SpaceID, first.scope.AccountID)
	wantErr(t, e, nil)
	var labelObjects []Object
	var nestedLabel ID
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
			labelObjects = append(labelObjects, o)
			if o.ID == testID(1194) && o.ParentID != "" && o.Kind == Text {
				nestedLabel = o.ID
			}
		}
		return nil
	}), nil)
	a.Board = b
	c.Board = b
	label := LiveRootLabelRequest{Operation: OperationIdentity{Protocol: 1, BoardID: b.ID, Generation: b.Generation, BaseSeq: b.Revision, ClientID: a.ClientID, OpID: testID(1270)}, ObjectID: textID, ExpectedRevision: 2, Label: "Literal <img> \nCAS"}
	_, e = nextBound.ApplyLiveRootLabel(ctx, s, label, auth(a, p, 0))
	wantErr(t, e, ErrConflict)
	labelGrant := mustAcquire(t, nextHub, a, p, 3, []ID{textID}, labelObjects)
	_, e = nextHub.Acquire(c, q, 1, []ID{textID}, labelObjects)
	wantErr(t, e, ErrConflict)
	// Force actual storage failure; no partial receipt/revision/content/style change.
	_, e = pool.Exec(ctx, `CREATE FUNCTION fixture_fail_live_label() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic label write failure'; END $$; CREATE TRIGGER fixture_fail_live_label BEFORE UPDATE ON phara_board_labels FOR EACH ROW EXECUTE FUNCTION fixture_fail_live_label();`)
	wantErr(t, e, nil)
	failed, e := nextBound.ApplyLiveRootLabel(ctx, s, label, auth(a, p, labelGrant.Fence))
	if e == nil || !reflect.DeepEqual(failed, StructuralAck{}) {
		t.Fatal("failed label write acknowledged")
	}
	var literal, color string
	var labelRev int64
	wantErr(t, pool.QueryRow(ctx, `SELECT l.label,l.color,o.revision FROM phara_board_labels l JOIN phara_board_objects o ON o.board_id=l.board_id AND o.id=l.object_id WHERE l.board_id=$1::uuid AND l.object_id=$2::uuid`, string(b.ID), string(textID)).Scan(&literal, &color, &labelRev), nil)
	if literal != "Existing literal" || color != "mint" || labelRev != 2 {
		t.Fatal("failed CAS altered existing label", literal, color, labelRev)
	}
	var failedRevision, failedReceipts int64
	wantErr(t, pool.QueryRow(ctx, `SELECT revision,(SELECT count(*) FROM phara_board_operations WHERE board_id=$1::uuid AND op_id=$2::uuid) FROM phara_visual_boards WHERE id=$1::uuid`, string(b.ID), string(label.Operation.OpID)).Scan(&failedRevision, &failedReceipts), nil)
	if failedRevision != b.Revision || failedReceipts != 0 {
		t.Fatal("failed label left revision/receipt", failedRevision, failedReceipts)
	}
	_, e = pool.Exec(ctx, `DROP TRIGGER fixture_fail_live_label ON phara_board_labels`)
	wantErr(t, e, nil)
	labelAck, e := nextBound.ApplyLiveRootLabel(ctx, s, label, auth(a, p, labelGrant.Fence))
	wantErr(t, e, nil)
	if labelAck.Seq != b.Revision+1 {
		t.Fatal(labelAck)
	}
	wantErr(t, nextHub.Release(a, p, 4, labelGrant.Fence), nil)
	labelReplay, e := nextBound.ApplyLiveRootLabel(ctx, s, label, auth(a, p, 0))
	wantErr(t, e, nil)
	if !reflect.DeepEqual(labelReplay, labelAck) {
		t.Fatal("label receipt mismatch")
	}
	changed := label
	changed.Label = "different"
	_, e = nextBound.ApplyLiveRootLabel(ctx, s, changed, auth(a, p, 0))
	wantErr(t, e, ErrConflict)
	staleLabel := label
	staleLabel.Operation.OpID = testID(1271)
	_, e = nextBound.ApplyLiveRootLabel(ctx, s, staleLabel, auth(a, p, 0))
	wantErr(t, e, ErrConflict)
	wantErr(t, pool.QueryRow(ctx, `SELECT l.label,l.color,o.revision FROM phara_board_labels l JOIN phara_board_objects o ON o.board_id=l.board_id AND o.id=l.object_id WHERE l.board_id=$1::uuid AND l.object_id=$2::uuid`, string(b.ID), string(textID)).Scan(&literal, &color, &labelRev), nil)
	if literal != label.Label || color != "mint" || labelRev != 3 {
		t.Fatal("literal CAS/color/revision mismatch", literal, color, labelRev)
	}
	shapeLabel := label
	shapeLabel.ObjectID = coexist.Changes[0].ID
	shapeLabel.ExpectedRevision = 1
	shapeLabel.Operation.OpID = testID(1272)
	shapeLabel.Operation.BaseSeq = labelAck.Seq
	_, e = nextBound.ApplyLiveRootLabel(ctx, s, shapeLabel, auth(a, p, 0))
	wantErr(t, e, ErrForbidden)
	if nestedLabel == "" {
		t.Fatal("missing nested native fixture")
	}
	nestedReq := shapeLabel
	nestedReq.ObjectID = nestedLabel
	nestedReq.Operation.OpID = testID(1273)
	for _, o := range labelObjects {
		if o.ID == nestedLabel {
			nestedReq.ExpectedRevision = o.Revision
		}
	}
	_, e = nextBound.ApplyLiveRootLabel(ctx, s, nestedReq, auth(a, p, 0))
	wantErr(t, e, ErrForbidden)
	_, e = pool.Exec(ctx, `UPDATE fixture_members SET role='reader' WHERE space_id=$1 AND account_id=$2`, s.SpaceID, s.AccountID)
	wantErr(t, e, nil)
	_, e = nextBound.ApplyLiveRootLabel(ctx, s, label, auth(a, p, 0))
	wantErr(t, e, ErrForbidden)
	t.Log("actual live root literal CAS: current lease, rollback, exact receipt, preserved color, nested/shape/revoked deny PASS")
	testHostedBlankRootDelete(t, ctx, pool, repo, nextBound, nextHub, s, other, a, c, p, q)

}
