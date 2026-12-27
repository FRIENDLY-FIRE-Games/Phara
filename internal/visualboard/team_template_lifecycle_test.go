package visualboard

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestTeamTemplateWithdrawValidation(t *testing.T) {
	q := TeamTemplateWithdrawRequest{BoardID: testID(1), TemplateID: testID(2), Generation: 1, TeamID: 1, LayoutSHA256: strings.Repeat("a", 64), Confirm: true}
	wantErr(t, q.Validate(), nil)
	q.Confirm = false
	wantErr(t, q.Validate(), ErrInvalid)
	q.Confirm = true
	q.LayoutSHA256 = "bad"
	wantErr(t, q.Validate(), ErrInvalid)
}
func testHostedTeamTemplateLifecycle(t *testing.T, ctx context.Context, pool *pgxpool.Pool, repo *Repository, source Scope) {
	t.Helper()
	dest := Scope{AccountID: source.AccountID, SpaceID: 2}
	reader := Scope{AccountID: 2, SpaceID: 1}
	otherEditor := Scope{AccountID: 7, SpaceID: 1}
	src, e := repo.ReadSnapshot(ctx, source, SnapshotRequest{Limit: 1})
	wantErr(t, e, nil)
	b := src.Board
	list, e := repo.ListTeamTemplates(ctx, source, b.ID, b.Generation, 1)
	wantErr(t, e, nil)
	if len(list) != 2 || !list[0].CanWithdraw || !list[1].CanWithdraw || list[0].Meta.ID != testID(970) || list[1].Meta.ID != testID(971) {
		t.Fatal(list)
	}
	readerList, e := repo.ListTeamTemplates(ctx, reader, b.ID, b.Generation, 1)
	wantErr(t, e, nil)
	if len(readerList) != 2 || readerList[0].CanWithdraw || readerList[1].CanWithdraw {
		t.Fatal(readerList)
	}
	raw, e := json.Marshal(readerList)
	wantErr(t, e, nil)
	for _, secret := range []string{string(b.ID), string(testID(961)), string(testID(962)), "creatorId", "sourceBoard", "objects", "layout\":", "sourceFrame"} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("catalog leaked source metadata")
		}
	}
	_, e = repo.ListTeamTemplates(ctx, otherEditor, b.ID, b.Generation, 1)
	wantErr(t, e, ErrForbidden)
	_, e = repo.ListTeamTemplates(ctx, source, b.ID, b.Generation, 2)
	wantErr(t, e, ErrForbidden)
	_, e = repo.ListTeamTemplates(ctx, source, b.ID, b.Generation+1, 1)
	wantErr(t, e, ErrConflict)
	q := TeamTemplateWithdrawRequest{BoardID: b.ID, TemplateID: list[0].Meta.ID, Generation: b.Generation, TeamID: 1, LayoutSHA256: list[0].LayoutSHA256, Confirm: true}
	wantErr(t, repo.WithdrawTeamTemplate(ctx, reader, q), ErrForbidden)
	_, e = pool.Exec(ctx, `INSERT INTO phara_team_members VALUES(1,7)`)
	wantErr(t, e, nil)
	otherList, e := repo.ListTeamTemplates(ctx, otherEditor, b.ID, b.Generation, 1)
	wantErr(t, e, nil)
	if len(otherList) != 2 || otherList[0].CanWithdraw {
		t.Fatal(otherList)
	}
	wantErr(t, repo.WithdrawTeamTemplate(ctx, otherEditor, q), ErrForbidden)
	_, e = pool.Exec(ctx, `DELETE FROM phara_team_members WHERE team_id=1 AND account_id=7; UPDATE phara_board_policy SET enabled=true WHERE space_id=2`)
	wantErr(t, e, nil)
	dst, e := repo.Open(ctx, dest)
	wantErr(t, e, nil)
	bad := q
	bad.LayoutSHA256 = strings.Repeat("f", 64)
	wantErr(t, repo.WithdrawTeamTemplate(ctx, source, bad), ErrConflict)
	// A previous successfully transferred template can be withdrawn without
	// touching destination history. Accepted receipts remain stored, but are
	// no longer replayable through a withdrawn source.
	wantErr(t, repo.WithdrawTeamTemplate(ctx, source, q), nil)
	wantErr(t, repo.WithdrawTeamTemplate(ctx, source, q), nil)
	_, e = repo.ReadTeamTemplate(ctx, reader, b.ID, b.Generation, 1, q.TemplateID)
	wantErr(t, e, ErrForbidden)
	previous := TeamTemplateTransfer{SourceBoardID: b.ID, TemplateID: q.TemplateID, SourceGeneration: b.Generation, SourceRevision: b.Revision, TeamID: 1, LayoutSHA256: q.LayoutSHA256, Operation: OperationIdentity{Protocol: 1, BoardID: dst.ID, Generation: dst.Generation, BaseSeq: dst.Revision - 1, ClientID: testID(980), OpID: testID(981)}, X: 300, Y: 400, FreshIDs: []ID{testID(982), testID(983), testID(984), testID(985)}, ShareIntoDestination: true}
	_, e = repo.ApplyTeamTemplateTransfer(ctx, source, dest, previous)
	wantErr(t, e, ErrForbidden)
	original := TeamTemplateRequest{BoardID: b.ID, FrameID: testID(961), TemplateID: q.TemplateID, TeamID: 1, Generation: b.Generation, Revision: b.Revision, Name: "Workflow team starter", ShareNativeContent: true, IncludeText: true}
	_, e = repo.SaveTeamTemplate(ctx, source, original)
	wantErr(t, e, ErrForbidden)
	var history bool
	e = pool.QueryRow(ctx, `SELECT (SELECT count(*)=1 FROM phara_board_team_templates WHERE source_board_id=$1::uuid AND id=$2::uuid) AND (SELECT count(*)=1 FROM phara_board_team_template_withdrawals WHERE source_board_id=$1::uuid AND template_id=$2::uuid) AND (SELECT count(*)=1 FROM phara_board_operations WHERE board_id=$3::uuid AND op_id=$4::uuid) AND (SELECT count(*)=4 FROM phara_board_operation_targets t JOIN phara_board_operations o ON o.board_id=t.board_id AND o.seq=t.seq WHERE o.board_id=$3::uuid AND o.op_id=$4::uuid)`, string(b.ID), string(q.TemplateID), string(dst.ID), string(previous.Operation.OpID)).Scan(&history)
	wantErr(t, e, nil)
	if !history {
		t.Fatal("withdrawal deleted history")
	}
	list, e = repo.ListTeamTemplates(ctx, reader, b.ID, b.Generation, 1)
	wantErr(t, e, nil)
	if len(list) != 1 || list[0].Meta.ID != testID(971) {
		t.Fatal(list)
	}
	// Pause a genuine withdrawal INSERT after the repository acquired the
	// exclusive source board lock. The competing transfer must wait on it.
	second := q
	second.TemplateID = list[0].Meta.ID
	second.LayoutSHA256 = list[0].LayoutSHA256
	transfer := TeamTemplateTransfer{SourceBoardID: b.ID, TemplateID: second.TemplateID, SourceGeneration: b.Generation, SourceRevision: b.Revision, TeamID: 1, LayoutSHA256: second.LayoutSHA256, Operation: OperationIdentity{Protocol: 1, BoardID: dst.ID, Generation: dst.Generation, BaseSeq: dst.Revision, ClientID: testID(986), OpID: testID(987)}, X: 0, Y: 0, FreshIDs: []ID{testID(988), testID(989), testID(990), testID(991)}, ShareIntoDestination: true}
	_, e = pool.Exec(ctx, `CREATE FUNCTION fixture_wait_template_withdraw() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN PERFORM pg_advisory_xact_lock(764312998); RETURN NEW; END $$; CREATE TRIGGER fixture_wait_template_withdraw BEFORE INSERT ON phara_board_team_template_withdrawals FOR EACH ROW EXECUTE FUNCTION fixture_wait_template_withdraw()`)
	wantErr(t, e, nil)
	holder, e := pool.Begin(ctx)
	wantErr(t, e, nil)
	defer holder.Rollback(ctx)
	var pid int
	wantErr(t, holder.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid), nil)
	_, e = holder.Exec(ctx, `SELECT pg_advisory_xact_lock(764312998)`)
	wantErr(t, e, nil)
	withdrawal, insert := make(chan error, 1), make(chan error, 1)
	waitBlocked := func(blocker int, done <-chan error) int {
		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) {
			var blocked int
			e := pool.QueryRow(ctx, `SELECT COALESCE(min(pid),0) FROM pg_stat_activity WHERE wait_event_type='Lock' AND $1=ANY(pg_blocking_pids(pid))`, blocker).Scan(&blocked)
			wantErr(t, e, nil)
			if blocked > 0 {
				return blocked
			}
			select {
			case e := <-done:
				t.Fatalf("decision completed without lock: %v", e)
			default:
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("expected blocked decision not observed")
		return 0
	}
	go func() { withdrawal <- repo.WithdrawTeamTemplate(ctx, source, second) }()
	withdrawPID := waitBlocked(pid, withdrawal)
	go func() { _, e := repo.ApplyTeamTemplateTransfer(ctx, source, dest, transfer); insert <- e }()
	waitBlocked(withdrawPID, insert)
	wantErr(t, holder.Commit(ctx), nil)
	wantErr(t, <-withdrawal, nil)
	wantErr(t, <-insert, ErrForbidden)
	_, e = pool.Exec(ctx, `DROP TRIGGER fixture_wait_template_withdraw ON phara_board_team_template_withdrawals; DROP FUNCTION fixture_wait_template_withdraw()`)
	wantErr(t, e, nil)
	list, e = repo.ListTeamTemplates(ctx, source, b.ID, b.Generation, 1)
	wantErr(t, e, nil)
	if len(list) != 0 {
		t.Fatal(list)
	}
	after, e := repo.ReadSnapshot(ctx, dest, SnapshotRequest{Limit: 1})
	wantErr(t, e, nil)
	if after.Board.Revision != dst.Revision {
		t.Fatal("withdrawn template inserted")
	}
	afterSource, e := repo.ReadSnapshot(ctx, source, SnapshotRequest{Limit: 1})
	wantErr(t, e, nil)
	if afterSource.Board.Revision != b.Revision {
		t.Fatal("withdraw changed source board")
	}
	if _, e = pool.Exec(ctx, `DELETE FROM phara_board_team_template_withdrawals WHERE source_board_id=$1::uuid`, string(b.ID)); e == nil {
		t.Fatal("withdrawal marker mutable")
	}
	_, e = pool.Exec(ctx, `UPDATE fixture_members SET role='reader' WHERE space_id=1 AND account_id=1`)
	wantErr(t, e, nil)
	wantErr(t, repo.WithdrawTeamTemplate(ctx, source, q), ErrForbidden)
	_, e = pool.Exec(ctx, `UPDATE fixture_members SET role='editor' WHERE space_id=1 AND account_id=1; UPDATE phara_board_policy SET enabled=false WHERE space_id=2; DELETE FROM phara_team_members WHERE team_id=1 AND account_id=2`)
	wantErr(t, e, nil)
	_, e = repo.ListTeamTemplates(ctx, reader, b.ID, b.Generation, 1)
	wantErr(t, e, ErrForbidden)
	_, e = pool.Exec(ctx, `INSERT INTO phara_team_members VALUES(1,2)`)
	wantErr(t, e, nil)
}
