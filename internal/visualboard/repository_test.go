package visualboard

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Only the test binary embeds the reviewed draft. The production migrator does
// not see it. No test creates a database or connects without the explicit host
// fixture opt-in.
//
//go:embed sql/schema_draft.sql
var repositoryDraftSchema string

//go:embed sql/presentation_schema_draft.sql
var presentationDraftSchema string

//go:embed sql/comment_schema_draft.sql
var commentDraftSchema string

//go:embed sql/version_schema_draft.sql
var versionDraftSchema string

//go:embed sql/team_template_schema_draft.sql
var teamTemplateDraftSchema string

//go:embed sql/team_template_withdrawal_schema_draft.sql
var teamTemplateWithdrawalDraftSchema string

//go:embed sql/policy_history_schema_draft.sql
var policyHistoryDraftSchema string

func TestStructuralRequestDigest(t *testing.T) {
	b := testBoard()
	req := StructuralRequest{Operation: OperationIdentity{Protocol: SchemaVersion, BoardID: b.ID, Generation: b.Generation, BaseSeq: 0, ClientID: testID(2), OpID: testID(3)}, Changes: []StructuralChange{{Action: Created, ID: testID(4), Kind: Frame, Geometry: Geometry{Width: 100, Height: 100}}}}
	hash, err := structuralDigest(req)
	wantErr(t, err, nil)
	again, err := structuralDigest(req)
	wantErr(t, err, nil)
	if hash != again {
		t.Fatal("same canonical request differs")
	}
	req.Changes[0].Geometry.X = 1
	changed, err := structuralDigest(req)
	wantErr(t, err, nil)
	if hash == changed {
		t.Fatal("changed geometry has same digest")
	}
	req.Changes[0].Kind = Reference
	_, err = structuralDigest(req)
	wantErr(t, err, ErrInvalid)
	req.Changes[0].Kind = Frame
	unsafe := req
	unsafe.Operation.Generation = MaxWireInteger + 1
	_, err = structuralDigest(unsafe)
	wantErr(t, err, ErrInvalid)
	unsafe = req
	unsafe.Operation.BaseSeq = MaxWireInteger + 1
	_, err = structuralDigest(unsafe)
	wantErr(t, err, ErrInvalid)
	unsafe = req
	unsafe.Changes = append([]StructuralChange(nil), req.Changes...)
	unsafe.Changes[0].Action = Updated
	unsafe.Changes[0].Expected = MaxWireInteger
	_, err = structuralDigest(unsafe)
	wantErr(t, err, ErrInvalid)
	req.Changes = append(req.Changes, req.Changes[0])
	_, err = structuralDigest(req)
	wantErr(t, err, ErrInvalid)
}

