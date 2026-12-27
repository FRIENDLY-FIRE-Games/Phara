package visualboard

import (
	"context"
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestDraftCommentValidation(t *testing.T) {
	q := CommentRequest{BoardID: testID(1), Generation: 1, OpID: testID(2), ThreadID: testID(3), Action: "create", Anchor: &CommentAnchor{Point: &CommentPoint{X: -20, Y: 50}}, Body: "<script>literal & text</script>\nПривет"}
	a, e := commentDigest(q)
	wantErr(t, e, nil)
	b, e := commentDigest(q)
	wantErr(t, e, nil)
	if a != b {
		t.Fatal("unstable comment digest")
	}
	for _, mutate := range []func(*CommentRequest){func(q *CommentRequest) { q.Body = strings.Repeat("x", 2001) }, func(q *CommentRequest) { q.Body = "  \n" }, func(q *CommentRequest) { q.Body = "a\x00b" }, func(q *CommentRequest) { q.Anchor = &CommentAnchor{Point: &CommentPoint{X: math.Inf(1)}} }, func(q *CommentRequest) { q.Anchor = &CommentAnchor{ObjectID: testID(5), Point: &CommentPoint{}} }, func(q *CommentRequest) { q.ExpectedRevision = 1 }, func(q *CommentRequest) { q.Action = "resolve" }, func(q *CommentRequest) { q.Generation = MaxWireInteger + 1 }} {
		bad := q
		mutate(&bad)
		wantErr(t, bad.Validate(), ErrInvalid)
	}
	q.Body = "different"
	changed, e := commentDigest(q)
	wantErr(t, e, nil)
	if changed == a {
		t.Fatal("changed request digest matched")
	}
}

func testHostedComments(t *testing.T, ctx context.Context, pool *pgxpool.Pool, repo *Repository, b Board, editor Scope, tombstone ID) {
	reader := Scope{AccountID: 2, SpaceID: 1}
	anchor := testID(320)
	current, err := repo.ReadSnapshot(ctx, editor, SnapshotRequest{Limit: 1})
	wantErr(t, err, nil)
	created, err := repo.Apply(ctx, editor, StructuralRequest{Operation: OperationIdentity{Protocol: 1, BoardID: b.ID, Generation: b.Generation, BaseSeq: current.Board.Revision, ClientID: testID(321), OpID: testID(322)}, Changes: []StructuralChange{{Action: Created, ID: anchor, Kind: Sticky, Geometry: Geometry{Width: 40, Height: 30}}}})
	wantErr(t, err, nil)
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := pool.Exec(ctx, sql, args...)
		wantErr(t, err, nil)
	}
	q := CommentRequest{BoardID: b.ID, Generation: b.Generation, OpID: testID(300), ThreadID: testID(301), Action: "create", Anchor: &CommentAnchor{ObjectID: anchor}, Body: "<script>literal</script>"}
	// Reader has Comment but no Edit. No structural sequence is consumed.
	var boardSeq int64
	wantErr(t, pool.QueryRow(ctx, `SELECT revision FROM phara_visual_boards WHERE id=$1::uuid`, string(b.ID)).Scan(&boardSeq), nil)
	type result struct {
		ack CommentReceipt
		err error
	}
	start := make(chan struct{})
	results := make(chan result, 2)
	for i := 0; i < 2; i++ {
		go func() { <-start; a, e := repo.ApplyComment(ctx, reader, q); results <- result{a, e} }()
	}
	close(start)
	first, second := <-results, <-results
	wantErr(t, first.err, nil)
	wantErr(t, second.err, nil)
	if first.ack != second.ack || first.ack.Seq != 1 || first.ack.Revision != 1 {
		t.Fatal("concurrent exact retry did not yield one receipt")
	}
	changed := q
	changed.Body = "changed"
	_, err = repo.ApplyComment(ctx, reader, changed)
	wantErr(t, err, ErrConflict)
	refused := q
	refused.OpID = testID(302)
	refused.ThreadID = testID(303)
	refused.Anchor = &CommentAnchor{ObjectID: tombstone}
	_, err = repo.ApplyComment(ctx, reader, refused)
	wantErr(t, err, ErrForbidden)
	for _, scope := range []Scope{{AccountID: 3, SpaceID: 2}, {AccountID: 2, SpaceID: 2}, {AccountID: 4, SpaceID: 1}, {AccountID: 5, SpaceID: 1}, {AccountID: 6, SpaceID: 1}} {
		_, err = repo.ApplyComment(ctx, scope, q)
		wantErr(t, err, ErrForbidden)
		_, err = repo.ReadComments(ctx, scope, b.ID, b.Generation, 0, "", "", 0, 10)
		wantErr(t, err, ErrForbidden)
	}
	reply := CommentRequest{BoardID: b.ID, Generation: b.Generation, OpID: testID(304), ThreadID: q.ThreadID, Action: "reply", ExpectedRevision: 1, Body: "second"}
	ack, err := repo.ApplyComment(ctx, editor, reply)
	wantErr(t, err, nil)
	if ack.Seq != 2 || ack.Revision != 2 {
		t.Fatal("reply revision")
	}
	reply.OpID = testID(305)
	_, err = repo.ApplyComment(ctx, reader, reply)
	wantErr(t, err, ErrConflict)
	page, err := repo.ReadComments(ctx, reader, b.ID, b.Generation, 0, q.ThreadID, "", 0, 1)
	wantErr(t, err, nil)
	if !page.More || page.Seq != 2 || len(page.Messages) != 1 || page.Messages[0].Body != q.Body || page.Messages[0].ActorID != reader.AccountID {
		t.Fatal("literal first message projection")
	}
	tail, err := repo.ReadComments(ctx, editor, b.ID, b.Generation, page.Seq, q.ThreadID, "", page.Messages[0].Seq, 1)
	wantErr(t, err, nil)
	if tail.More || len(tail.Messages) != 1 || tail.Messages[0].Body != "second" {
		t.Fatal("pinned thread pagination")
	}
	resolve := CommentRequest{BoardID: b.ID, Generation: b.Generation, OpID: testID(306), ThreadID: q.ThreadID, Action: "resolve", ExpectedRevision: 2}
	_, err = repo.ApplyComment(ctx, reader, resolve)
	wantErr(t, err, nil)
	_, err = repo.ReadComments(ctx, reader, b.ID, b.Generation, page.Seq, q.ThreadID, "", 1, 1)
	wantErr(t, err, ErrConflict)
	reply.OpID = testID(307)
	reply.ExpectedRevision = 3
	_, err = repo.ApplyComment(ctx, editor, reply)
	wantErr(t, err, ErrConflict)
	reopen := resolve
	reopen.OpID = testID(308)
	reopen.Action = "reopen"
	reopen.ExpectedRevision = 3
	_, err = repo.ApplyComment(ctx, editor, reopen)
	wantErr(t, err, nil)
	free := q
	free.OpID = testID(309)
	free.ThreadID = testID(310)
	free.Anchor = &CommentAnchor{Point: &CommentPoint{X: -20, Y: 50}}
	_, err = repo.ApplyComment(ctx, editor, free)
	wantErr(t, err, nil)
	// Different reader cannot resolve the editor's thread.
	foreignResolve := resolve
	foreignResolve.OpID = testID(311)
	foreignResolve.ThreadID = free.ThreadID
	foreignResolve.ExpectedRevision = 1
	_, err = repo.ApplyComment(ctx, reader, foreignResolve)
	wantErr(t, err, ErrForbidden)
	threads, err := repo.ReadComments(ctx, reader, b.ID, b.Generation, 0, "", "", 0, 1)
	wantErr(t, err, nil)
	if !threads.More || len(threads.Threads) != 1 || threads.Threads[0].Anchor.ObjectID != anchor || threads.Threads[0].Resolved || !threads.CanComment || !threads.Threads[0].CanResolve {
		t.Fatal("thread list anchor")
	}
	next, err := repo.ReadComments(ctx, reader, b.ID, b.Generation, threads.Seq, "", threads.Threads[0].ID, 0, 1)
	wantErr(t, err, nil)
	if len(next.Threads) != 1 || !reflect.DeepEqual(next.Threads[0].Anchor, free.Anchor) || next.Threads[0].CanResolve {
		t.Fatal("point anchor pagination")
	}
	deleted, err := repo.ApplyPresentation(ctx, editor, PresentationRequest{Operation: OperationIdentity{Protocol: 1, BoardID: b.ID, Generation: b.Generation, BaseSeq: created.Seq, ClientID: testID(321), OpID: testID(323)}, Changes: []PresentationChange{{Entity: ObjectEntity, Action: Deleted, ID: anchor, Expected: 1}}})
	wantErr(t, err, nil)
	if deleted.Seq != boardSeq+1 {
		t.Fatal("comment writes altered structural revision")
	}
	redacted, err := repo.ReadComments(ctx, reader, b.ID, b.Generation, 0, "", "", 0, 1)
	wantErr(t, err, nil)
	if redacted.Threads[0].Anchor != nil || !redacted.Threads[0].AnchorUnavailable {
		t.Fatal("tombstoned anchor leaked")
	}
	exec(`UPDATE phara_board_policy SET allow_comment=false WHERE space_id=1`)
	_, err = repo.ApplyComment(ctx, reader, q)
	wantErr(t, err, ErrForbidden)
	readonly, err := repo.ReadComments(ctx, reader, b.ID, b.Generation, 0, "", "", 0, 1)
	wantErr(t, err, nil)
	if readonly.CanComment || readonly.Threads[0].CanResolve {
		t.Fatal("revoked comment rights projected")
	}
	exec(`UPDATE phara_board_policy SET allow_comment=true WHERE space_id=1`)
	exec(`UPDATE phara_accounts SET active=false WHERE id=2`)
	_, err = repo.ApplyComment(ctx, reader, q)
	wantErr(t, err, ErrForbidden)
	_, err = repo.ReadComments(ctx, reader, b.ID, b.Generation, 0, "", "", 0, 1)
	wantErr(t, err, ErrForbidden)
	exec(`UPDATE phara_accounts SET active=true WHERE id=2`)
	// Database error after sequence/command/metadata staging is all-or-nothing.
	exec(`CREATE FUNCTION fixture_fail_comment() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic comment failure'; END $$; CREATE TRIGGER fixture_fail_comment BEFORE INSERT ON phara_board_comment_messages FOR EACH ROW WHEN(NEW.body='rollback fixture') EXECUTE FUNCTION fixture_fail_comment()`)
	failed := q
	failed.OpID = testID(312)
	failed.ThreadID = testID(313)
	failed.Body = "rollback fixture"
	failedAck, err := repo.ApplyComment(ctx, reader, failed)
	if err == nil || failedAck != (CommentReceipt{}) {
		t.Fatal("failed comment acknowledged")
	}
	exec(`DROP TRIGGER fixture_fail_comment ON phara_board_comment_messages`)
	_, err = repo.ReadComments(ctx, reader, b.ID, b.Generation, 0, failed.ThreadID, "", 0, 1)
	wantErr(t, err, ErrForbidden)
	var sameSeq, commands, messages int64
	wantErr(t, pool.QueryRow(ctx, `SELECT revision,(SELECT count(*) FROM phara_board_comment_commands),(SELECT count(*) FROM phara_board_comment_messages) FROM phara_visual_boards WHERE id=$1::uuid`, string(b.ID)).Scan(&sameSeq, &commands, &messages), nil)
	if sameSeq != boardSeq+1 || commands != 5 || messages != 3 {
		t.Fatalf("comment stream contaminated geometry or retries: %d %d %d", sameSeq, commands, messages)
	}
}
