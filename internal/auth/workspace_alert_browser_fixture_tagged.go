//go:build phara_quiet_pair_fixture

package auth

// Hosted disposable actual owner/browser fixture only. Never compiled in
// ordinary service. The full paired epoch comes from the real fresh
// password/TOTP + signed writer receipt fixture, not a synthetic ledger.
import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	"phara/internal/platform"
	"phara/internal/quietdelivery"
	"phara/internal/schema73"
)
const workspaceAlertBrowserFixtureOrigin="http://127.0.0.1:19092"
type WorkspaceAlertBrowserFixture struct{
	owner QuietEpochAdmissionFixture
	author,recipient,space,task int64
	authorToken,recipientToken string
}
func workspaceAlertBrowserFixtureGate()bool{
	return os.Getenv("PHARA_WORKSPACE_ALERT_BROWSER_FIXTURE")=="1"&&os.Getenv("PHARA_QUIET_VIRGIN_PAIR_FIXTURE")=="1"&&os.Getenv("GITHUB_ACTIONS")=="true"&&os.Getenv("RUNNER_ENVIRONMENT")=="github-hosted"
}
func NewWorkspaceAlertBrowserFixture(ctx context.Context,f QuietEpochAdmissionFixture)(WorkspaceAlertBrowserFixture,error){
	out:=WorkspaceAlertBrowserFixture{owner:f}
	if !workspaceAlertBrowserFixtureGate()||f.s==nil||f.s.db==nil{return out,errProspectivePolicy}
	db:=f.s.db
	var ready bool
	if e:=db.QueryRow(ctx,`SELECT current_user='phara' AND current_database()='phara' AND current_user=session_user AND EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND shobj_description(oid,'pg_database')='phara-signed-fence-synthetic-fixture') AND (SELECT count(*) FROM phara_accounts)=1 AND NOT EXISTS(SELECT 1 FROM phara_quiet_prospective_epochs) AND NOT EXISTS(SELECT 1 FROM phara_task_notifications)`).Scan(&ready);e!=nil||!ready{return out,errProspectivePolicy}
	if e:=schema73.CheckOwner(ctx,db);e!=nil{return out,e}
	// Both actual human choices exist BEFORE seed snapshot/approval.
	account:=func(email string)(int64,string,error){
		var id int64
		if e:=db.QueryRow(ctx,"INSERT INTO phara_accounts(email,activated_at) VALUES($1,clock_timestamp()) RETURNING id",email).Scan(&id);e!=nil{return 0,"",e}
		token,hash:=newToken()
		if _,e:=db.Exec(ctx,"INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,platform_session_id,platform_session_epoch) VALUES($1,$2,clock_timestamp()+interval '5 minutes',$3,1)",hash,id,platform.RandomID());e!=nil{return 0,"",e}
		if _,e:=db.Exec(ctx,"INSERT INTO phara_presence_review_choices(account_id,mode) VALUES($1,'available')",id);e!=nil{return 0,"",e}
		return id,token,nil
	}
	var e error
	if out.author,out.authorToken,e=account("alert-author@example.test");e!=nil{return out,e}
	if out.recipient,out.recipientToken,e=account("alert-recipient@example.test");e!=nil{return out,e}
	var team,status int64
	if e=db.QueryRow(ctx,"INSERT INTO phara_teams(name) VALUES('Alert fixture team') RETURNING id").Scan(&team);e!=nil{return out,e}
	if e=db.QueryRow(ctx,"INSERT INTO phara_spaces(name,owner_id) VALUES('Alert fixture space',$1) RETURNING id",out.author).Scan(&out.space);e!=nil{return out,e}
	for _,q:=range []struct{sql string;args []any}{
		{"INSERT INTO phara_team_members(team_id,account_id) VALUES($1,$2),($1,$3)",[]any{team,out.author,out.recipient}},
		{"INSERT INTO phara_space_domains VALUES($1,'example.test')",[]any{out.space}},
		{"INSERT INTO phara_space_teams VALUES($1,$2,'editor')",[]any{out.space,team}},
		{"INSERT INTO phara_task_spaces(space_id,code,last_number) VALUES($1,'ALERT',1)",[]any{out.space}},
	}{if _,e=db.Exec(ctx,q.sql,q.args...);e!=nil{return out,e}}
	if e=db.QueryRow(ctx,"INSERT INTO phara_task_statuses(space_id,name,position,is_start,is_completed) VALUES($1,'Todo',1,true,false) RETURNING id",out.space).Scan(&status);e!=nil{return out,e}
	if e=db.QueryRow(ctx,"INSERT INTO phara_tasks(space_id,number,status_id,title,version,author_id,archived) VALUES($1,1,$2,'Alert fixture task',1,$3,false) RETURNING id",out.space,status,out.author).Scan(&out.task);e!=nil{return out,e}
	return out,nil
}