func TestRepositoryHostedDraft(t *testing.T) {
	dsn := os.Getenv("PHARA_BOARD_TEST_DSN")
	if dsn == "" {
		t.Skip("requires exact disposable hosted PostgreSQL draft fixture")
	}
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" {
		t.Fatal("hosted fixture only")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal("invalid fixture connection")
	}
	conn := cfg.ConnConfig
	if conn.Host != "127.0.0.1" || conn.Port != 55689 || conn.User != "phara" || conn.Password != "fixture" || !regexp.MustCompile(`^phara_visual_board_fixture_[0-9a-f]{12}$`).MatchString(conn.Database) || conn.TLSConfig != nil || len(conn.Fallbacks) != 0 {
		t.Fatal("refusing non-disposable fixture connection")
	}
	cfg.MaxConns = 4
	cfg.ConnConfig.RuntimeParams["search_path"] = "visualboard_repository_fixture,pg_catalog"
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var safe bool
	err = pool.QueryRow(ctx, `SELECT current_database()=$1 AND inet_server_addr()='127.0.0.1'::inet AND inet_server_port()=55689 AND to_regclass('public.phara_spaces') IS NULL AND to_regclass('public.phara_accounts') IS NULL AND EXISTS (SELECT 1 FROM pg_namespace WHERE nspname='visualboard_fixture') AND NOT EXISTS (SELECT 1 FROM pg_namespace WHERE nspname='visualboard_repository_fixture')`, conn.Database).Scan(&safe)
	if err != nil || !safe {
		t.Fatal("fixture database identity refused")
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE SCHEMA visualboard_repository_fixture`)
	exec(`CREATE TABLE phara_spaces(id bigint PRIMARY KEY);
        CREATE TABLE phara_accounts(id bigint PRIMARY KEY,active boolean NOT NULL,human boolean NOT NULL);
        CREATE TABLE fixture_members(space_id bigint REFERENCES phara_spaces(id),account_id bigint REFERENCES phara_accounts(id),role text NOT NULL,can_manage boolean NOT NULL DEFAULT false,service_scope integer NOT NULL DEFAULT 0,PRIMARY KEY(space_id,account_id));
        INSERT INTO phara_spaces VALUES(1),(2);
        INSERT INTO phara_accounts VALUES(1,true,true),(2,true,true),(3,true,true),(4,true,true),(5,true,false),(6,false,true),(7,true,true);
        INSERT INTO fixture_members VALUES(1,1,'editor',false,0),(1,2,'reader',false,0),(2,3,'editor',false,0),(1,4,'',true,0),(1,5,'editor',false,1),(1,6,'editor',false,0),(1,7,'editor',false,0);
        CREATE TABLE phara_teams(id bigint PRIMARY KEY);
        CREATE TABLE phara_team_members(team_id bigint REFERENCES phara_teams(id),account_id bigint REFERENCES phara_accounts(id),PRIMARY KEY(team_id,account_id));
        CREATE TABLE phara_space_teams(space_id bigint REFERENCES phara_spaces(id),team_id bigint REFERENCES phara_teams(id),role text NOT NULL,PRIMARY KEY(space_id,team_id));
        INSERT INTO phara_teams VALUES(1),(2);
        INSERT INTO phara_team_members VALUES(1,1),(1,2),(1,3),(1,5),(2,7);
        INSERT INTO phara_space_teams VALUES(1,1,'reader'),(1,2,'editor'),(2,1,'editor');`)
	exec(repositoryDraftSchema)
	exec(presentationDraftSchema)
	exec(commentDraftSchema)
	exec(versionDraftSchema)
	exec(teamTemplateDraftSchema)
	exec(teamTemplateWithdrawalDraftSchema)
	exec(policyHistoryDraftSchema)
	exec(`INSERT INTO phara_board_policy(space_id,enabled,allow_view,allow_comment,allow_edit) VALUES(1,true,true,true,true); INSERT INTO phara_board_policy(space_id) VALUES(2)`)
	// Synthetic authorizer derives access from DB under identity/space/member
	// locks. Production still must wire existing workspace rules, no test bypass.
	authorize := func(ctx context.Context, tx pgx.Tx, scope Scope) (Viewer, error) {
		v := Viewer{AccountID: scope.AccountID, SpaceID: scope.SpaceID}
		var role string
		var service int
		err := tx.QueryRow(ctx, `SELECT active,human FROM phara_accounts WHERE id=$1 FOR SHARE`, scope.AccountID).Scan(&v.Active, &v.Human)
		if errors.Is(err, pgx.ErrNoRows) {
			return Viewer{}, ErrForbidden
		}
		if err != nil {
			return Viewer{}, err
		}
		var space int64
		err = tx.QueryRow(ctx, `SELECT id FROM phara_spaces WHERE id=$1 FOR SHARE`, scope.SpaceID).Scan(&space)
		if errors.Is(err, pgx.ErrNoRows) {
			return Viewer{}, ErrForbidden
		}
		if err != nil {
			return Viewer{}, err
		}
		err = tx.QueryRow(ctx, `SELECT role,can_manage,service_scope FROM fixture_members WHERE space_id=$1 AND account_id=$2 FOR SHARE`, scope.SpaceID, scope.AccountID).Scan(&role, &v.CanManageSpace, &service)
		if errors.Is(err, pgx.ErrNoRows) {
			return Viewer{}, ErrForbidden
		}
		if err != nil {
			return Viewer{}, err
		}
		v.Role = Role(role)
		v.ServiceScope = Permission(service)
		return v, nil
	}
	repo, err := NewRepository(pool, authorize)
	wantErr(t, err, nil)
	for _, scope := range []Scope{{AccountID: 3, SpaceID: 2}, {AccountID: 4, SpaceID: 1}, {AccountID: 6, SpaceID: 1}, {AccountID: 2, SpaceID: 2}} {
		_, err = repo.Open(ctx, scope)
		wantErr(t, err, ErrForbidden)
	}
	var boardCount int
	wantErr(t, pool.QueryRow(ctx, `SELECT count(*) FROM phara_visual_boards`).Scan(&boardCount), nil)
	if boardCount != 0 {
		t.Fatal("denied first opens created board rows")
	}
	s := Scope{AccountID: 1, SpaceID: 1}
	other := Scope{AccountID: 7, SpaceID: 1}
	_, err = repo.ReadSnapshot(ctx, s, SnapshotRequest{Limit: 1})
	wantErr(t, err, ErrForbidden) // read must not lazily create a missing board
	wantErr(t, pool.QueryRow(ctx, `SELECT count(*) FROM phara_visual_boards`).Scan(&boardCount), nil)
	if boardCount != 0 {
		t.Fatal("snapshot read created a board")
	}
	b, err := repo.Open(ctx, s)
	wantErr(t, err, nil) // first authorized open must return its committed board, not the initial ErrNoRows
	wantErr(t, pool.QueryRow(ctx, `SELECT count(*) FROM phara_visual_boards WHERE space_id=1 AND id=$1::uuid`, string(b.ID)).Scan(&boardCount), nil)
	if boardCount != 1 || b.Generation != 1 || b.Revision != 0 {
		t.Fatal("first authorized open did not commit and return the new board")
	}
	same, err := repo.Open(ctx, other)
	wantErr(t, err, nil)
	if b != same || !b.ID.Valid() || b.Revision != 0 {
		t.Fatal("one stable initial board required")
	}
	if reader, err := repo.Open(ctx, Scope{AccountID: 2, SpaceID: 1}); err != nil || reader != b {
		t.Fatal("reader cannot open authorized board")
	}
	empty, err := repo.ReadSnapshot(ctx, Scope{AccountID: 2, SpaceID: 1}, SnapshotRequest{Limit: 1})
	wantErr(t, err, nil)
	if empty.Board != b || empty.Objects == nil || len(empty.Objects) != 0 || empty.Access.CanEdit || !empty.Access.CanComment {
		t.Fatal("wrong empty reader snapshot")
	}
	for _, denied := range []Scope{{AccountID: 3, SpaceID: 2}, {AccountID: 4, SpaceID: 1}, {AccountID: 6, SpaceID: 1}} {
		_, err = repo.ReadSnapshot(ctx, denied, SnapshotRequest{Limit: 1})
		wantErr(t, err, ErrForbidden)
	}

	request := func(op int, base int64, changes ...StructuralChange) StructuralRequest {
		return StructuralRequest{Operation: OperationIdentity{Protocol: SchemaVersion, BoardID: b.ID, Generation: b.Generation, BaseSeq: base, ClientID: testID(900), OpID: testID(op)}, Changes: changes}
	}
	frame := StructuralChange{Action: Created, ID: testID(101), Kind: Frame, Geometry: Geometry{Width: 100, Height: 100}}
	child := StructuralChange{Action: Created, ID: testID(102), Kind: Group, ParentID: frame.ID, Geometry: Geometry{Width: 20, Height: 20}}
	first := request(201, 0, child, frame) // child before parent exercises deferred FK
	ack, err := repo.Apply(ctx, s, first)
	wantErr(t, err, nil)
	if ack.Seq != 1 || len(ack.Targets) != 2 || ack.Targets[0].ID != child.ID || ack.Targets[1].ID != frame.ID {
		t.Fatalf("wrong first ack: %+v", ack)
	}
	firstPage, err := repo.ReadSnapshot(ctx, s, SnapshotRequest{Limit: 1})
	wantErr(t, err, nil)
	if firstPage.Board.Revision != 1 || len(firstPage.Objects) != 1 || firstPage.Objects[0].ID != frame.ID || firstPage.NextAfter != frame.ID || !firstPage.Access.CanEdit {
		t.Fatal("wrong first snapshot page")
	}
	cursor := SnapshotRequest{Limit: 1, BoardID: b.ID, Generation: b.Generation, Revision: firstPage.Board.Revision, After: firstPage.NextAfter}
	secondPage, err := repo.ReadSnapshot(ctx, s, cursor)
	wantErr(t, err, nil)
	if len(secondPage.Objects) != 1 || secondPage.Objects[0].ID != child.ID || secondPage.Objects[0].ParentID != frame.ID || secondPage.NextAfter != "" {
		t.Fatal("wrong pinned continuation")
	}
	foreign := cursor
	foreign.BoardID = testID(999)
	_, err = repo.ReadSnapshot(ctx, s, foreign)
	wantErr(t, err, ErrForbidden)
	unknown := cursor
	unknown.After = testID(998)
	_, err = repo.ReadSnapshot(ctx, s, unknown)
	wantErr(t, err, ErrConflict)

	retry, err := repo.Apply(ctx, s, first)
	wantErr(t, err, nil)
	if !reflect.DeepEqual(retry, ack) {
		t.Fatal("retry changed receipt")
	}
	different := first
	different.Changes = append([]StructuralChange(nil), first.Changes...)
	different.Changes[0].Geometry.X = 1
	_, err = repo.Apply(ctx, s, different)
	wantErr(t, err, ErrConflict)
	for _, scope := range []Scope{{AccountID: 2, SpaceID: 1}, {AccountID: 5, SpaceID: 1}, {AccountID: 4, SpaceID: 1}, {AccountID: 3, SpaceID: 2}} {
		_, err = repo.Apply(ctx, scope, first)
		wantErr(t, err, ErrForbidden)
	}
	move := child
	move.Action = Updated
	move.Expected = 1
	move.Geometry.X = 10
	updated, err := repo.Apply(ctx, s, request(202, 1, move))
	wantErr(t, err, nil)
	if updated.Seq != 2 || updated.Targets[0].Revision != 2 {
		t.Fatal("version not advanced")
	}
	_, err = repo.ReadSnapshot(ctx, s, cursor)
	wantErr(t, err, ErrConflict)
	refreshed, err := repo.ReadSnapshot(ctx, s, SnapshotRequest{Limit: 2})
	wantErr(t, err, nil)
	if refreshed.Board.Revision != 2 || len(refreshed.Objects) != 2 || refreshed.Objects[1].Revision != 2 || refreshed.Objects[1].Geometry.X != 10 {
		t.Fatal("fresh snapshot not authoritative")
	}

	_, err = repo.Apply(ctx, s, request(203, 1, move))
	wantErr(t, err, ErrConflict)
	retry, err = repo.Apply(ctx, s, first)
	wantErr(t, err, nil)
	if !reflect.DeepEqual(retry, ack) {
		t.Fatal("updated target changed accepted receipt")
	}
	fresh := StructuralChange{Action: Created, ID: testID(103), Kind: Shape, Geometry: Geometry{Width: 10, Height: 10}}
	next, err := repo.Apply(ctx, other, request(201, 1, fresh))
	wantErr(t, err, nil)
	if next.Seq != 3 {
		t.Fatal("independent actor and stale board seq should be allowed")
	}
	cycle := frame
	cycle.Action = Updated
	cycle.Expected = 1
	cycle.ParentID = child.ID
	_, err = repo.Apply(ctx, s, request(204, 3, cycle))
	wantErr(t, err, ErrInvalid)
	// Force a real DB fault after the operation header/sequence and object
	// write. No ack, object, receipt or sequence increment survives rollback.
	exec(`CREATE FUNCTION fixture_fail_target() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic target failure'; END $$;
          CREATE TRIGGER fixture_fail_target BEFORE INSERT ON phara_board_operation_targets FOR EACH ROW WHEN (NEW.object_id='10000000-0000-4000-8000-000000000068') EXECUTE FUNCTION fixture_fail_target();`)
	failed := fresh
	failed.ID = testID(104)
	noAck, err := repo.Apply(ctx, s, request(205, 3, failed))
	if err == nil || !reflect.DeepEqual(noAck, StructuralAck{}) {
		t.Fatal("failed transaction acknowledged")
	}
	var revision, receipts, objects int64
	err = pool.QueryRow(ctx, `SELECT revision,(SELECT count(*) FROM phara_board_operations),(SELECT count(*) FROM phara_board_objects) FROM phara_visual_boards WHERE space_id=1`).Scan(&revision, &receipts, &objects)
	wantErr(t, err, nil)
	if revision != 3 || receipts != 3 || objects != 3 {
		t.Fatalf("partial write survived: %d %d %d", revision, receipts, objects)
	}
	// Tombstone simulation only: create may not reuse a reserved historical ID.
	exec(`UPDATE phara_board_objects SET deleted_at=now() WHERE board_id=$1::uuid AND id=$2::uuid`, string(b.ID), string(fresh.ID))
	_, err = repo.Apply(ctx, s, request(206, 3, fresh))
	wantErr(t, err, ErrConflict)
	t.Run("persistent presentation", func(t *testing.T) { testHostedPresentation(t, ctx, pool, repo, b, s, other) })
	t.Run("transaction transform fence", func(t *testing.T) { testHostedTransformFence(t, ctx, pool, repo, b, s, other) })
	t.Run("live HTTP admission", func(t *testing.T) { testHostedLiveHTTP(t, ctx, pool, repo, b, s, other) })
	t.Run("persistent comments", func(t *testing.T) { testHostedComments(t, ctx, pool, repo, b, s, fresh.ID) })
	t.Run("persistent named versions", func(t *testing.T) { testHostedNamedVersions(t, ctx, pool, repo, b, s) })
	t.Run("text object authority", func(t *testing.T) { testHostedTextAdmission(t, ctx, pool, repo, b, s, fresh.ID) })
	t.Run("atomic native workflow template", func(t *testing.T) { testHostedWorkflowTemplate(t, ctx, pool, repo, s) })
	t.Run("team template capture and current team ACL", func(t *testing.T) { testHostedTeamTemplate(t, ctx, pool, repo, s) })
	t.Run("atomic cross-space team template transfer", func(t *testing.T) { testHostedTeamTransfer(t, ctx, pool, repo, s) })
	t.Run("team template catalog and withdrawal fence", func(t *testing.T) { testHostedTeamTemplateLifecycle(t, ctx, pool, repo, s) })
	t.Run("manager policy independent permissions and revocation fence", func(t *testing.T) { testHostedBoardPolicy(t, ctx, pool, repo) })
	exec(`UPDATE fixture_members SET role='reader' WHERE space_id=1 AND account_id=1`)
	_, err = repo.Apply(ctx, s, first)
	wantErr(t, err, ErrForbidden)
	readOnly, err := repo.ReadSnapshot(ctx, s, SnapshotRequest{Limit: 2})
	wantErr(t, err, nil)
	if readOnly.Access.CanEdit {
		t.Fatal("revoked edit permission remained in snapshot")
	}

	exec(`UPDATE fixture_members SET role='editor' WHERE space_id=1 AND account_id=1; UPDATE phara_accounts SET active=false WHERE id=1`)
	_, err = repo.Apply(ctx, s, first)
	wantErr(t, err, ErrForbidden)
	_, err = repo.ReadSnapshot(ctx, s, SnapshotRequest{Limit: 1})
	wantErr(t, err, ErrForbidden)

	exec(`UPDATE phara_accounts SET active=true WHERE id=1; UPDATE phara_board_policy SET enabled=false WHERE space_id=1`)
	_, err = repo.Apply(ctx, s, first)
	wantErr(t, err, ErrForbidden)
	_, err = repo.ReadSnapshot(ctx, s, SnapshotRequest{Limit: 1})
	wantErr(t, err, ErrForbidden)

	exec(`UPDATE phara_board_policy SET enabled=true WHERE space_id=1; UPDATE phara_visual_boards SET generation=2 WHERE space_id=1`)
	_, err = repo.ReadTeamTemplate(ctx, s, b.ID, b.Generation, 1, testID(970))
	wantErr(t, err, ErrConflict)
	_, err = repo.ReadTeamTemplate(ctx, s, b.ID, 2, 1, testID(970))
	wantErr(t, err, ErrForbidden)
	_, err = repo.ReadNamedVersion(ctx, s, b.ID, b.Generation, testID(350))
	wantErr(t, err, ErrConflict)
	priorVersion, err := repo.ReadNamedVersion(ctx, s, b.ID, 2, testID(350))
	wantErr(t, err, nil)
	if priorVersion.Meta.Generation != 1 || priorVersion.Snapshot.Board.Generation != 1 {
		t.Fatal("historic version generation changed")
	}
	_, err = repo.Apply(ctx, s, first)
	wantErr(t, err, ErrConflict)
	badRepo, err := NewRepository(pool, func(_ context.Context, _ pgx.Tx, scope Scope) (Viewer, error) {
		return Viewer{AccountID: scope.AccountID + 1, SpaceID: scope.SpaceID, Active: true, Human: true, Role: Editor}, nil
	})
	wantErr(t, err, nil)
	_, err = badRepo.Open(ctx, s)
	wantErr(t, err, ErrForbidden)
	t.Run("database runtime authority takeover and structural bypass fence", func(t *testing.T) { testHostedRuntimeAuthority(t, ctx, pool, repo, s, other) })
	fmt.Println("Visual board repository transaction/replay/ACL rollback PASS")
}
