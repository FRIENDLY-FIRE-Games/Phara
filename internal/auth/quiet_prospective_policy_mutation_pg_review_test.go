package auth

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/platform"
	"phara/internal/presence"
	"phara/internal/schema75"
)

// New independent invocation on a fresh marked actual 74 owner fixture.
// Do not run with the receiver fixture against the same database.
func TestProspectivePolicyMutationActualPostgres(t *testing.T) {
	if os.Getenv("PHARA_QUIET_POLICY_MUTATION_PG_FIXTURE")!="1" {t.Skip("isolated marked hosted fixture only")}
	if os.Getenv("GITHUB_ACTIONS")!="true"||os.Getenv("RUNNER_ENVIRONMENT")!="github-hosted"{t.Fatal("not hosted fixture")}
	ctx:=t.Context()
	cfg,e:=pgxpool.ParseConfig("postgresql://phara@/phara?host=/var/run/postgresql&sslmode=disable")
	if e!=nil||cfg.ConnConfig.Host!="/var/run/postgresql"||cfg.ConnConfig.Database!="phara"||cfg.ConnConfig.User!="phara"||len(cfg.ConnConfig.Fallbacks)!=0{t.Fatal("fixture config mismatch",e)}
	db,e:=pgxpool.NewWithConfig(ctx,cfg);if e!=nil{t.Fatal(e)};defer db.Close()
	var ready bool
	if e=db.QueryRow(ctx,"SELECT current_user='phara' AND current_database()='phara' AND current_user=session_user AND inet_client_addr() IS NULL AND (SELECT max(version) FROM phara_schema_migrations)=74 AND NOT EXISTS(SELECT 1 FROM phara_accounts) AND NOT EXISTS(SELECT 1 FROM phara_platform_config WHERE capture_enabled) AND to_regclass('public.quiet_owner_synthetic_fixture') IS NULL AND COALESCE(shobj_description((SELECT oid FROM pg_database WHERE datname=current_database()),'pg_database'),'')='phara-quiet-policy-mutation-synthetic-fixture' AND NOT EXISTS(SELECT 1 FROM phara_quiet_prospective_epochs)").Scan(&ready);e!=nil||!ready{t.Fatal("not empty marked synthetic fixture",e)}
	if e=schema75.CheckOwner(ctx,db);e!=nil{t.Fatal("exact 74 catalogue required",e)}
	exec:=func(sql string,args ...any){t.Helper();if _,e:=db.Exec(ctx,sql,args...);e!=nil{t.Fatal("fixture operation",e)}}
	var b prospectiveMutationBinding
	if e=db.QueryRow(ctx,"SELECT p.server_scope::text,e.incarnation::text FROM phara_platform_config p CROSS JOIN phara_presence_review_epoch e WHERE p.singleton AND e.singleton AND e.phase='open'").Scan(&b.Scope,&b.Incarnation);e!=nil{t.Fatal(e)}
	b.DeliveryEpoch=platform.RandomID()
	rawTokens:=map[int64]string{}
	account:=func(email string,admin bool)(int64,[]byte){
		t.Helper();var id int64
		if e:=db.QueryRow(ctx,"INSERT INTO phara_accounts(email,activated_at,is_first_admin) VALUES($1,clock_timestamp(),$2) RETURNING id",email,admin).Scan(&id);e!=nil{t.Fatal(e)}
		raw,hash:=newToken()
		rawTokens[id]=raw
		exec("INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,platform_session_id,platform_session_epoch,mfa_verified) VALUES($1,$2,clock_timestamp()+interval '5 minutes',$3,1,$4)",hash,id,platform.RandomID(),admin)
		return id,hash
	}
	// Existing M074 durable ordinary mode, without optional runtime or epoch.
	// Reconstruct the Service and re-authenticate after actual session revoke;
	// a manual choice survives, while Offline remains real lease-derived.
	ordinary,ordinaryHash:=account("ordinary-dnd@example.test",false)
	ordinaryService:=&Service{db:db,origin:"http://127.0.0.1:8080",now:time.Now}
	    if e=ordinaryService.ConfigureOrdinaryPresence(ctx,"1");e!=nil{t.Fatal("ordinary startup",e)}
    requestOwn:=func(service *Service,method,body,token string,want int,wantHeader string) {
      t.Helper()
      mux:=http.NewServeMux();service.registerOrdinaryPresence(mux)
      req:=httptest.NewRequestWithContext(ctx,method,"http://127.0.0.1:8080"+ownPresenceReviewRoute,strings.NewReader(body))
      req.Header.Set("X-Phara-Account",strconv.FormatInt(ordinary,10))
      req.Header.Set("X-Phara-Presence-Scope",b.Scope)
      req.Header.Set("Origin","http://127.0.0.1:8080")
      req.Header.Set("Content-Type","application/json")
      req.AddCookie(&http.Cookie{Name:"phara_session",Value:token})
      w:=httptest.NewRecorder();mux.ServeHTTP(w,req)
      if w.Code!=want||w.Header().Get("X-Phara-Presence-DND")!=wantHeader {t.Fatalf("actual self route response=%d header=%q want=%d %q",w.Code,w.Header().Get("X-Phara-Presence-DND"),want,wantHeader)}
    }
    oldBinaryAccepts:=func(want bool) {
      t.Helper();var ok bool
      if e=db.QueryRow(ctx,"SELECT NOT EXISTS(SELECT 1 FROM phara_presence_review_choices WHERE mode NOT IN ('available','away'))").Scan(&ok);e!=nil||ok!=want{t.Fatal("old binary startup data invariant",ok,want,e)}
    }
    requestOwn(ordinaryService,"GET","",rawTokens[ordinary],200,"")
    requestOwn(ordinaryService,"PUT",`{"kind":"mode","expectedVersion":1,"mode":"dnd"}`,rawTokens[ordinary],400,"")
    oldBinaryAccepts(true)
    if e=ordinaryService.ConfigureOrdinaryPresenceWithDND(ctx,"1","1");e!=nil{t.Fatal("explicit successor entry",e)}
    requestOwn(ordinaryService,"GET","",rawTokens[ordinary],200,"1")
	chosen,e:=ordinaryService.selectPresenceReviewModeBound(ctx,ordinary,ordinaryHash,b.Scope,1,presence.DoNotDisturb)
	if e!=nil||chosen.Mode!=presence.DoNotDisturb||chosen.Version!=2||chosen.AvailabilityRevision!=2{t.Fatal("ordinary DND selection",chosen,e)}
    oldBinaryAccepts(false)
	lease,e:=ordinaryService.registerPresenceReviewLeaseBound(ctx,ordinary,ordinaryHash,b.Scope,bytes.Repeat([]byte{7},32),true)
	if e!=nil||!platform.ValidID(lease.ID){t.Fatal("actual DND lease",e)}
	restarted:=&Service{db:db,origin:"http://127.0.0.1:8080",now:time.Now}
	if e=restarted.ConfigureOrdinaryPresence(ctx,"1");e!=nil{t.Fatal("persisted DND restart",e)}
	own,e:=restarted.readPresenceMenuReview(ctx,ordinary,ordinaryHash,b.Scope)
	if e!=nil||own.Mode!=presence.DoNotDisturb||own.Status!=presence.DND{t.Fatal("persisted DND and actual current lease",own,e)}
    requestOwn(restarted,"GET","",rawTokens[ordinary],200,"")
	if _,e=restarted.selectPresenceReviewModeBound(ctx,ordinary,ordinaryHash,b.Scope,1,presence.Available);!errors.Is(e,presence.ErrConflict){t.Fatal("stale DND clearing accepted",e)}
	exec("DELETE FROM phara_web_sessions WHERE token_hash=$1",ordinaryHash)
	if _,e=restarted.selectPresenceReviewModeBound(ctx,ordinary,ordinaryHash,b.Scope,2,presence.Available);e==nil{t.Fatal("revoked session cleared DND")}
	_,freshHash:=newToken()
	exec("INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,platform_session_id,platform_session_epoch,mfa_verified) VALUES($1,$2,clock_timestamp()+interval '5 minutes',$3,1,false)",freshHash,ordinary,platform.RandomID())
	if _,e=restarted.heartbeatPresenceReviewLeaseBound(ctx,ordinary,ordinaryHash,b.Scope,lease,1,true);e==nil{t.Fatal("revoked lease heartbeat succeeded")}
	own,e=restarted.readPresenceMenuReview(ctx,ordinary,freshHash,b.Scope)
	if e!=nil||own.Mode!=presence.DoNotDisturb||own.Status!=presence.Offline{t.Fatal("DND persisted but revoked lease offline",own,e)}
	chosen,e=restarted.selectPresenceReviewModeBound(ctx,ordinary,freshHash,b.Scope,2,presence.ManualAway)
	if e!=nil||chosen.Mode!=presence.ManualAway||chosen.AvailabilityRevision!=3||chosen.Version!=3{t.Fatal("authorized DND clear to manual Away",chosen,e)}
    oldBinaryAccepts(true)
    if _,e=restarted.selectPresenceReviewModeBound(ctx,ordinary,freshHash,b.Scope,3,presence.DoNotDisturb);!errors.Is(e,presence.ErrInvalid){t.Fatal("bridge allowed re-entry",e)}
	restartedAgain:=&Service{db:db}
	if e=restartedAgain.ConfigureOrdinaryPresence(ctx,"1");e!=nil{t.Fatal("manual Away restart",e)}
	own,e=restartedAgain.readPresenceMenuReview(ctx,ordinary,freshHash,b.Scope)
	if e!=nil||own.Mode!=presence.ManualAway||own.Status!=presence.Offline{t.Fatal("manual Away persistence",own,e)}
	if _,e=restartedAgain.registerPresenceReviewLeaseBound(ctx,ordinary,freshHash,b.Scope,bytes.Repeat([]byte{8},32),true);e!=nil{t.Fatal("actual fresh Away lease",e)}
	own,e=restartedAgain.readPresenceMenuReview(ctx,ordinary,freshHash,b.Scope)
	if e!=nil||own.Mode!=presence.ManualAway||own.Status!=presence.Away{t.Fatal("manual Away survives actual interaction",own,e)}
	t.Log("PASS DND bridge default OFF header/entry, old binary invariant, explicit successor opt-in, bridge restart/read/exit, manual Away, current lease, revoke and stale CAS")
	member,memberHash:=account("mutation-member@example.test",false)
	admin,adminHash:=account("mutation-admin@example.test",true)
	oldEvent:=platform.RandomID()
	exec("INSERT INTO phara_draft_quiet_fence_outbox(event_id,server_scope,incarnation,kind,recipient_id,generation,drain_state,drain_terminal_at) VALUES($1,$2,$3,'global',0,123,'unconfirmed',clock_timestamp())",oldEvent,b.Scope,b.Incarnation)
	// Synthetic admitted epoch and initial projections only in the marker
	// fixture. The review functions cannot create or approve these rows.
	exec("INSERT INTO phara_quiet_prospective_epochs(delivery_epoch,server_scope,presence_incarnation,predecessor_event,predecessor_disposition,approval_nonce,actor_id,session_hash,session_epoch,authority_revision,challenge_hash,intent_hash,release_manifest_sha256,prior_writer_closure_sha256,policy_snapshot_sha256,approved_at,expires_at,writer_receipt_sha256,committed_at) VALUES($1,$2,$3,$4,'unconfirmed',$5,$6,$7,1,0,$8,$8,$8,$8,$8,clock_timestamp()-interval '5 seconds',clock_timestamp()+interval '1 minute',$9,clock_timestamp())",b.DeliveryEpoch,b.Scope,b.Incarnation,oldEvent,platform.RandomID(),admin,adminHash,bytes.Repeat([]byte{1},32),bytes.Repeat([]byte{2},32))
	exec("INSERT INTO phara_presence_review_choices(account_id,mode) VALUES($1,'available')",member)
	if e=pgx.BeginFunc(ctx,db,func(tx pgx.Tx)error{
		p,e:=lockProspectivePolicyActual(ctx,tx,b.Scope,b.Incarnation,b.DeliveryEpoch,member);if e!=nil{return e}
		_,e=tx.Exec(ctx,"INSERT INTO phara_quiet_prospective_policy_fences(delivery_epoch,recipient_id,generation,policy_binding_sha256,projected_at) VALUES($1,0,1,$2,clock_timestamp()),($1,$3,1,$4,clock_timestamp())",b.DeliveryEpoch,p.GlobalDigest[:],member,p.RecipientDigest[:]);return e
	});e!=nil{t.Fatal(e)}
    // Runtime disabled while an enrolled committed map exists: ordinary
    // mutation cannot bypass the signed owner generation.
    if _,e=restartedAgain.selectPresenceReviewModeBound(ctx,member,memberHash,b.Scope,1,presence.ManualAway);e==nil{t.Fatal("enrolled account bypassed signed mutation")}
    s:=&Service{db:db}
	snapshot:=func()prospectivePolicySnapshot{
		t.Helper();var p prospectivePolicySnapshot
		if e:=pgx.BeginFunc(ctx,db,func(tx pgx.Tx)error{var e error;p,e=lockProspectivePolicyCurrent(ctx,tx,b.Scope,b.Incarnation,b.DeliveryEpoch,member);return e});e!=nil{t.Fatal("actual snapshot",e)}
		return p
	}
	expect:=func(p prospectivePolicySnapshot)prospectiveRecipientExpectation{return prospectiveRecipientExpectation{GlobalGeneration:p.GlobalGeneration,RecipientGeneration:p.RecipientGeneration,GlobalVersion:p.Global.Version,PersonalVersion:p.Recipient.PersonalVersion,AvailabilityRevision:p.Recipient.AvailabilityRevision}}
	checkEvents:=func(want int){
		t.Helper();var n int;var noReceipt bool
		if e:=db.QueryRow(ctx,"SELECT count(*),COALESCE(bool_and(writer_receipt_sha256 IS NULL AND received_at IS NULL),true) FROM phara_quiet_prospective_fence_events").Scan(&n,&noReceipt);e!=nil||n!=want||!noReceipt{t.Fatalf("events=%d want=%d receipts absent=%t %v",n,want,noReceipt,e)}
	}
	deny:=func(e error){t.Helper();if e==nil{t.Fatal("unexpected mutation success")}}
	must:=func(e error){t.Helper();if e!=nil{t.Fatal("mutation failed",e)}}
	allowed:=func(p prospectivePolicySnapshot,want bool){t.Helper();got,e:=p.permitsOptional(p.ObservedAt.Add(500*time.Millisecond));if e!=nil||got!=want{t.Fatalf("policy allowed=%t want=%t %v",got,want,e)}}
	p:=snapshot();allowed(p,true)
	stale:=expect(p)
	must(s.selectProspectiveModeReview(ctx,b,member,memberHash,stale,1,presence.DoNotDisturb))
	p=snapshot();if p.RecipientGeneration!=2||p.Recipient.AvailabilityRevision!=2||p.Recipient.Mode!="dnd"{t.Fatal("DND projection did not advance")};allowed(p,false);checkEvents(1)
	deny(s.selectProspectiveModeReview(ctx,b,member,memberHash,stale,1,presence.ManualAway))
	must(s.selectProspectiveModeReview(ctx,b,member,memberHash,expect(p),2,presence.DoNotDisturb));checkEvents(1)
	must(s.selectProspectiveModeReview(ctx,b,member,memberHash,expect(p),2,presence.ManualAway))
	p=snapshot();if p.RecipientGeneration!=3||p.Recipient.AvailabilityRevision!=3||p.Recipient.Mode!="away"{t.Fatal("DND exit projection did not advance")};allowed(p,true);checkEvents(2)
	must(s.selectProspectiveModeReview(ctx,b,member,memberHash,expect(p),3,presence.Available))
	p=snapshot();if p.RecipientGeneration!=4||p.Recipient.AvailabilityRevision!=3{t.Fatal("Available/Away binding or availability revision incorrect")};checkEvents(3)
	// Real global wall-clock quiet schedule, global generation only.
	now:=time.Now().UTC();minute:=now.Hour()*60+now.Minute()
	quiet:=prospectiveSchedule{Enabled:true,Zone:"UTC",Start:(minute+1380)%1440,End:(minute+60)%1440}
	disabled:=prospectiveSchedule{Zone:"UTC"}
	global:=prospectiveGlobalExpectation{Generation:p.GlobalGeneration,Version:p.Global.Version}
	deny(s.saveProspectiveGlobalDefaultReview(ctx,b,member,memberHash,global,quiet))
	must(s.saveProspectiveGlobalDefaultReview(ctx,b,admin,adminHash,global,quiet))
	p=snapshot();if p.GlobalGeneration!=2||p.RecipientGeneration!=4||p.Global.Version!=2{t.Fatal("global generation not isolated")};allowed(p,false);checkEvents(4)
	var audited int
	if e=db.QueryRow(ctx,"SELECT count(*) FROM phara_audit_events WHERE actor_id=$1 AND action='settings.notification-quiet-hours-default' AND outcome='success'",admin).Scan(&audited);e!=nil||audited!=1{t.Fatal("global change audit missing",e)}
	deny(s.saveProspectiveGlobalDefaultReview(ctx,b,admin,adminHash,global,disabled))
	deny(s.saveProspectiveRecipientPolicyReview(ctx,b,member,adminHash,expect(p),true,disabled))
	must(s.saveProspectiveRecipientPolicyReview(ctx,b,member,memberHash,expect(p),true,disabled))
	p=snapshot();if p.Recipient.PersonalVersion!=1||p.RecipientGeneration!=5||p.GlobalGeneration!=2{t.Fatal("personal projection not isolated")};allowed(p,true);checkEvents(5)
	// Transaction rollback includes actual policy, generation and event.
	forced:=errors.New("fixture outer rollback")
	if e=pgx.BeginFunc(ctx,db,func(tx pgx.Tx)error{if e:=mutateProspectiveRecipientPolicyTx(ctx,tx,b,member,memberHash,expect(p),false,disabled);e!=nil{return e};return forced});!errors.Is(e,forced){t.Fatal("did not reach outer failure",e)}
	post:=snapshot();if post.Recipient!=p.Recipient||post.RecipientGeneration!=p.RecipientGeneration||post.RecipientDigest!=p.RecipientDigest{t.Fatal("policy or map escaped rollback")};checkEvents(5)
	// Existing map or history tamper, missing map, stale/foreign epoch deny;
	// no new projection or success can be fabricated by these requests.
	foreign:=b;foreign.DeliveryEpoch=platform.RandomID()
	deny(s.saveProspectiveRecipientPolicyReview(ctx,foreign,member,memberHash,expect(p),false,disabled))
	foreign=b;foreign.Scope=platform.RandomID()
	deny(s.saveProspectiveRecipientPolicyReview(ctx,foreign,member,memberHash,expect(p),false,disabled))
	exec("UPDATE phara_quiet_prospective_policy_fences SET policy_binding_sha256=decode(repeat('44',32),'hex') WHERE delivery_epoch=$1 AND recipient_id=$2",b.DeliveryEpoch,member)
	deny(s.saveProspectiveRecipientPolicyReview(ctx,b,member,memberHash,expect(p),false,disabled))
	exec("UPDATE phara_quiet_prospective_policy_fences SET policy_binding_sha256=$3 WHERE delivery_epoch=$1 AND recipient_id=$2",b.DeliveryEpoch,member,p.RecipientDigest[:])
	var original []byte
	if e=db.QueryRow(ctx,"SELECT event_sha256 FROM phara_quiet_prospective_fence_events WHERE delivery_epoch=$1 AND recipient_id=$2 AND generation=$3",b.DeliveryEpoch,member,p.RecipientGeneration).Scan(&original);e!=nil{t.Fatal(e)}
	exec("UPDATE phara_quiet_prospective_fence_events SET event_sha256=decode(repeat('55',32),'hex') WHERE delivery_epoch=$1 AND recipient_id=$2 AND generation=$3",b.DeliveryEpoch,member,p.RecipientGeneration)
	deny(s.saveProspectiveRecipientPolicyReview(ctx,b,member,memberHash,expect(p),false,disabled))
	exec("UPDATE phara_quiet_prospective_fence_events SET event_sha256=$4 WHERE delivery_epoch=$1 AND recipient_id=$2 AND generation=$3",b.DeliveryEpoch,member,p.RecipientGeneration,original)
	var projectedAt time.Time
	if e=db.QueryRow(ctx,"SELECT projected_at FROM phara_quiet_prospective_policy_fences WHERE delivery_epoch=$1 AND recipient_id=$2",b.DeliveryEpoch,member).Scan(&projectedAt);e!=nil{t.Fatal(e)}
	exec("DELETE FROM phara_quiet_prospective_policy_fences WHERE delivery_epoch=$1 AND recipient_id=$2",b.DeliveryEpoch,member)
	deny(s.saveProspectiveRecipientPolicyReview(ctx,b,member,memberHash,expect(p),false,disabled))
	exec("INSERT INTO phara_quiet_prospective_policy_fences(delivery_epoch,recipient_id,generation,policy_binding_sha256,projected_at) VALUES($1,$2,$3,$4,$5)",b.DeliveryEpoch,member,p.RecipientGeneration,p.RecipientDigest[:],projectedAt)
		checkEvents(5)
	// Two concurrent same-expected writes: account lock and fence CAS allow
	// exactly one winner, no duplicate generation/event, no unsafe retry.
	race:=make(chan error,2)
	w:=expect(p)
	for i:=0;i<2;i++{go func(){race<-s.saveProspectiveRecipientPolicyReview(ctx,b,member,memberHash,w,false,disabled)}()}
	aerr,berr:=<-race,<-race
	if (aerr==nil)==(berr==nil){t.Fatalf("expected exactly one CAS winner: %v / %v",aerr,berr)}
	p=snapshot();if p.RecipientGeneration!=6||p.Recipient.PersonalVersion!=2||p.Recipient.Overridden{t.Fatal("race generation or policy state")};checkEvents(6)
	exec("UPDATE phara_quiet_prospective_epochs SET retired_at=clock_timestamp() WHERE delivery_epoch=$1",b.DeliveryEpoch)
	deny(s.saveProspectiveRecipientPolicyReview(ctx,b,member,memberHash,expect(p),true,disabled))
	checkEvents(6)
	t.Log("PASS actual owner policy/mode CAS, distinct monotonic maps, immutable outbox, no receipt, stale/foreign/tampered/missing/retired refusal and atomic rollback")
}

