package auth

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestWorkspaceRestorationReceiptCanonicalSubset(t *testing.T) {
	overview := fixtureSelection("overview", 11)
	doc := fixtureSelection("documents", 11)
	doc.documentID = 42
	folder := fixtureSelection("documents", 11)
	folder.folderID = 43
	task := fixtureSelection("tasks", 11)
	task.taskID = 44
	for _, v := range []struct {
		selection         workspaceRestorationSelection
		layout, canonical string
	}{
		{overview, "", `{"schema":1,"type":"workspace","view":"overview","spaceId":11}`},
		{doc, "", `{"schema":1,"type":"workspace","view":"documents","spaceId":11,"documentId":42}`},
		{folder, "", `{"schema":1,"type":"workspace","view":"documents","spaceId":11,"folderId":43}`},
		{task, "board", `{"schema":1,"type":"workspace","view":"tasks","spaceId":11,"tasks":{"layout":"board","cardId":44}}`},
	} {
		got, e := restorationReceiptDigest(v.selection, v.layout)
		if e != nil || got != sha256.Sum256([]byte(v.canonical)) {
			t.Fatal("canonical projection digest mismatch")
		}
	}
	for _, selection := range []workspaceRestorationSelection{fixtureSelection("system-console", 11), fixtureSelection("launcher", 11), {profileID: overview.profileID, tabID: overview.tabID, view: "documents", spaceID: 11, documentID: 1, folderID: 2}} {
		if _, e := restorationReceiptDigest(selection, ""); e == nil {
			t.Fatal("unsupported metadata accepted")
		}
	}
	for _, layout := range []string{"", "settings", "https://example.test", "arbitrary"} {
		if _, e := restorationReceiptDigest(task, layout); e == nil {
			t.Fatal("unsupported task layout accepted")
		}
	}
	if _, e := restorationReceiptDigest(overview, "board"); e == nil {
		t.Fatal("layout in overview accepted")
	}
	raw, e := json.Marshal(workspaceRestorationReceipt{})
	if e != nil || string(raw) != "{}" {
		t.Fatal("draft receipt serializable as public proof")
	}
}