// Serve exactly one real, synthetic-data-only source / actual browser attempt.
func(f WorkspaceAlertBrowserFixture) Serve(ctx context.Context,seed quietdelivery.ProspectiveFenceSeed)error{return f.serve(ctx,seed,false)}
func(f WorkspaceAlertBrowserFixture) ServeOptIn(ctx context.Context,seed quietdelivery.ProspectiveFenceSeed)error{
	if os.Getenv("PHARA_WORKSPACE_ALERT_OPTIN_FIXTURE")!="1"{return errProspectivePolicy}
	return f.serve(ctx,seed,true)
}
func(f WorkspaceAlertBrowserFixture) serve(ctx context.Context,seed quietdelivery.ProspectiveFenceSeed,optIn bool)error{
	if !workspaceAlertBrowserFixtureGate()||f.owner.s==nil||f.author<=0||f.recipient<=0{return errProspectivePolicy}
	db:=f.owner.s.db
	d,e:=seed.Digest();if e!=nil{return e}
	var current bool
	if e=db.QueryRow(ctx,`SELECT count(*)=1 AND bool_and(delivery_epoch=$1::uuid AND policy_snapshot_sha256=$2 AND committed_at IS NOT NULL AND writer_receipt_sha256 IS NOT NULL AND retired_at IS NULL) FROM phara_quiet_prospective_epochs`,seed.Binding.DeliveryEpoch,d[:]).Scan(&current);e!=nil||!current{return errProspectivePolicy}
	if _,ok:=seed.Initial(f.recipient);!ok{return errProspectivePolicy}
	_,alertKey,e:=ed25519.GenerateKey(nil);if e!=nil{return e}
	s,e:=New(db,workspaceAlertBrowserFixtureOrigin,base64.StdEncoding.EncodeToString(make([]byte,32)));if e!=nil{return e}
	c:=prospectiveWorkspaceAlertConfig{Fence:prospectiveFenceOwnerConfig{Ring:f.owner.config.Ring,PermitKey:f.owner.config.PermitKey,Seed:seed,EventKey:f.owner.config.OwnerKey},AlertKey:alertKey}
	acks:=make(chan workspaceAlertSocketAckReview,1)
	verifiedAck:=func(ack workspaceAlertSocketAckReview){select{case acks<-ack:default:}}
	var handler http.Handler;var shutdown func()
	if optIn{
		if e=s.ConfigureOrdinaryPresence(ctx,"1");e!=nil{return e}
		input:=OrdinaryWorkspaceAlertConfig{Seed:seed,ExpectedSeed:d,AlertKey:alertKey,ExpectedAlertPublic:alertKey.Public().(ed25519.PublicKey),OwnerEventKey:f.owner.config.OwnerKey,RingWitnessKey:f.owner.config.Ring.SigningKey,PermitPublic:f.owner.config.PermitKey,Tickets:f.owner.config.Ring.Tickets}
		shutdown,e=s.configureOrdinaryWorkspaceAlerts(ctx,"1",input,verifiedAck)
	}else{handler,shutdown,e=s.prepareWorkspaceAlertBrokerReview(c,verifiedAck)}
	if e!=nil{return e};defer shutdown()
	var boot atomic.Bool;var verified atomic.Bool
	finished:=make(chan struct{},1)
	mux:=http.NewServeMux()
	mux.HandleFunc("GET /fixture/ready",func(w http.ResponseWriter,r *http.Request){w.WriteHeader(http.StatusNoContent)})
	mux.HandleFunc("POST /fixture/bootstrap",func(w http.ResponseWriter,r *http.Request){
		if r.Header.Get("Origin")!=s.origin||!boot.CompareAndSwap(false,true){http.Error(w,"unavailable",http.StatusForbidden);return}
		// Only synthetic browser cookie in private hosted fixture. Independently
		// provision fixture alert key and expected scope, never from envelope.
		s.setCookie(w,"phara_session",f.recipientToken,time.Minute)
		if optIn{respond(w,http.StatusOK,map[string]any{"accountId":f.recipient,"scope":seed.Binding.Scope});return}
		respond(w,http.StatusOK,map[string]any{"accountId":f.recipient,"scope":seed.Binding.Scope,"alertKey":base64.StdEncoding.EncodeToString(alertKey.Public().(ed25519.PublicKey))})
	})
	mux.HandleFunc("GET /fixture/state",func(w http.ResponseWriter,r *http.Request){a,ok:=s.requireAccount(w,r);if !ok{return};if a.ID!=f.recipient{http.Error(w,"unavailable",http.StatusForbidden);return};respond(w,http.StatusOK,map[string]bool{"verified":verified.Load()})})
	mux.HandleFunc("POST /fixture/finished",func(w http.ResponseWriter,r *http.Request){
		a,ok:=s.requireAccount(w,r);if !ok{return}
		if a.ID!=f.recipient||r.Header.Get("Origin")!=s.origin||!verified.Load(){http.Error(w,"unavailable",http.StatusForbidden);return}
		w.WriteHeader(http.StatusNoContent)
		if e:=http.NewResponseController(w).Flush();e!=nil{return}
		select{case finished<-struct{}{}:default:}
	})
	if optIn{s.Register(mux)}else{
		for _,path:=range []string{presenceConnectReviewRoute,presenceHeartbeatReviewRoute,presenceCloseReviewRoute}{mux.HandleFunc("POST "+path,s.presenceConnectionReview)}
		mux.Handle("GET /api/auth/personal/workspace-alert-review/ws",handler)
		mux.HandleFunc("POST /api/spaces/{space}/tasks/{task}/comments",s.sameOrigin(s.taskComments))
	}
	// The hosting script must verify no published container ports and proxy
	// only the exact disposable pair private IP onto host 127.0.0.1:19092.
	// This listener never exists outside the hard-gated tagged fixture.
	listener,e:=net.Listen("tcp4","0.0.0.0:19092");if e!=nil{return e}
	server:=&http.Server{Handler:mux,ReadHeaderTimeout:2*time.Second}
	serverDone:=make(chan error,1);go func(){serverDone<-server.Serve(listener)}()
	defer func(){server.Close();<-serverDone}()
	// Fixture-only wait for the real authenticated socket to arm. Do not
	// backfill or invoke producer until the account's broker is admitted.
	tick:=time.NewTicker(10*time.Millisecond);defer tick.Stop()
	for {
		b:=s.workspaceAlertReviewBroker;b.mu.Lock();slot:=b.slots[f.recipient];armed:=slot!=nil&&slot.armed;b.mu.Unlock()
		if armed{break}
		select{case <-ctx.Done():return ctx.Err();case <-tick.C:}
	}
	// Real normal same-origin comment request with actual author session,
	// actual SQL INSERT and post-commit broker publication.
	data,e:=json.Marshal(taskCommentInput{Body:"Alert fixture mention",RequestID:"alert-fixture-actual",MentionIDs:[]int64{f.recipient}});if e!=nil{return e}
	path:=fmt.Sprintf("%s/api/spaces/%d/tasks/%d/comments",workspaceAlertBrowserFixtureOrigin,f.space,f.task)
	req,e:=http.NewRequestWithContext(ctx,http.MethodPost,path,bytes.NewReader(data));if e!=nil{return e}
	req.Header.Set("Origin",s.origin);req.Header.Set("Content-Type","application/json");req.Header.Set("X-Phara-Account",fmt.Sprint(f.author));req.AddCookie(&http.Cookie{Name:"phara_session",Value:f.authorToken})
	client:=&http.Client{Timeout:2*time.Second,Transport:&http.Transport{Proxy:nil}}
	res,e:=client.Do(req);if e!=nil{return e};res.Body.Close()
	if res.StatusCode!=http.StatusOK{return fmt.Errorf("actual comment status %d",res.StatusCode)}
	// ONLY actual verified callback from server same-connection read. No
	// browser fixture bookkeeping endpoint can fabricate this transient ACK.
	var ack workspaceAlertSocketAckReview
	select{case ack=<-acks:case <-ctx.Done():return ctx.Err()}
	var id int64;var created time.Time;var unread bool
	if e=db.QueryRow(ctx,"SELECT id,created_at,read_at IS NULL FROM phara_visible_task_notifications WHERE account_id=$1 AND task_id=$2 AND kind='mention'",f.recipient,f.task).Scan(&id,&created,&unread);e!=nil||!unread{return fmt.Errorf("actual inbox unchanged: %v",e)}
	event:=quietdelivery.ProspectiveInAppEvent{Scope:seed.Binding.Scope,Recipient:f.recipient,Source:"task",NotificationID:id,CreatedAtMicros:created.UnixMicro()}
	dispatch,e:=event.DispatchID();if e!=nil||dispatch!=ack.DispatchID{return errProspectivePolicy}
	var digest []byte
	if e=db.QueryRow(ctx,"SELECT permit_binding_sha256 FROM phara_quiet_prospective_permit_epochs WHERE dispatch_id=$1::uuid AND surface='in-app' AND delivery_epoch=$2::uuid",dispatch,seed.Binding.DeliveryEpoch).Scan(&digest);e!=nil||hex.EncodeToString(digest)!=ack.PermitDigest{return errProspectivePolicy}
	var n int
	if e=db.QueryRow(ctx,"SELECT count(*) FROM phara_quiet_prospective_permit_epochs WHERE surface='in-app'").Scan(&n);e!=nil||n!=1{return errProspectivePolicy}
	if optIn{
		var coherent bool
		if e=db.QueryRow(ctx,`SELECT (SELECT mode='away' FROM phara_presence_review_choices WHERE account_id=$1) AND (SELECT generation=2 FROM phara_quiet_prospective_policy_fences WHERE delivery_epoch=$2::uuid AND recipient_id=$1) AND (SELECT count(*)=1 AND bool_and(generation=2 AND writer_receipt_sha256 IS NULL AND received_at IS NULL) FROM phara_quiet_prospective_fence_events WHERE delivery_epoch=$2::uuid AND recipient_id=$1)`,f.recipient,seed.Binding.DeliveryEpoch).Scan(&coherent);e!=nil||!coherent{return fmt.Errorf("opt-in ordinary mode projection mismatch %v",e)}
	}
	verified.Store(true)
	// Separate fixture completion: browser checks actual DOM and reports
	// test completion. This is not a delivery ACK or DB receipt.
	select{case <-finished:return nil;case <-ctx.Done():return ctx.Err()}
}
