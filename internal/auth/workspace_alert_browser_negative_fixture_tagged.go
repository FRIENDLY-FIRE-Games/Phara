//go:build phara_quiet_pair_fixture

package auth

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/presence"
	"phara/internal/quietdelivery"
)

func workspaceAlertNegativeGate()bool{return workspaceAlertBrowserFixtureGate()&&os.Getenv("PHARA_WORKSPACE_ALERT_NEGATIVE_BROWSER_FIXTURE")=="1"}
func(f WorkspaceAlertBrowserFixture) negativeConfig(seed quietdelivery.ProspectiveFenceSeed)prospectiveFenceOwnerConfig{
	return prospectiveFenceOwnerConfig{Ring:f.owner.config.Ring,PermitKey:f.owner.config.PermitKey,Seed:seed,EventKey:f.owner.config.OwnerKey}
}
// Real current recipient CAS and signed owner fence, never direct test UPDATE
// or a synthetic ACK. Messenger fixture applies actual writer receipt.
func(f WorkspaceAlertBrowserFixture) NegativePolicyEvent(ctx context.Context,seed quietdelivery.ProspectiveFenceSeed,change string)(quietdelivery.ProspectiveFenceEnvelope,[]byte,error){
	var zero quietdelivery.ProspectiveFenceEnvelope
	if !workspaceAlertNegativeGate(){return zero,nil,errProspectivePolicy}
	s:=f.owner.s;b:=seed.Binding;binding:=prospectiveMutationBinding{Scope:b.Scope,Incarnation:b.Incarnation,DeliveryEpoch:b.DeliveryEpoch}
	var p prospectivePolicySnapshot;var choice int64
	e:=pgx.BeginFunc(ctx,s.db,func(tx pgx.Tx)error{
		var e error;p,e=lockProspectivePolicyCurrent(ctx,tx,b.Scope,b.Incarnation,b.DeliveryEpoch,f.recipient);if e!=nil{return e}
		return tx.QueryRow(ctx,"SELECT version FROM phara_presence_review_choices WHERE account_id=$1 FOR SHARE",f.recipient).Scan(&choice)
	})
	if e!=nil{return zero,nil,e}
	want:=prospectiveRecipientExpectation{GlobalGeneration:p.GlobalGeneration,RecipientGeneration:p.RecipientGeneration,GlobalVersion:p.Global.Version,PersonalVersion:p.Recipient.PersonalVersion,AvailabilityRevision:p.Recipient.AvailabilityRevision}
	switch change{
	case "dnd","available":
		mode:=presence.Available;if change=="dnd"{mode=presence.DoNotDisturb}
		e=s.selectProspectiveModeReview(ctx,binding,f.recipient,hashToken(f.recipientToken),want,choice,mode)
	case "quiet-on","quiet-off":
		schedule:=prospectiveSchedule{Zone:"UTC"};enabled:=change=="quiet-on"
		if enabled{now:=time.Now().UTC();minute:=now.Hour()*60+now.Minute();schedule.Enabled=true;schedule.Start=(minute+1380)%1440;schedule.End=(minute+60)%1440}
		e=s.saveProspectiveRecipientPolicyReview(ctx,binding,f.recipient,hashToken(f.recipientToken),want,enabled,schedule)
	default:return zero,nil,errProspectivePolicy
	}
	if e!=nil{return zero,nil,e}
	return s.signProspectiveFenceDeliveryReview(ctx,f.negativeConfig(seed),f.recipient,p.RecipientGeneration+1)
}
func(f WorkspaceAlertBrowserFixture) NegativeAttachReceipt(ctx context.Context,seed quietdelivery.ProspectiveFenceSeed,env quietdelivery.ProspectiveFenceEnvelope,osig []byte,r quietdelivery.ProspectiveFenceReceipt,wsig []byte)error{
	if !workspaceAlertNegativeGate(){return errProspectivePolicy}
	return f.owner.s.attachProspectiveFenceReceiptReview(ctx,f.negativeConfig(seed),env,osig,r,wsig)
}

