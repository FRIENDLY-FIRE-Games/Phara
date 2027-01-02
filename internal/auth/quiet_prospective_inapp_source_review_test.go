package auth

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/schema75"
)

func TestWorkspaceAlertSourceAfterCommitReview(t *testing.T){
	ctx:=context.Background()
	if next,c:=collectWorkspaceAlertSourcesReview(ctx,false);next!=ctx||c!=nil{t.Fatal("ordinary collector must remain dormant")}
	_,c:=collectWorkspaceAlertSourcesReview(ctx,true)
	out:=make(chan workspaceAlertSourceReview,1)
	e:=workspaceAlertSourceReview{Source:"task",AccountID:2,NotificationID:4,CreatedAt:time.Now()}
	c.add(e)
	publishWorkspaceAlertSourcesReview(errors.New("rollback"),c,out)
	if len(out)!=0{t.Fatal("rollback escaped")}
	publishWorkspaceAlertSourcesReview(nil,c,out)
	if len(out)!=0{t.Fatal("uncertain transaction replay")}
	c.add(e);publishWorkspaceAlertSourcesReview(nil,c,out)
	if len(out)!=1||<-out!=e{t.Fatal("missing actual source")}
	c.add(e);c.add(e);publishWorkspaceAlertSourcesReview(nil,c,out)
	if len(out)!=1{t.Fatal("optional delivery overflow")}
	<-out
	publishWorkspaceAlertSourcesReview(nil,c,out)
	if len(out)!=0{t.Fatal("collector replay")}
}

// Separate fresh exact-owner 73 marker fixture; does not need Messenger or a
// live epoch to prove the actual notification INSERT/UPDATE source and ACL.
// Never run against production or an existing paired fixture.
func TestWorkspaceAlertCommentSourceActualPostgresReview(t *testing.T){
	if os.Getenv("PHARA_WORKSPACE_ALERT_SOURCE_PG_FIXTURE")!="1"{t.Skip("isolated marked hosted fixture only")}
	if os.Getenv("GITHUB_ACTIONS")!="true"||os.Getenv("RUNNER_ENVIRONMENT")!="github-hosted"{t.Fatal("not hosted fixture")}
	ctx:=t.Context()
	cfg,e:=pgxpool.ParseConfig("postgresql://phara@/phara?host=/var/run/postgresql&sslmode=disable")
	if e!=nil||cfg.ConnConfig.Host!="/var/run/postgresql"||cfg.ConnConfig.Database!="phara"||cfg.ConnConfig.User!="phara"||len(cfg.ConnConfig.Fallbacks)!=0{t.Fatal("fixture config mismatch",e)}
	db,e:=pgxpool.NewWithConfig(ctx,cfg);if e!=nil{t.Fatal(e)};defer db.Close()
	var ready bool
	if e=db.QueryRow(ctx,`SELECT current_user='phara' AND current_database()='phara' AND current_user=session_user AND inet_client_addr() IS NULL AND (SELECT max(version) FROM phara_schema_migrations)=75 AND NOT EXISTS(SELECT 1 FROM phara_accounts) AND NOT EXISTS(SELECT 1 FROM phara_platform_config WHERE capture_enabled) AND NOT EXISTS(SELECT 1 FROM phara_quiet_prospective_epochs) AND COALESCE(shobj_description((SELECT oid FROM pg_database WHERE datname=current_database()),'pg_database'),'')='phara-workspace-alert-source-synthetic-fixture'`).Scan(&ready);e!=nil||!ready{t.Fatal("not empty marked synthetic fixture",e)}
	if e=schema75.CheckOwner(ctx,db);e!=nil{t.Fatal("exact74 required",e)}
	exec:=func(sql string,args ...any){t.Helper();if _,e:=db.Exec(ctx,sql,args...);e!=nil{t.Fatal(e)}}
	exec(`INSERT INTO phara_accounts(email,activated_at) VALUES('editor@example.test',now()),('recipient@example.test',now());
INSERT INTO phara_teams(name) VALUES('Editors'); INSERT INTO phara_team_members(team_id,account_id) VALUES(1,1),(1,2);
INSERT INTO phara_spaces(name,owner_id) VALUES('Main',1); INSERT INTO phara_space_domains VALUES(1,'example.test'); INSERT INTO phara_space_teams VALUES(1,1,'editor');
INSERT INTO phara_task_spaces(space_id,code,last_number) VALUES(1,'FIX',1);
INSERT INTO phara_task_statuses(space_id,name,position,is_start,is_completed) VALUES(1,'Todo',1,true,false);
INSERT INTO phara_tasks(space_id,number,status_id,title,version,author_id,archived) VALUES(1,1,1,'Card',1,1,false);
INSERT INTO phara_task_comments(task_id,author_id,request_id,body,created_at) VALUES(1,1,'alert-source','mention',clock_timestamp())`)
	var scope string
	if e=db.QueryRow(ctx,"SELECT server_scope::text FROM phara_platform_config WHERE singleton").Scan(&scope);e!=nil{t.Fatal(e)}
	out:=make(chan workspaceAlertSourceReview,4)
	run:=func(recipients []int64,rollback bool){
		t.Helper()
		next,c:=collectWorkspaceAlertSourcesReview(ctx,true)
		e:=pgx.BeginFunc(next,db,func(tx pgx.Tx)error{
			_,e:=replaceTaskCommentMentions(next,tx,1,1,1,recipients,time.Now().UTC().Truncate(time.Microsecond))
			if e!=nil{return e}
			if len(out)!=0{t.Fatal("published before commit")}
			if rollback{return errors.New("fixture rollback")}
			return nil
		})
		if (e!=nil)!=rollback{t.Fatal("unexpected transaction result",e)}
		publishWorkspaceAlertSourcesReview(e,c,out)
	}
	s:=&Service{db:db}
	visible:=func(event workspaceAlertSourceReview,want bool){
		t.Helper()
		e:=pgx.BeginFunc(ctx,db,func(tx pgx.Tx)error{
			_,e:=s.lockWorkspaceCommentAlertSourceReview(ctx,tx,scope,event);return e
		})
		if (e==nil)!=want{t.Fatal("source visibility result",e,want)}
	}
	run([]int64{2},true)
	if len(out)!=0{t.Fatal("rolled back source emitted")}
	run([]int64{2},false)
	if len(out)!=1{t.Fatal("actual committed insert missing")}
	first:=<-out; if first.Source!="task"||first.AccountID!=2||first.NotificationID<=0{t.Fatal(first)}
	visible(first,true)
	run([]int64{2},false);if len(out)!=0{t.Fatal("unchanged mention emitted")}
	run([]int64{},false);if len(out)!=0{t.Fatal("remove emitted")}
	visible(first,false)
	run([]int64{2},false)
	if len(out)!=1{t.Fatal("actual ID rotation missing")}
	second:=<-out;if first.NotificationID==second.NotificationID{t.Fatal("old ID reused")}
	visible(first,false);visible(second,true)
	changed:=second;changed.CreatedAt=changed.CreatedAt.Add(time.Microsecond);visible(changed,false)
	exec("UPDATE phara_task_notifications SET read_at=clock_timestamp() WHERE id=$1",second.NotificationID);visible(second,false)
	exec("UPDATE phara_task_notifications SET read_at=NULL WHERE id=$1",second.NotificationID)
	exec("DELETE FROM phara_team_members WHERE team_id=1 AND account_id=2");visible(second,false)
}
