package auth

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/schema75"
)

// Isolated exact current-owner source fixture. Real ordinary web handlers,
// actual row RETURNING, top-level commits and broker offer; no signed permit,
// actual receiver, transport or receipt claimed. Separate from comment and
// paired browser fixture.
func TestWorkspaceAlertExplicitMentionSourcesActualPostgresReview(t *testing.T){
	if os.Getenv("PHARA_WORKSPACE_ALERT_EXPLICIT_SOURCES_PG_FIXTURE")!="1"{t.Skip("separate marked hosted fixture only")}
	if os.Getenv("GITHUB_ACTIONS")!="true"||os.Getenv("RUNNER_ENVIRONMENT")!="github-hosted"{t.Fatal("not hosted fixture")}
	ctx:=t.Context()
	cfg,e:=pgxpool.ParseConfig("postgresql://phara@/phara?host=/var/run/postgresql&sslmode=disable")
	if e!=nil||cfg.ConnConfig.Host!="/var/run/postgresql"||cfg.ConnConfig.Database!="phara"||cfg.ConnConfig.User!="phara"||len(cfg.ConnConfig.Fallbacks)!=0{t.Fatal("fixture config mismatch",e)}
	db,e:=pgxpool.NewWithConfig(ctx,cfg);if e!=nil{t.Fatal(e)};defer db.Close()
	var ready bool
	if e=db.QueryRow(ctx,`SELECT current_user='phara' AND current_database()='phara' AND current_user=session_user AND inet_client_addr() IS NULL AND (SELECT max(version) FROM phara_schema_migrations)=75 AND NOT EXISTS(SELECT 1 FROM phara_accounts) AND NOT EXISTS(SELECT 1 FROM phara_platform_config WHERE capture_enabled) AND NOT EXISTS(SELECT 1 FROM phara_quiet_prospective_epochs) AND COALESCE(shobj_description((SELECT oid FROM pg_database WHERE datname=current_database()),'pg_database'),'')='phara-workspace-alert-explicit-sources-synthetic-fixture'`).Scan(&ready);e!=nil||!ready{t.Fatal("not empty marked synthetic fixture",e)}
	if e=schema75.CheckOwner(ctx,db);e!=nil{t.Fatal("exact74 required",e)}
	exec:=func(sql string,args ...any){t.Helper();if _,e:=db.Exec(ctx,sql,args...);e!=nil{t.Fatal(e)}}
	exec(`INSERT INTO phara_accounts(email,activated_at) VALUES('editor@example.test',now()),('recipient@example.test',now());
INSERT INTO phara_teams(name) VALUES('Editors'); INSERT INTO phara_team_members(team_id,account_id) VALUES(1,1),(1,2);
INSERT INTO phara_spaces(name,owner_id) VALUES('Main',1); INSERT INTO phara_space_domains VALUES(1,'example.test'); INSERT INTO phara_space_teams VALUES(1,1,'editor');
INSERT INTO phara_task_spaces(space_id,code,last_number) VALUES(1,'FIX',0);
INSERT INTO phara_task_statuses(space_id,name,position,is_start,is_completed) VALUES(1,'Todo',1,true,false)`)
	var scope,documentScope string
	if e=db.QueryRow(ctx,"SELECT server_scope::text FROM phara_platform_config WHERE singleton").Scan(&scope);e!=nil{t.Fatal(e)}
	if e=db.QueryRow(ctx,"SELECT scope::text FROM phara_document_person_scope WHERE singleton").Scan(&documentScope);e!=nil{t.Fatal(e)}
	token,hash:=newToken()
	exec("INSERT INTO phara_web_sessions(token_hash,account_id,expires_at) VALUES($1,1,now()+interval '1 hour')",hash)
	const origin="http://127.0.0.1:8080"
	s,e:=New(db,origin,base64.StdEncoding.EncodeToString(make([]byte,32)));if e!=nil{t.Fatal(e)}
	b:=newWorkspaceAlertBrokerReview();defer b.close();s.workspaceAlertReviewBroker=b
	mux:=http.NewServeMux();s.Register(mux)
	send:=func(method,path,body string,want int)[]byte{
		t.Helper()
		req:=httptest.NewRequestWithContext(ctx,method,origin+path,bytes.NewBufferString(body))
		req.Header.Set("Origin",origin);req.Header.Set("Content-Type","application/json");req.Header.Set("X-Phara-Document-People","1")
		req.AddCookie(&http.Cookie{Name:"phara_session",Value:token})
		w:=httptest.NewRecorder();mux.ServeHTTP(w,req)
		if w.Code!=want{t.Fatalf("%s %s got %d want %d %s",method,path,w.Code,want,w.Body.String())}
		return w.Body.Bytes()
	}
	arm:=func()*workspaceAlertSlotReview {
		t.Helper();slot:=b.reserve(2);r:=brokerReceiverFixtureReview(2);r.ExpiresAt=time.Now().Add(10*time.Second).UnixMilli()
		if slot==nil||!b.arm(slot,r,r.ExpiresAt){t.Fatal("fixture broker arm")}
		return slot
	}
	take:=func(slot *workspaceAlertSlotReview,source,kind string)workspaceAlertSourceReview{
		t.Helper();if !slot.offered||len(slot.event)!=1{t.Fatal("missing actual post-commit source",source,kind)}
		event,e:=b.take(ctx,slot);b.release(slot)
		if e!=nil||event.Source!=source||event.Kind!=kind||event.AccountID!=2||event.NotificationID<=0{t.Fatal("wrong actual event",event,e)}
		return event
	}
	noOffer:=func(slot *workspaceAlertSlotReview){t.Helper();if slot.offered||len(slot.event)!=0{t.Fatal("unexpected replay/draft event")};b.release(slot)}
	visible:=func(event workspaceAlertSourceReview,want bool){
		t.Helper();e:=pgx.BeginFunc(ctx,db,func(tx pgx.Tx)error{_,e:=s.lockWorkspaceAlertSourceReview(ctx,tx,scope,event);return e})
		if (e==nil)!=want{t.Fatal("current source visibility",event,e,want)}
	}
	// Real task creation with one explicit description mention.
	anchor:=`{"start":0,"end":10,"accountId":2,"handleSnapshot":"recipient"}`
	taskBody:=`{"title":"Explicit task","description":"@recipient","descriptionMentions":[`+anchor+`]}`
	slot:=arm()
	var card taskCard
	if e=json.Unmarshal(send("POST","/api/spaces/1/tasks",taskBody,201),&card);e!=nil||card.ID<=0{t.Fatal(card,e)}
	taskEvent:=take(slot,"task",workspaceAlertDescriptionKindReview);visible(taskEvent,true)
	// Source kind and exact timestamp cannot be rebound.
	tamper:=taskEvent;tamper.Kind="";visible(tamper,false);tamper=taskEvent;tamper.CreatedAt=tamper.CreatedAt.Add(time.Microsecond);visible(tamper,false)
	// A forced actual task producer rollback cannot publish the recorded row.
	slot=arm();next,c:=collectWorkspaceAlertSourcesReview(ctx,true)
	e=pgx.BeginFunc(next,db,func(tx pgx.Tx)error{
		_,e:=s.createTaskRecord(next,tx,1,1,taskCreateInput{Title:"Rollback task",Description:"@recipient",DescriptionMentions:[]taskDescriptionAnchor{{Start:0,End:10,AccountID:2,HandleSnapshot:"recipient"}}})
		if e!=nil{return e};if len(c.events)!=1{return errors.New("missing actual rollback capture")};return errProspectivePolicy
	})
	if !errors.Is(e,errProspectivePolicy){t.Fatal("fixture did not reach actual rollback",e)}
	publishWorkspaceAlertSourcesToBrokerReview(e,c,b);noOffer(slot)
	taskPath:=fmt.Sprintf("/api/spaces/1/tasks/%d",card.ID)
	edit:=func(text,anchors string){
		t.Helper();slot:=arm()
		body:=fmt.Sprintf(`{"version":%d,"description":%q,"descriptionMentions":%s}`,card.Version,text,anchors)
		if e:=json.Unmarshal(send("PUT",taskPath,body,200),&card);e!=nil{t.Fatal(e)};noOffer(slot)
	}
	edit("", "[]");visible(taskEvent,false)
	edit("@recipient","["+anchor+"]");visible(taskEvent,true) // old row visible, no new event

	// Real manual draft write must not emit; actual publication INSERT does.
	var doc documentDetail
	slot=arm()
	if e=json.Unmarshal(send("POST","/api/spaces/1/documents",`{"title":"Explicit doc","mode":"manual"}`,201),&doc);e!=nil||doc.ID<=0||doc.Draft==nil{t.Fatal(doc,e)}
	noOffer(slot)
	docPath:=fmt.Sprintf("/api/spaces/1/documents/%d",doc.ID)
	mentioned:=fmt.Sprintf(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"userMention","attrs":{"accountId":2,"handleSnapshot":"recipient","serverScope":%q}}]}]}`,documentScope)
	empty:=`{"type":"doc","content":[{"type":"paragraph"}]}`
	save:=func(body string,base,revision int64)int64{
		t.Helper();slot:=arm()
		var result struct{Revision int64}
		data:=fmt.Sprintf(`{"title":"Explicit doc","body":%s,"baseVersion":%d,"revision":%d,"generation":1}`,body,base,revision)
		if e:=json.Unmarshal(send("PUT",docPath+"/draft",data,200),&result);e!=nil{t.Fatal(e)};noOffer(slot)
		return result.Revision
	}
	rev:=save(mentioned,0,doc.Draft.Revision)
	// Force rollback after actual publishDraft INSERT/RETURNING. Draft and
	// previous public state must stay intact; no optional source escapes.
	slot=arm();next,c=collectWorkspaceAlertSourcesReview(ctx,true);base:=int64(0)
	e=pgx.BeginFunc(next,db,func(tx pgx.Tx)error{
		_,_,e:=publishDraft(next,tx,1,1,doc.ID,documentPublishInput{Revision:rev,BaseVersion:&base,Generation:1})
		if e!=nil{return e};if len(c.events)!=1{return errors.New("missing actual document rollback capture")};return errProspectivePolicy
	})
	if !errors.Is(e,errProspectivePolicy){t.Fatal("fixture did not reach actual document rollback",e)}
	publishWorkspaceAlertSourcesToBrokerReview(e,c,b);noOffer(slot)
	publish:=func(base,revision int64){
		t.Helper();if e:=json.Unmarshal(send("POST",docPath+"/publish",fmt.Sprintf(`{"baseVersion":%d,"revision":%d,"generation":1}`,base,revision),200),&doc);e!=nil{t.Fatal(e)}
	}
	slot=arm();publish(0,rev);docEvent:=take(slot,"document",workspaceAlertDocumentKindReview);visible(docEvent,true)
	rev=save(empty,doc.Version,0);slot=arm();publish(doc.Version,rev);noOffer(slot);visible(docEvent,false)
	rev=save(mentioned,doc.Version,0);slot=arm();publish(doc.Version,rev);noOffer(slot);visible(docEvent,true)
	// Actual document source must work independently of task feature gate.
	s.tasksDisabled=true;visible(taskEvent,false);visible(docEvent,true);s.tasksDisabled=false
	exec("UPDATE phara_document_person_notifications SET read_at=clock_timestamp() WHERE id=$1",docEvent.NotificationID);visible(docEvent,false)
	exec("UPDATE phara_document_person_notifications SET read_at=NULL WHERE id=$1",docEvent.NotificationID)
	exec("DELETE FROM phara_team_members WHERE team_id=1 AND account_id=2");visible(taskEvent,false);visible(docEvent,false)
}

func TestWorkspaceAlertExplicitSourceKindsReview(t *testing.T){
	base:=workspaceAlertSourceReview{NotificationID:1,AccountID:2,CreatedAt:time.Now()}
	for _,v:=range []struct{source,kind string;want bool}{
		{"task","",true},{"task",workspaceAlertDescriptionKindReview,true},{"document",workspaceAlertDocumentKindReview,true},
		{"task",workspaceAlertDocumentKindReview,false},{"document",workspaceAlertDescriptionKindReview,false},{"document","",false},{"task","status",false},{"incoming-ring","",false},
	}{
		event:=base;event.Source=v.source;event.Kind=v.kind
		if validWorkspaceAlertSourceReview(event)!=v.want{t.Fatal("unexpected source kind",v)}
		_,c:=collectWorkspaceAlertSourcesReview(t.Context(),true);c.add(event)
		if (len(c.events)==1)!=v.want{t.Fatal("collector mismatch",v)}
	}
}