func TestWorkspaceRestorationAuthorityDraftFixture(t *testing.T) {
	dsn := os.Getenv("PHARA_TEST_RESTORATION_AUTHORITY_DATABASE_URL")
	if os.Getenv("PHARA_TEST_RESTORATION_AUTHORITY_FIXTURE") != "1" || dsn == "" {
		t.Skip("requires own fresh migrated authority draft fixture")
	}
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil || config.ConnConfig.Host != "127.0.0.1" || config.ConnConfig.Database != "phara_restoration_authority_fixture" || config.ConnConfig.Port == 0 || config.ConnConfig.Port == 5432 || len(config.ConnConfig.Fallbacks) != 0 || config.ConnConfig.TLSConfig != nil {
		t.Fatal("expected dedicated non-default loopback authority fixture")
	}
	config.MaxConns = 4
	fixtureTimeout := 75 * time.Second
	if os.Getenv("PHARA_TEST_PRIVATE_LIVE_DPAPI") == "1" || os.Getenv("PHARA_TEST_PRIVATE_LIVE_ANDROID") == "1" {
		fixtureTimeout = 330 * time.Second
	}
	ctx, cancel := context.WithTimeout(t.Context(), fixtureTimeout)
	defer cancel()
	db, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var name, listen, cluster string
	var serverLoopback, clientLoopback bool
	var port uint16
	var count int64
	var schema int
	expectedCluster := os.Getenv("PHARA_TEST_RESTORATION_AUTHORITY_CLUSTER")
	if os.Getenv("GITHUB_ACTIONS") == "true" && (os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || !regexp.MustCompile(`^phara-cache-proof-[0-9a-f]{24}$`).MatchString(expectedCluster)) {
		t.Fatal("fixture guard: hosted cluster marker required")
	}
	if err = db.QueryRow(ctx, `SELECT current_database(),inet_server_addr()=inet '127.0.0.1',inet_client_addr()=inet '127.0.0.1',inet_server_port(),current_setting('listen_addresses'),current_setting('cluster_name'),(SELECT count(*) FROM phara_accounts),(SELECT max(version) FROM phara_schema_migrations)`).Scan(&name, &serverLoopback, &clientLoopback, &port, &listen, &cluster, &count, &schema); err != nil {
		t.Fatal("fixture guard: query/schema unavailable (redacted)")
	}
	if reason := workspaceAuthorityFixtureGuard(name, serverLoopback, clientLoopback, port, config.ConnConfig.Port, listen, cluster, expectedCluster, count, schema); reason != "" {
		t.Fatalf("fixture guard: %s", reason)
	}
	t.Log("fixture guard: exact database, actual loopback, empty migrated schema and expected cluster verified")

	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := db.Exec(ctx, sql, args...); e != nil {
			t.Fatalf("synthetic fixture operation failed: %v", e)
		}
	}
	exec(`INSERT INTO phara_accounts(email,is_first_admin,activated_at,totp_secret) VALUES
      ('admin@example.test',true,now(),''),('owner@example.test',false,now(),''),('reader@example.test',false,now(),''),('editor@example.test',false,now(),''),('outside@example.test',false,now(),''),('robot@service.phara.invalid',false,now(),'');
      INSERT INTO phara_teams(name) VALUES('Readers'),('Editors'),('Other');
      INSERT INTO phara_team_members(team_id,account_id) VALUES(1,3),(2,4),(3,5);
      INSERT INTO phara_spaces(name,owner_id) VALUES('One',2),('Two',2);
      INSERT INTO phara_space_domains(space_id,domain) VALUES(1,'example.test'),(2,'example.test');
      INSERT INTO phara_space_teams(space_id,team_id,role) VALUES(1,1,'reader'),(1,2,'editor'),(2,3,'editor');
      INSERT INTO phara_service_accounts(account_id,name) VALUES(6,'fixture robot');
      INSERT INTO phara_service_space_grants(space_id,account_id,role) VALUES(1,6,'editor');
      INSERT INTO phara_folders(space_id,name) VALUES(1,'One folder'),(2,'Two folder');
      INSERT INTO phara_documents(space_id,version) VALUES(1,1),(1,0),(1,0),(2,1);
      INSERT INTO phara_document_versions(document_id,version,title,body,author_id) VALUES
       (1,1,'fixture publication','{"type":"doc","content":[{"type":"paragraph"}]}',4),(4,1,'other publication','{"type":"doc","content":[{"type":"paragraph"}]}',5);
      INSERT INTO phara_document_drafts(document_id,author_id,base_version,revision,title,body) VALUES
       (2,4,0,1,'own draft','{"type":"doc","content":[{"type":"paragraph"}]}'),(3,2,0,1,'other draft','{"type":"doc","content":[{"type":"paragraph"}]}');
      INSERT INTO phara_task_spaces(space_id,code) VALUES(1,'ONE'),(2,'TWO');
      INSERT INTO phara_task_statuses(space_id,name,position,is_start) VALUES(1,'Todo',1,true),(2,'Todo',1,true);
      INSERT INTO phara_tasks(space_id,number,status_id,title,author_id) VALUES(1,1,1,'fixture task',4),(2,1,2,'other task',5);`)
	cookies := make([]string, 7)
	expiry := time.Now().UTC().Add(time.Hour).Truncate(time.Microsecond)
	for id := 1; id <= 6; id++ {
		token, hash := newToken()
		cookies[id] = token
		exec(`INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,mfa_verified) VALUES($1,$2,$3,$4)`, hash, id, expiry, id <= 2)
	}
	s := &Service{db: db, origin: restorationOrigin, secure: true, now: time.Now}
	overview := fixtureSelection("overview", 1)
	if _, e := s.enrollWorkspaceRestorationReceipt(restorationRequest(4, cookies[4]), overview, ""); !errors.Is(e, errRestorationUnavailable) {
		t.Fatal("draft could work without explicit draft SQL installation")
	}
	sql, err := os.ReadFile("testdata/workspace_restoration_authority_draft.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec(string(sql))
	runWorkspaceProofBridgeFixture(t, s, cookies[4], overview)
	runPrivateTaskSnapshotFixture(t, s, cookies)
	runPrivateDocumentSnapshotFixture(t, s, cookies)
	epoch := func() (string, int64) {
		t.Helper()
		var lineage string
		var value int64
		if e := db.QueryRow(ctx, `SELECT lineage::text,epoch FROM public.phara_workspace_acl_epoch_draft WHERE singleton`).Scan(&lineage, &value); e != nil {
			t.Fatal(e)
		}
		return lineage, value
	}
	bump := func(label, sql string, args ...any) {
		t.Helper()
		line, prior := epoch()
		exec(sql, args...)
		nextLine, next := epoch()
		if nextLine != line || next <= prior {
			t.Fatalf("ACL event did not advance epoch: %s", label)
		}
	}
	unchanged := func(label, sql string, args ...any) {
		t.Helper()
		line, prior := epoch()
		exec(sql, args...)
		nextLine, next := epoch()
		if nextLine != line || next != prior {
			t.Fatalf("non-ACL edit invalidated global epoch: %s", label)
		}
	}
	enroll := func(account int64, v workspaceRestorationSelection, layout string) workspaceRestorationReceipt {
		t.Helper()
		got, e := s.enrollWorkspaceRestorationReceipt(restorationRequest(account, cookies[account]), v, layout)
		if e != nil {
			t.Fatalf("expected receipt enrollment: %v", e)
		}
		return got
	}
	read := func(account int64, v workspaceRestorationSelection) workspaceRestorationReceipt {
		t.Helper()
		got, e := s.inspectWorkspaceRestorationReceipt(restorationRequest(account, cookies[account]), v)
		if e != nil {
			t.Fatalf("expected current receipt: %v", e)
		}
		return got
	}
	denied := func(account int64, v workspaceRestorationSelection) {
		t.Helper()
		got, e := s.inspectWorkspaceRestorationReceipt(restorationRequest(account, cookies[account]), v)
		if !errors.Is(e, errRestorationDenied) || got != (workspaceRestorationReceipt{}) {
			t.Fatal("stale/foreign receipt released evidence")
		}
	}
	admitDenied := func(account int64, v workspaceRestorationSelection) {
		t.Helper()
		if _, e := s.inspectWorkspaceRestoration(restorationRequest(account, cookies[account]), v); !errors.Is(e, errRestorationDenied) {
			t.Fatal("revoked object admitted")
		}
	}
	// Real selected-object receipt; no guest digest, read restores only exact
	// stored descriptor digest after current session/ACL/epoch revalidation.
	task := fixtureSelection("tasks", 1)
	task.taskID = 1
	taskRoot := fixtureSelection("tasks", 1)
	first := enroll(4, task, "board")
	restored := read(4, taskRoot)
	if restored.metadataDigest != first.metadataDigest || restored.admission.selection != task || !restored.expiresAt.Equal(expiry) {
		t.Fatal("digest/selection/actual expiry mismatch")
	}
	raw, e := json.Marshal(restored)
	if e != nil || string(raw) != "{}" {
		t.Fatal("draft receipt serialized")
	}
	denied(3, taskRoot)
	denied(4, overview)
	denied(4, task)
	wrong := taskRoot
	wrong.profileID = "00000000-0000-4000-8000-000000000033"
	denied(4, wrong)
	wrong = taskRoot
	wrong.tabID = "00000000-0000-4000-8000-000000000034"
	denied(4, wrong)
	for _, account := range []int64{1, 2, 5, 6} {
		if _, e = s.enrollWorkspaceRestorationReceipt(restorationRequest(account, cookies[account]), overview, ""); !errors.Is(e, errRestorationDenied) {
			t.Fatal("admin/owner/outsider/service without current content access enrolled")
		}
	}
	wrong = task
	wrong.taskID = 2
	if _, e = s.enrollWorkspaceRestorationReceipt(restorationRequest(4, cookies[4]), wrong, "board"); !errors.Is(e, errRestorationDenied) {
		t.Fatal("cross-space task enrolled")
	}
	// Actual revokes/rejoin across each ACL path; old receipts invalid even if
	// current role returns to exactly its old value.
	bump("team member revoke", `DELETE FROM phara_team_members WHERE team_id=2 AND account_id=4`)
	admitDenied(4, overview)
	denied(4, taskRoot)
	bump("team member rejoin", `INSERT INTO phara_team_members(team_id,account_id) VALUES(2,4)`)
	denied(4, taskRoot)
	enroll(4, task, "board")
	bump("role downgrade", `UPDATE phara_space_teams SET role='reader' WHERE space_id=1 AND team_id=2`)
	own := fixtureSelection("documents", 1)
	own.documentID = 2
	admitDenied(4, own)
	denied(4, taskRoot)
	bump("role upgrade", `UPDATE phara_space_teams SET role='editor' WHERE space_id=1 AND team_id=2`)
	enroll(4, own, "")
	bump("grant removal", `DELETE FROM phara_space_teams WHERE space_id=1 AND team_id=2`)
	admitDenied(4, overview)
	denied(4, fixtureSelection("documents", 1))
	bump("grant rejoin", `INSERT INTO phara_space_teams(space_id,team_id,role) VALUES(1,2,'editor')`)
	bump("domain removal", `DELETE FROM phara_space_domains WHERE space_id=1 AND domain='example.test'`)
	admitDenied(4, overview)
	bump("domain rejoin", `INSERT INTO phara_space_domains(space_id,domain) VALUES(1,'example.test')`)
	bump("domain update", `UPDATE phara_space_domains SET domain='other.test' WHERE space_id=1 AND domain='example.test'`)
	admitDenied(4, overview)
	bump("domain restore", `UPDATE phara_space_domains SET domain='example.test' WHERE space_id=1 AND domain='other.test'`)
	bump("account domain change", `UPDATE phara_accounts SET email='editor@other.test' WHERE id=4`)
	admitDenied(4, overview)
	bump("account domain restore", `UPDATE phara_accounts SET email='editor@example.test' WHERE id=4`)
	bump("space ownership", `UPDATE phara_spaces SET owner_id=4 WHERE id=1`)
	bump("space ownership restore", `UPDATE phara_spaces SET owner_id=2 WHERE id=1`)
	bump("service classification", `INSERT INTO phara_service_accounts(account_id,name) VALUES(4,'temporary fixture service')`)
	admitDenied(4, overview)
	bump("remove service classification", `DELETE FROM phara_service_accounts WHERE account_id=4`)
	bump("service grant update", `UPDATE phara_service_space_grants SET role='reader' WHERE space_id=1 AND account_id=6`)
	bump("service grant delete", `DELETE FROM phara_service_space_grants WHERE space_id=1 AND account_id=6`)
	bump("service grant insert", `INSERT INTO phara_service_space_grants(space_id,account_id,role) VALUES(1,6,'editor')`)
	bump("admin flag removal", `UPDATE phara_accounts SET is_first_admin=false WHERE id=1`)
	bump("admin flag restore", `UPDATE phara_accounts SET is_first_admin=true WHERE id=1`)
	bump("account insert", `INSERT INTO phara_accounts(email,activated_at,totp_secret) VALUES('temporary@example.test',now(),'')`)
	bump("account delete", `DELETE FROM phara_accounts WHERE email='temporary@example.test'`)
	bump("team insert", `INSERT INTO phara_teams(name) VALUES('Temporary')`)
	bump("team member insert", `INSERT INTO phara_team_members(team_id,account_id) SELECT id,5 FROM phara_teams WHERE name='Temporary'`)
	bump("team leader change", `UPDATE phara_team_members SET is_leader=true WHERE team_id=(SELECT id FROM phara_teams WHERE name='Temporary')`)
	bump("team cascade delete", `DELETE FROM phara_teams WHERE name='Temporary'`)
	bump("space insert", `INSERT INTO phara_spaces(name,owner_id) VALUES('Temporary space',2)`)
	bump("task space configure", `INSERT INTO phara_task_spaces(space_id,code) SELECT id,'TEMP' FROM phara_spaces WHERE name='Temporary space'`)
	bump("task space remove", `DELETE FROM phara_task_spaces WHERE code='TEMP'`)
	bump("space delete", `DELETE FROM phara_spaces WHERE name='Temporary space'`)
	// Folder/document publication, draft ownership and content-only autosave.
	folder := fixtureSelection("documents", 1)
	folder.folderID = 1
	enroll(4, folder, "")
	bump("folder move", `UPDATE phara_folders SET space_id=2 WHERE id=1`)
	admitDenied(4, folder)
	denied(4, fixtureSelection("documents", 1))
	bump("folder restore", `UPDATE phara_folders SET space_id=1 WHERE id=1`)
	bump("folder insert", `INSERT INTO phara_folders(space_id,name) VALUES(1,'Temporary folder')`)
	bump("folder parent change", `UPDATE phara_folders SET parent_id=1 WHERE name='Temporary folder'`)
	bump("folder parent document", `UPDATE phara_folders SET parent_id=NULL,parent_document_id=2 WHERE name='Temporary folder'`)
	var temporaryFolder int64
	if e = db.QueryRow(ctx, `SELECT id FROM phara_folders WHERE name='Temporary folder'`).Scan(&temporaryFolder); e != nil {
		t.Fatal(e)
	}
	chosenFolder := fixtureSelection("documents", 1)
	chosenFolder.folderID = temporaryFolder
	enroll(4, chosenFolder, "")
	bump("folder delete", `DELETE FROM phara_folders WHERE name='Temporary folder'`)
	admitDenied(4, chosenFolder)
	denied(4, fixtureSelection("documents", 1))
	published := fixtureSelection("documents", 1)
	published.documentID = 1
	enroll(3, published, "")
	unchanged("publication title", `UPDATE phara_document_versions SET title='renamed' WHERE document_id=1 AND version=1`)
	read(3, fixtureSelection("documents", 1))
	bump("unpublish", `UPDATE phara_documents SET version=0 WHERE id=1`)
	admitDenied(3, published)
	denied(3, fixtureSelection("documents", 1))
	bump("republish", `UPDATE phara_documents SET version=1 WHERE id=1`)
	bump("publication row delete", `DELETE FROM phara_document_versions WHERE document_id=1 AND version=1`)
	admitDenied(3, published)
	bump("publication row insert", `INSERT INTO phara_document_versions(document_id,version,title,body,author_id) VALUES(1,1,'fixture','{"type":"doc","content":[{"type":"paragraph"}]}',4)`)
	bump("document move across spaces", `UPDATE phara_documents SET space_id=2 WHERE id=1`)
	admitDenied(3, published)
	bump("document move back", `UPDATE phara_documents SET space_id=1 WHERE id=1`)
	bump("document folder change", `UPDATE phara_documents SET folder_id=1 WHERE id=1`)
	bump("document folder reset", `UPDATE phara_documents SET folder_id=NULL WHERE id=1`)
	bump("document parent change", `UPDATE phara_documents SET parent_document_id=2 WHERE id=1`)
	bump("document parent reset", `UPDATE phara_documents SET parent_document_id=NULL WHERE id=1`)
	bump("document insert", `INSERT INTO phara_documents(space_id) VALUES(1)`)
	bump("document delete", `DELETE FROM phara_documents WHERE id=(SELECT max(id) FROM phara_documents)`)
	enroll(4, own, "")
	unchanged("own draft autosave upsert", `INSERT INTO phara_document_drafts(document_id,author_id,base_version,revision,title,body) VALUES(2,4,0,2,'new title','{"type":"doc","content":[{"type":"paragraph"}]}') ON CONFLICT(document_id,author_id) DO UPDATE SET revision=excluded.revision,title=excluded.title,body=excluded.body`)
	read(4, fixtureSelection("documents", 1))
	bump("draft ownership transfer", `UPDATE phara_document_drafts SET author_id=2 WHERE document_id=2 AND author_id=4`)
	admitDenied(4, own)
	bump("draft ownership return", `UPDATE phara_document_drafts SET author_id=4 WHERE document_id=2 AND author_id=2`)
	bump("draft delete", `DELETE FROM phara_document_drafts WHERE document_id=2 AND author_id=4`)
	admitDenied(4, own)
	bump("draft insert", `INSERT INTO phara_document_drafts(document_id,author_id,base_version,revision,title,body) VALUES(2,4,0,1,'own draft','{"type":"doc","content":[{"type":"paragraph"}]}')`)
	bump("draft mode transition", `UPDATE phara_documents SET mode='collaborative',generation=generation+1 WHERE id=2`)
	admitDenied(4, own)
	bump("draft mode restore", `UPDATE phara_documents SET mode='manual',generation=generation+1 WHERE id=2`)
	bump("retained draft insert", `INSERT INTO phara_retained_document_drafts(document_id,author_id,generation,title,body) VALUES(2,4,1,'retained','{"type":"doc","content":[{"type":"paragraph"}]}')`)
	bump("retained draft generation", `UPDATE phara_retained_document_drafts SET generation=2 WHERE document_id=2 AND author_id=4`)
	bump("retained draft truncate", `TRUNCATE public.phara_retained_document_drafts`)
	// Task/status/view visibility and moves, no innocuous title edit bump.
	enroll(4, task, "board")
	unchanged("task title", `UPDATE phara_tasks SET title='renamed' WHERE id=1`)
	read(4, taskRoot)
	bump("task status insert", `INSERT INTO phara_task_statuses(space_id,name,position) VALUES(1,'Other status',2)`)
	bump("task status move", `UPDATE phara_tasks SET status_id=(SELECT id FROM phara_task_statuses WHERE space_id=1 AND name='Other status') WHERE id=1`)
	denied(4, taskRoot)
	bump("task status return", `UPDATE phara_tasks SET status_id=1 WHERE id=1`)
	bump("status archive", `UPDATE phara_task_statuses SET archived_at=now(),position=NULL WHERE space_id=1 AND name='Other status'`)
	bump("status delete", `DELETE FROM phara_task_statuses WHERE space_id=1 AND name='Other status'`)
	bump("task across spaces", `UPDATE phara_tasks SET space_id=2,number=2,status_id=2 WHERE id=1`)
	admitDenied(4, task)
	bump("task across spaces back", `UPDATE phara_tasks SET space_id=1,number=1,status_id=1 WHERE id=1`)
	bump("task archive", `UPDATE phara_tasks SET archived=true WHERE id=1`)
	bump("task restore", `UPDATE phara_tasks SET archived=false WHERE id=1`)
	bump("task insert", `INSERT INTO phara_tasks(space_id,number,status_id,title,author_id) VALUES(1,99,1,'Temporary task',4)`)
	var tempTask int64
	if e = db.QueryRow(ctx, `SELECT id FROM phara_tasks WHERE space_id=1 AND number=99`).Scan(&tempTask); e != nil {
		t.Fatal(e)
	}
	bump("task parent move", `UPDATE phara_tasks SET kind='subtask',parent_id=$1 WHERE id=1`, tempTask)
	bump("task parent reset", `UPDATE phara_tasks SET kind='task',parent_id=NULL WHERE id=1`)
	bump("task assignee update", `UPDATE phara_tasks SET assignee_id=3 WHERE id=1`)
	bump("task assignee reset", `UPDATE phara_tasks SET assignee_id=NULL WHERE id=1`)
	chosenTask := fixtureSelection("tasks", 1)
	chosenTask.taskID = tempTask
	enroll(4, chosenTask, "board")
	bump("task delete", `DELETE FROM phara_tasks WHERE space_id=1 AND number=99`)
	admitDenied(4, chosenTask)
	denied(4, taskRoot)
	bump("task view insert", `INSERT INTO phara_task_views(space_id,owner_id,name,settings) VALUES(1,4,'Temporary view','{}')`)
	bump("task view ownership", `UPDATE phara_task_views SET owner_id=NULL WHERE name='Temporary view'`)
	bump("task view setting", `UPDATE phara_task_views SET settings='{"fixture":true}',version=version+1 WHERE name='Temporary view'`)
	bump("task view delete", `DELETE FROM phara_task_views WHERE name='Temporary view'`)
	// Genuine sequence non-reuse across rolled back work, transaction coalescing.
	line, prior := epoch()
	tx, e := db.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = tx.Exec(ctx, `UPDATE phara_space_teams SET role='reader' WHERE space_id=1 AND team_id=2`); e != nil {
		t.Fatal(e)
	}
	var aborted, coalesced int64
	if e = tx.QueryRow(ctx, `SELECT epoch FROM public.phara_workspace_acl_epoch_draft WHERE singleton`).Scan(&aborted); e != nil {
		t.Fatal(e)
	}
	if _, e = tx.Exec(ctx, `DELETE FROM phara_space_domains WHERE space_id=1 AND domain='example.test'`); e != nil {
		t.Fatal(e)
	}
	if e = tx.QueryRow(ctx, `SELECT epoch FROM public.phara_workspace_acl_epoch_draft WHERE singleton`).Scan(&coalesced); e != nil || coalesced != aborted || aborted <= prior {
		t.Fatal("epoch not coalesced inside transaction")
	}
	if e = tx.Rollback(ctx); e != nil {
		t.Fatal(e)
	}
	l, p := epoch()
	if l != line || p != prior {
		t.Fatal("uncommitted epoch escaped rollback")
	}
	bump("after rollback", `UPDATE phara_space_teams SET role='reader' WHERE space_id=1 AND team_id=2`)
	_, next := epoch()
	if next <= aborted {
		t.Fatal("aborted sequence allocation reused")
	}
	bump("restore role", `UPDATE phara_space_teams SET role='editor' WHERE space_id=1 AND team_id=2`)
	// Independent concurrent ACL writers serialize committed epoch order. The
	// first transaction deliberately holds the row until the second attempts
	// a disjoint policy mutation; no stale commit can overwrite higher epoch.
	aTx, e := db.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer aTx.Rollback(ctx)
	if _, e = aTx.Exec(ctx, `UPDATE phara_space_teams SET role='reader' WHERE space_id=1 AND team_id=2`); e != nil {
		t.Fatal(e)
	}
	var aEpoch int64
	if e = aTx.QueryRow(ctx, `SELECT epoch FROM public.phara_workspace_acl_epoch_draft WHERE singleton`).Scan(&aEpoch); e != nil {
		t.Fatal(e)
	}
	bTx, e := db.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer bTx.Rollback(ctx)
	type epochReply struct {
		value int64
		err   error
	}
	done := make(chan epochReply, 1)
	go func() {
		var value int64
		_, qerr := bTx.Exec(ctx, `UPDATE phara_spaces SET owner_id=4 WHERE id=2`)
		if qerr == nil {
			qerr = bTx.QueryRow(ctx, `SELECT epoch FROM public.phara_workspace_acl_epoch_draft WHERE singleton`).Scan(&value)
		}
		done <- epochReply{value, qerr}
	}()
	select {
	case reply := <-done:
		t.Fatalf("second ACL writer bypassed first epoch lock: %v", reply.err)
	case <-time.After(35 * time.Millisecond):
	}
	if e = aTx.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	select {
	case reply := <-done:
		if reply.err != nil || reply.value <= aEpoch {
			t.Fatal("concurrent committed epoch order invalid")
		}
	case <-ctx.Done():
		t.Fatal("concurrent epoch writer timed out")
	}
	if e = bTx.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	bump("restore concurrent role", `UPDATE phara_space_teams SET role='editor' WHERE space_id=1 AND team_id=2`)
	bump("restore concurrent owner", `UPDATE phara_spaces SET owner_id=2 WHERE id=2`)
	// Receipt is bounded to one latest row per account and exact profile/tab/session.
	enroll(4, task, "board")
	second := task
	second.tabID = "00000000-0000-4000-8000-000000000099"
	enroll(4, second, "links")
	denied(4, taskRoot)
	second.taskID = 0
	read(4, second)
	if e = db.QueryRow(ctx, `SELECT count(*) FROM public.phara_workspace_restoration_receipt_draft WHERE account_id=4`).Scan(&count); e != nil || count != 1 {
		t.Fatal("receipt quota not one latest")
	}
	// Digest corruption and stale session epoch/expiry cannot authorize.
	enroll(4, task, "board")
	exec(`UPDATE public.phara_workspace_restoration_receipt_draft SET metadata_digest=decode(repeat('00',32),'hex') WHERE account_id=4`)
	denied(4, taskRoot)
	enroll(4, task, "board")
	exec(`UPDATE public.phara_workspace_restoration_receipt_draft SET enrolled_at=now()-interval '2 hours',expires_at=now()-interval '1 minute' WHERE account_id=4`)
	denied(4, taskRoot)
	enroll(4, task, "board")
	exec(`UPDATE phara_web_sessions SET expires_at=expires_at+interval '1 minute' WHERE account_id=4`)
	denied(4, taskRoot)
	// Even a synthetic DB-owner-corrupted receipt with a matching digest for
	// another space's object is denied by the fresh actual object ACL check.
	enroll(4, task, "board")
	foreign := task
	foreign.taskID = 2
	d, _ := restorationReceiptDigest(foreign, "board")
	exec(`UPDATE public.phara_workspace_restoration_receipt_draft SET task_id=2,metadata_digest=$1 WHERE account_id=4`, d[:])
	denied(4, taskRoot)
	// Explicit restore incarnation rotation; no production restore touched.
	enroll(4, task, "board")
	oldLine, oldValue := epoch()
	var rotated string
	if e = db.QueryRow(ctx, `SELECT public.phara_rotate_workspace_acl_lineage_draft()::text`).Scan(&rotated); e != nil || rotated == oldLine {
		t.Fatal("lineage did not rotate")
	}
	line, next = epoch()
	if line != rotated || next <= oldValue {
		t.Fatal("lineage/epoch did not advance")
	}
	denied(4, taskRoot)
	// Forced sequence rewind cannot reuse committed epoch; mutation fails and
	// rolled-back ACL change is not committed. Repair only synthetic sequence.
	exec(`SELECT setval('public.phara_workspace_acl_seq_draft',$1,true)`, next-1)
	if _, e = db.Exec(ctx, `UPDATE phara_space_teams SET role='reader' WHERE space_id=1 AND team_id=2`); e == nil {
		t.Fatal("sequence rewind accepted")
	}
	_, after := epoch()
	if after != next {
		t.Fatal("rewind changed epoch")
	}
	exec(`SELECT setval('public.phara_workspace_acl_seq_draft',$1,true)`, next)
	// Actual server instance config and object deletion cannot preserve prior proof.
	enroll(3, published, "")
	var priorScope string
	if e = db.QueryRow(ctx, `SELECT server_scope::text FROM phara_platform_config WHERE singleton`).Scan(&priorScope); e != nil {
		t.Fatal(e)
	}
	bump("server instance change", `UPDATE phara_platform_config SET server_scope=gen_random_uuid() WHERE singleton`)
	denied(3, fixtureSelection("documents", 1))
	bump("server instance restore", `UPDATE phara_platform_config SET server_scope=$1::uuid WHERE singleton`, priorScope)
	enroll(3, published, "")
	bump("selected document deletion", `DELETE FROM phara_documents WHERE id=1`)
	admitDenied(3, published)
	denied(3, fixtureSelection("documents", 1))
	enroll(3, overview, "")
	_, oldACL := epoch()
	exec(`DELETE FROM phara_web_sessions WHERE account_id=3`)
	_, newACL := epoch()
	if oldACL != newACL {
		t.Fatal("session deletion incorrectly used ACL epoch")
	}
	denied(3, overview)
	// Active session and account proof is still necessary independently of ACL.
	enroll(4, task, "board")
	bump("account deactivate", `UPDATE phara_accounts SET activated_at=NULL WHERE id=4`)
	denied(4, taskRoot)
	bump("account reactivate", `UPDATE phara_accounts SET activated_at=now() WHERE id=4`)
	denied(4, taskRoot)
}

