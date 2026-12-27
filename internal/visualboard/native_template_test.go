package visualboard

import (
	"context"
	"reflect"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func workflowDraft(b Board, n int) WorkflowTemplateRequest {
	return WorkflowTemplateRequest{Operation: OperationIdentity{Protocol: 1, BoardID: b.ID, Generation: b.Generation, BaseSeq: b.Revision, ClientID: testID(950), OpID: testID(n)}, X: 600, Y: 100, FrameID: testID(n + 1), FirstID: testID(n + 2), SecondID: testID(n + 3), ArrowID: testID(n + 4)}
}

func TestWorkflowTemplatePlan(t *testing.T) {
	b := Board{ID: testID(1), SpaceID: 1, Schema: 1, Generation: 1, Revision: 3}
	q := workflowDraft(b, 960)
	req, p, e := workflowTemplate(q)
	wantErr(t, e, nil)
	objects := []Object{}
	for _, c := range req.Changes {
		objects = append(objects, Object{ID: c.ID, BoardID: b.ID, ParentID: c.ParentID, Kind: c.Kind, Revision: 1, Geometry: c.Geometry})
	}
	wantErr(t, ValidatePresentation(b, objects, p.presentation), nil)
	if len(objects) != 3 || len(p.presentation.Labels) != 3 || len(p.presentation.Lines) != 1 {
		t.Fatal("wrong native template")
	}
	digest, e := nativeTemplateDigest(req, p.presentation)
	wantErr(t, e, nil)
	ordinary, e := structuralDigest(req)
	wantErr(t, e, nil)
	if digest == ordinary {
		t.Fatal("template receipt confused with structural receipt")
	}
	q.X++
	req2, p2, e := workflowTemplate(q)
	wantErr(t, e, nil)
	different, e := nativeTemplateDigest(req2, p2.presentation)
	wantErr(t, e, nil)
	if different == digest {
		t.Fatal("placement not committed to receipt")
	}
	q.ArrowID = q.FirstID
	_, _, e = workflowTemplate(q)
	wantErr(t, e, ErrInvalid)
}

func testHostedWorkflowTemplate(t *testing.T, ctx context.Context, pool *pgxpool.Pool, repo *Repository, scope Scope) {
	t.Helper()
	page, e := repo.ReadSnapshot(ctx, scope, SnapshotRequest{Limit: 1})
	wantErr(t, e, nil)
	b := page.Board
	req := workflowDraft(b, 960)
	reader := Scope{AccountID: 2, SpaceID: scope.SpaceID}
	for _, denied := range []Scope{reader, {AccountID: 3, SpaceID: 2}, {AccountID: 5, SpaceID: 1}, {AccountID: 6, SpaceID: 1}} {
		_, e = repo.ApplyWorkflowTemplate(ctx, denied, req)
		wantErr(t, e, ErrForbidden)
	}
	staleGeneration := req
	staleGeneration.Operation.Generation++
	_, e = repo.ApplyWorkflowTemplate(ctx, scope, staleGeneration)
	wantErr(t, e, ErrConflict)
	prior := req
	prior.Operation.BaseSeq--
	_, e = repo.ApplyWorkflowTemplate(ctx, scope, prior)
	wantErr(t, e, ErrConflict)
	// Force failure after geometry and labels are inserted, before the arrow
	// and successful receipt. All writes including board sequence must roll back.
	_, e = pool.Exec(ctx, `CREATE FUNCTION fixture_fail_template_arrow() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic arrow fault'; END $$;
 CREATE TRIGGER fixture_fail_template_arrow BEFORE INSERT ON phara_board_lines FOR EACH ROW EXECUTE FUNCTION fixture_fail_template_arrow()`)
	wantErr(t, e, nil)
	noAck, e := repo.ApplyWorkflowTemplate(ctx, scope, req)
	if e == nil || !reflect.DeepEqual(noAck, StructuralAck{}) {
		t.Fatal("failed template acknowledged")
	}
	var seq, objects, labels, lines, receipts int64
	e = pool.QueryRow(ctx, `SELECT revision,
  (SELECT count(*) FROM phara_board_objects WHERE board_id=$1::uuid AND id::text=ANY($2::text[])),
  (SELECT count(*) FROM phara_board_labels WHERE board_id=$1::uuid AND object_id::text=ANY($2::text[])),
  (SELECT count(*) FROM phara_board_lines WHERE board_id=$1::uuid AND id=$3::uuid),
  (SELECT count(*) FROM phara_board_operations WHERE board_id=$1::uuid AND op_id=$4::uuid)
  FROM phara_visual_boards WHERE id=$1::uuid`, string(b.ID), []string{string(req.FrameID), string(req.FirstID), string(req.SecondID)}, string(req.ArrowID), string(req.Operation.OpID)).Scan(&seq, &objects, &labels, &lines, &receipts)
	wantErr(t, e, nil)
	if seq != b.Revision || objects+labels+lines+receipts != 0 {
		t.Fatal("partial template survived rollback", seq, objects, labels, lines, receipts)
	}
	_, e = pool.Exec(ctx, `DROP TRIGGER fixture_fail_template_arrow ON phara_board_lines; DROP FUNCTION fixture_fail_template_arrow()`)
	wantErr(t, e, nil)
	var wg sync.WaitGroup
	var acks [2]StructuralAck
	var errs [2]error
	for i := range acks {
		wg.Add(1)
		go func(i int) { defer wg.Done(); acks[i], errs[i] = repo.ApplyWorkflowTemplate(ctx, scope, req) }(i)
	}
	wg.Wait()
	for _, err := range errs {
		wantErr(t, err, nil)
	}
	if !reflect.DeepEqual(acks[0], acks[1]) || acks[0].Seq != b.Revision+1 || len(acks[0].Targets) != 4 || acks[0].Targets[3] != (TargetResult{ID: req.ArrowID, Revision: 1, Action: Created}) {
		t.Fatal(acks)
	}
	e = pool.QueryRow(ctx, `SELECT revision,
	 (SELECT count(*) FROM phara_board_objects WHERE board_id=$1::uuid AND id::text=ANY($2::text[]) AND revision=1 AND deleted_at IS NULL),
	 (SELECT count(*) FROM phara_board_labels WHERE board_id=$1::uuid AND object_id::text=ANY($2::text[])),
	 (SELECT count(*) FROM phara_board_lines WHERE board_id=$1::uuid AND id=$3::uuid AND deleted_at IS NULL),
	 (SELECT count(*) FROM phara_board_operations WHERE board_id=$1::uuid AND op_id=$4::uuid)
	 FROM phara_visual_boards WHERE id=$1::uuid`, string(b.ID), []string{string(req.FrameID), string(req.FirstID), string(req.SecondID)}, string(req.ArrowID), string(req.Operation.OpID)).Scan(&seq, &objects, &labels, &lines, &receipts)
	wantErr(t, e, nil)
	if seq != b.Revision+1 || objects != 3 || labels != 3 || lines != 1 || receipts != 1 {
		t.Fatal("wrong committed template counts", seq, objects, labels, lines, receipts)
	}
	current, e := repo.ReadPresentation(ctx, reader, b.ID, b.Generation, b.Revision+1)
	wantErr(t, e, nil)
	styles := map[ID]LabelStyle{}
	for _, l := range current.Labels {
		styles[l.ObjectID] = l
	}
	if styles[req.FirstID] != (LabelStyle{req.FirstID, "Start", Sky}) || styles[req.SecondID] != (LabelStyle{req.SecondID, "Finish", Mint}) || styles[req.FrameID] != (LabelStyle{req.FrameID, "Simple workflow", Slate}) {
		t.Fatal("styles absent")
	}
	found := false
	for _, l := range current.Lines {
		if l.ID == req.ArrowID {
			found = l.Revision == 1 && l.Arrow && l.From.Anchor != nil && *l.From.Anchor == (Anchor{req.FirstID, Right}) && l.To.Anchor != nil && *l.To.Anchor == (Anchor{req.SecondID, Left})
		}
	}
	if !found {
		t.Fatal("anchored arrow absent")
	}
	// Read exact persisted styles/lines through bounded pages, not the full
	// internal projection. Every continuation reauthorizes current scope.
	pq := PresentationPageRequest{BoardID: b.ID, Generation: b.Generation, Revision: b.Revision + 1, Kind: "labels", Limit: 1}
	seenLabels := map[ID]LabelStyle{}
	for i := 0; i < MaxObjects+1; i++ {
		page, e := repo.ReadPresentationPage(ctx, reader, pq)
		wantErr(t, e, nil)
		for _, l := range page.Labels {
			seenLabels[l.ObjectID] = l
		}
		if page.NextAfter == "" {
			break
		}
		pq.After = page.NextAfter
	}
	if seenLabels[req.FrameID] != styles[req.FrameID] || seenLabels[req.FirstID] != styles[req.FirstID] || seenLabels[req.SecondID] != styles[req.SecondID] {
		t.Fatal("paged styles absent")
	}
	pq.Kind = "lines"
	pq.After = ""
	seenLines := map[ID]VersionedLine{}
	for i := 0; i < MaxObjects+1; i++ {
		page, e := repo.ReadPresentationPage(ctx, reader, pq)
		wantErr(t, e, nil)
		for _, l := range page.Lines {
			seenLines[l.ID] = l
		}
		if page.NextAfter == "" {
			break
		}
		pq.After = page.NextAfter
	}
	if line := seenLines[req.ArrowID]; line.Revision != 1 || line.From.Anchor == nil || line.From.Anchor.ObjectID != req.FirstID {
		t.Fatal("paged line absent")
	}
	pq.After = testID(999)
	_, e = repo.ReadPresentationPage(ctx, reader, pq)
	wantErr(t, e, ErrConflict)
	pq.After = ""
	pq.Revision--
	_, e = repo.ReadPresentationPage(ctx, reader, pq)
	wantErr(t, e, ErrConflict)
	pq.Revision++
	_, e = repo.ReadPresentationPage(ctx, Scope{AccountID: 3, SpaceID: 2}, pq)
	wantErr(t, e, ErrForbidden)

	changed := req
	changed.X++
	_, e = repo.ApplyWorkflowTemplate(ctx, scope, changed)
	wantErr(t, e, ErrConflict)
	structural, _, e := workflowTemplate(req)
	wantErr(t, e, nil)
	_, e = repo.Apply(ctx, scope, structural)
	wantErr(t, e, ErrConflict)
	collide := req
	collide.Operation.OpID = testID(965)
	collide.Operation.BaseSeq++
	_, e = repo.ApplyWorkflowTemplate(ctx, scope, collide)
	wantErr(t, e, ErrConflict)
	_, e = repo.ApplyWorkflowTemplate(ctx, reader, req)
	wantErr(t, e, ErrForbidden)
	_, e = pool.Exec(ctx, `UPDATE fixture_members SET role='reader' WHERE space_id=$1 AND account_id=$2`, scope.SpaceID, scope.AccountID)
	wantErr(t, e, nil)
	_, e = repo.ApplyWorkflowTemplate(ctx, scope, req)
	wantErr(t, e, ErrForbidden)
	_, e = pool.Exec(ctx, `UPDATE fixture_members SET role='editor' WHERE space_id=$1 AND account_id=$2`, scope.SpaceID, scope.AccountID)
	wantErr(t, e, nil)
}