func TestProspectivePolicyFenceEventDigestBindsExactHistory(t *testing.T) {
	e:=prospectivePolicyFenceEvent{Scope:platform.RandomID(),Incarnation:platform.RandomID(),DeliveryEpoch:platform.RandomID(),EventID:platform.RandomID(),Recipient:7,Generation:2,PolicyDigest:[32]byte{1},OccurredAt:time.Now().UTC().Truncate(time.Microsecond)}
	base,err:=prospectiveFenceEventDigest(e);if err!=nil{t.Fatal(err)}
	for _,change:=range []func(*prospectivePolicyFenceEvent){
		func(x *prospectivePolicyFenceEvent){x.Scope=platform.RandomID()},
		func(x *prospectivePolicyFenceEvent){x.Incarnation=platform.RandomID()},
		func(x *prospectivePolicyFenceEvent){x.DeliveryEpoch=platform.RandomID()},
		func(x *prospectivePolicyFenceEvent){x.EventID=platform.RandomID()},
		func(x *prospectivePolicyFenceEvent){x.Recipient++},
		func(x *prospectivePolicyFenceEvent){x.Generation++},
		func(x *prospectivePolicyFenceEvent){x.PolicyDigest=[32]byte{2}},
		func(x *prospectivePolicyFenceEvent){x.OccurredAt=x.OccurredAt.Add(time.Microsecond)},
	}{
		x:=e;change(&x);other,err:=prospectiveFenceEventDigest(x);if err!=nil||other==base{t.Fatal("history field not bound",err)}
	}
	x:=e;x.Generation=1;if _,err=prospectiveFenceEventDigest(x);err==nil{t.Fatal("initial map fabricated as event")}
}