type workspaceNegativeState struct{Phase string `json:"phase"`;Done bool `json:"done"`}
type workspaceNegativeCounters struct{attempts,writes,acks,mutations,rechecks atomic.Int64}
func(f WorkspaceAlertBrowserFixture) ServeNegative(ctx context.Context,seed quietdelivery.ProspectiveFenceSeed,applyPolicy func(context.Context,string)error)error{
	if !workspaceAlertNegativeGate()||f.owner.s==nil||applyPolicy==nil{return errProspectivePolicy}
	db:=f.owner.s.db
	_,alertKey,e:=ed25519.GenerateKey(nil);if e!=nil{return e}
	s,e:=New(db,workspaceAlertBrowserFixtureOrigin,base64.StdEncoding.EncodeToString(make([]byte,32)));if e!=nil{return e}
	c:=prospectiveWorkspaceAlertConfig{Fence:f.negativeConfig(seed),AlertKey:alertKey}
	var state atomic.Value;state.Store(workspaceNegativeState{Phase:"preparing"})
	var counters atomic.Pointer[workspaceNegativeCounters]
	acks:=make(chan workspaceAlertSocketAckReview,8)
	verified:=func(ack workspaceAlertSocketAckReview){if count:=counters.Load();count!=nil{count.acks.Add(1)};select{case acks<-ack:default:}}
	_,shutdown,e:=s.prepareWorkspaceAlertBrokerReview(c,verified);if e!=nil{return e};defer shutdown()
	var team int64
	if e=db.QueryRow(ctx,"SELECT team_id FROM phara_space_teams WHERE space_id=$1",f.space).Scan(&team);e!=nil{return e}
	httpRequest:=func(ctx context.Context,method,path,body,token string,account int64)error{
		req,e:=http.NewRequestWithContext(ctx,method,workspaceAlertBrowserFixtureOrigin+path,bytes.NewBufferString(body));if e!=nil{return e}
		req.Header.Set("Origin",s.origin);req.Header.Set("Content-Type","application/json");req.Header.Set("X-Phara-Account",fmt.Sprint(account));req.AddCookie(&http.Cookie{Name:"phara_session",Value:token})
		client:=&http.Client{Timeout:2*time.Second,Transport:&http.Transport{Proxy:nil}}
		res,e:=client.Do(req);if e!=nil{return e};res.Body.Close();if res.StatusCode!=http.StatusOK{return fmt.Errorf("actual fixture route %s status %d",method,res.StatusCode)};return nil
	}
	// Revoke/rejoin through actual ordinary membership functions and an
	// independently verified current MFA admin, not a forged ACL flag.
	changeMembership:=func(ctx context.Context,restore bool)error{
		return pgx.BeginFunc(ctx,db,func(tx pgx.Tx)error{
			proof,e:=lockPresenceReviewIdentity(ctx,tx,f.owner.Actor,f.owner.sessionHash)
			if e!=nil||!proof.admin{return errProspectivePolicy}
			actor:=browserSession{ID:f.owner.Actor,Admin:proof.admin,MFA:true}
			if e=lockManagedTeam(ctx,tx,team,actor);e!=nil{return e}
			if restore{return setTeamMember(ctx,tx,s.now(),team,actor,"alert-recipient@example.test",nil)}
			return removeTeamMember(ctx,tx,s.now(),team,actor,f.recipient)
		})
	}
	dispatch:=func(parent context.Context,c prospectiveWorkspaceAlertConfig,a workspaceAlertAdmissionReview,event workspaceAlertSourceReview,write workspaceAlertWriteReview)error{
		phase:=state.Load().(workspaceNegativeState).Phase;count:=counters.Load();if count==nil{return errProspectivePolicy};count.attempts.Add(1)
		realWrite:=func(wctx context.Context,env workspaceAlertReviewEnvelope)error{count.writes.Add(1);return write(wctx,env)}
		if phase!="read"&&phase!="revoke"&&phase!="session"{return s.dispatchWorkspaceCommentAlertReview(parent,c,a,event,realWrite)}
		reserved,e:=s.reserveWorkspaceCommentDispatchReview(parent,c,a,event);if e!=nil{return e}
		// Reservation is durably committed before the real mutation. The
		// original guarded write is then invoked, never substituted.
		switch phase{
		case "read":e=httpRequest(parent,http.MethodPut,fmt.Sprintf("/api/content-notifications/task/%d/read",event.NotificationID),"",f.recipientToken,f.recipient)
		case "revoke":e=changeMembership(parent,false)
		case "session":e=httpRequest(parent,http.MethodPost,"/fixture/real-logout","",f.recipientToken,f.recipient)
		}
		if e!=nil{return e};count.mutations.Add(1)
		if time.Now().UnixMilli()>=reserved.permit.ExpiresAt{return errors.New("fixture mutation exceeded signed permit expiry")};count.rechecks.Add(1)
		e=s.finishWorkspaceCommentDispatchReview(parent,c,a,event,reserved,realWrite)
		// Check the in-memory capability cannot be used a second time either.
		if retry:=s.finishWorkspaceCommentDispatchReview(parent,c,a,event,reserved,realWrite);retry==nil{return errors.New("reserved capability replay")}
		return e
	}
	handler:=s.workspaceAlertSocketHandlerWithDispatchReview(c,s.workspaceAlertReviewBroker,verified,dispatch)
	mux:=http.NewServeMux()
	var boot atomic.Bool
	control,_:=newToken() // synthetic harness coordination only, not auth/permit
	done:=make(chan string,1)
	mux.HandleFunc("GET /fixture/ready",func(w http.ResponseWriter,r *http.Request){w.WriteHeader(http.StatusNoContent)})
	mux.HandleFunc("POST /fixture/bootstrap",func(w http.ResponseWriter,r *http.Request){
		if r.Header.Get("Origin")!=s.origin||!boot.CompareAndSwap(false,true){http.Error(w,"unavailable",http.StatusForbidden);return}
		s.setCookie(w,"phara_session",f.recipientToken,time.Minute)
		respond(w,http.StatusOK,map[string]any{"accountId":f.recipient,"scope":seed.Binding.Scope,"alertKey":base64.StdEncoding.EncodeToString(alertKey.Public().(ed25519.PublicKey)),"fixtureControl":control})
	})
	mux.HandleFunc("GET /fixture/state",func(w http.ResponseWriter,r *http.Request){
		if r.Header.Get("X-Phara-Fixture-Control")!=control{http.Error(w,"unavailable",http.StatusForbidden);return}
		respond(w,http.StatusOK,state.Load().(workspaceNegativeState))
	})
	mux.HandleFunc("POST /fixture/finished",func(w http.ResponseWriter,r *http.Request){
		if r.Header.Get("Origin")!=s.origin||r.Header.Get("X-Phara-Fixture-Control")!=control{http.Error(w,"unavailable",http.StatusForbidden);return}
		v:=state.Load().(workspaceNegativeState);if !v.Done||r.Header.Get("X-Phara-Fixture-Phase")!=v.Phase{http.Error(w,"unavailable",http.StatusConflict);return}
		w.WriteHeader(http.StatusNoContent);if e:=http.NewResponseController(w).Flush();e!=nil{return}
		select{case done<-v.Phase:default:}
	})
	for _,path:=range []string{presenceConnectReviewRoute,presenceHeartbeatReviewRoute,presenceCloseReviewRoute}{mux.HandleFunc("POST "+path,s.presenceConnectionReview)}
	mux.Handle("GET /api/auth/personal/workspace-alert-review/ws",handler)
	mux.HandleFunc("POST /api/spaces/{space}/tasks/{task}/comments",s.sameOrigin(s.taskComments))
	s.registerContentNotifications(mux)
	mux.HandleFunc("POST /fixture/real-logout",s.sameOrigin(s.logout))
	listener,e:=net.Listen("tcp4","0.0.0.0:19092");if e!=nil{return e}
	server:=&http.Server{Handler:mux,ReadHeaderTimeout:2*time.Second}
	serverDone:=make(chan error,1);go func(){serverDone<-server.Serve(listener)}();defer func(){server.Close();<-serverDone}()
	waitSlot:=func(armed bool)error{
		tick:=time.NewTicker(5*time.Millisecond);defer tick.Stop()
		for{
			b:=s.workspaceAlertReviewBroker;b.mu.Lock();slot:=b.slots[f.recipient];ok:=slot!=nil&&slot.armed&&slot.taking;if !armed{ok=slot==nil};b.mu.Unlock()
			if ok{return nil};select{case<-ctx.Done():return ctx.Err();case<-tick.C:}
		}
	}
	for _,phase:=range []string{"dnd","quiet","read","revoke","replay","expired","session"}{
		switch phase{
		case "dnd":if e=applyPolicy(ctx,"dnd");e!=nil{return e}
		case "quiet":if e=applyPolicy(ctx,"available");e!=nil{return e};if e=applyPolicy(ctx,"quiet-on");e!=nil{return e}
		case "read":if e=applyPolicy(ctx,"quiet-off");e!=nil{return e}
		}
		// Prove the current exact policy decision separately, not merely a missing transport.
		binding:=seed.Binding;var allowed bool
		if e=pgx.BeginFunc(ctx,db,func(tx pgx.Tx)error{p,e:=lockProspectivePolicyCurrent(ctx,tx,binding.Scope,binding.Incarnation,binding.DeliveryEpoch,f.recipient);if e!=nil{return e};allowed,e=p.permitsOptional(p.ObservedAt.Add(500*time.Millisecond));return e});e!=nil||allowed!=(phase!="dnd"&&phase!="quiet"){return fmt.Errorf("%s actual policy decision %t %v",phase,allowed,e)}
		count:=new(workspaceNegativeCounters);counters.Store(count);state.Store(workspaceNegativeState{Phase:phase})
		fmt.Printf("NEGATIVE_SERVER_STAGE %s policy verified; waiting for admitted taking slot\n",phase)
		if e=waitSlot(true);e!=nil{return e}
		fmt.Printf("NEGATIVE_SERVER_STAGE %s recipient slot armed and taking\n",phase)
		idempotency:="alert-neg-"+phase
		data,e:=json.Marshal(taskCommentInput{Body:"Alert fixture "+phase,RequestID:idempotency,MentionIDs:[]int64{f.recipient}});if e!=nil{return e}
		if e=httpRequest(ctx,http.MethodPost,fmt.Sprintf("/api/spaces/%d/tasks/%d/comments",f.space,f.task),string(data),f.authorToken,f.author);e!=nil{return e}
		fmt.Printf("NEGATIVE_SERVER_STAGE %s actual comment committed\n",phase)
		if e=waitSlot(false);e!=nil{return e}
		fmt.Printf("NEGATIVE_SERVER_STAGE %s socket slot released\n",phase)
		var id int64;var created time.Time;var unread bool
		if e=db.QueryRow(ctx,`SELECT n.id,n.created_at,n.read_at IS NULL FROM phara_task_notifications n JOIN phara_task_comments t ON t.id=n.comment_id WHERE n.account_id=$1 AND n.task_id=$2 AND t.request_id=$3`,f.recipient,f.task,idempotency).Scan(&id,&created,&unread);e!=nil{return e}
		if unread!=(phase!="read"){return fmt.Errorf("%s unexpected inbox read state",phase)}
		event:=quietdelivery.ProspectiveInAppEvent{Scope:seed.Binding.Scope,Recipient:f.recipient,Source:"task",NotificationID:id,CreatedAtMicros:created.UnixMicro()}
		dispatchID,e:=event.DispatchID();if e!=nil{return e}
		var permits int;var digest string
		if e=db.QueryRow(ctx,`SELECT count(*),COALESCE(max(encode(permit_binding_sha256,'hex')),'') FROM phara_quiet_prospective_permit_epochs WHERE dispatch_id=$1::uuid AND surface='in-app' AND delivery_epoch=$2::uuid`,dispatchID,seed.Binding.DeliveryEpoch).Scan(&permits,&digest);e!=nil{return e}
		expectPermit:=1;expectWrites,expectAcks,expectMutation:=int64(0),int64(0),int64(0)
		switch phase{case "dnd","quiet":expectPermit=0;case "read","revoke","session":expectMutation=1;case "replay":expectWrites,expectAcks=1,1;case "expired":expectWrites=1}
		if count.attempts.Load()!=1||permits!=expectPermit||count.writes.Load()!=expectWrites||count.acks.Load()!=expectAcks||count.mutations.Load()!=expectMutation||count.rechecks.Load()!=expectMutation{return fmt.Errorf("%s attempts=%d permits=%d writes=%d acks=%d mutations=%d rechecks=%d",phase,count.attempts.Load(),permits,count.writes.Load(),count.acks.Load(),count.mutations.Load(),count.rechecks.Load())}
		if len(acks)!=int(expectAcks){return fmt.Errorf("%s callback count mismatch",phase)}
		if expectAcks==1{ack:=<-acks;if ack.DispatchID!=dispatchID||ack.PermitDigest!=digest{return errProspectivePolicy}}
		var visible bool
		if e=db.QueryRow(ctx,"SELECT EXISTS(SELECT 1 FROM phara_visible_task_notifications WHERE id=$1 AND account_id=$2)",id,f.recipient).Scan(&visible);e!=nil||visible!=(phase!="revoke"){return fmt.Errorf("%s unexpected visibility %v",phase,e)}
		if phase=="revoke"{if e=changeMembership(ctx,true);e!=nil{return e}}
		fmt.Printf("NEGATIVE_BROWSER_PHASE %s permits=%d writes=%d acks=%d inbox_row=true unread=%t\n",phase,permits,expectWrites,expectAcks,unread)
		state.Store(workspaceNegativeState{Phase:phase,Done:true})
		select{case got:=<-done:if got!=phase{return errProspectivePolicy};case<-ctx.Done():return ctx.Err()}
	}
	return nil
}