// Return only fixed component names, not server/database addresses or credentials.
func workspaceAuthorityFixtureGuard(name string, serverLoopback, clientLoopback bool, actualPort, expectedPort uint16, listen, cluster, expectedCluster string, count int64, schema int) string {
	switch {
	case name != "phara_restoration_authority_fixture":
		return "database identity"
	case !serverLoopback:
		return "server address is not literal loopback"
	case !clientLoopback:
		return "client address is not literal loopback"
	case expectedPort == 0 || expectedPort == 5432 || actualPort != expectedPort:
		return "nondefault port identity"
	case listen != "127.0.0.1":
		return "listen address is not literal loopback only"
	case expectedCluster != "" && cluster != expectedCluster:
		return "cluster identity"
	case count != 0:
		return "preexisting accounts"
	case schema < 66:
		return "migration version"
	default:
		return ""
	}
}

func TestWorkspaceAuthorityFixtureGuard(t *testing.T) {
	type sample struct {
		name                             string
		server, client                   bool
		port, expectedPort               uint16
		listen, cluster, expectedCluster string
		count                            int64
		schema                           int
	}
	valid := sample{"phara_restoration_authority_fixture", true, true, 55439, 55439, "127.0.0.1", "fixture", "fixture", 0, 66}
	test := func(v sample) string {
		return workspaceAuthorityFixtureGuard(v.name, v.server, v.client, v.port, v.expectedPort, v.listen, v.cluster, v.expectedCluster, v.count, v.schema)
	}
	if test(valid) != "" {
		t.Fatal("valid loopback fixture rejected")
	}
	for name, change := range map[string]func(*sample){"database identity": func(v *sample) { v.name = "other" }, "server address is not literal loopback": func(v *sample) { v.server = false }, "client address is not literal loopback": func(v *sample) { v.client = false }, "nondefault port identity": func(v *sample) { v.port = 5432 }, "listen address is not literal loopback only": func(v *sample) { v.listen = "*" }, "cluster identity": func(v *sample) { v.cluster = "other" }, "preexisting accounts": func(v *sample) { v.count = 1 }, "migration version": func(v *sample) { v.schema = 65 }} {
		v := valid
		change(&v)
		if test(v) != name {
			t.Fatalf("fixture guard did not reject %s", name)
		}
	}
}
