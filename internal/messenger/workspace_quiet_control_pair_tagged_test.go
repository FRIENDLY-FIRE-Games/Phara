//go:build phara_quiet_pair_fixture

package messenger

import (
	"context"
 "bytes"
 "encoding/json"
 "fmt"
 "net/http"
 "net/http/httptest"
 "net"
 "phara/internal/quietdelivery"
	"crypto/ed25519"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/auth"
	"phara/internal/platform"
	"phara/internal/schema13"
)

// Separate fresh exact paired fixture with real virgin writer absence,
// fresh owner password/TOTP, actual writer receipt and both signed commits.
// Private signed writer transport is exercised only after actual owner admission.
func TestWorkspaceQuietControlActualPairedReview(t *testing.T){
	if os.Getenv("PHARA_WORKSPACE_QUIET_CONTROL_FIXTURE")!="1"||os.Getenv("PHARA_QUIET_FENCE_RUNTIME_FIXTURE")!="1"||os.Getenv("PHARA_QUIET_VIRGIN_PAIR_FIXTURE")!="1"||os.Getenv("GITHUB_ACTIONS")!="true"||os.Getenv("RUNNER_ENVIRONMENT")!="github-hosted"{t.Skip("separate marked hosted fence runtime pair")}
	ctx,cancel:=context.WithTimeout(t.Context(),70*time.Second);defer cancel()
	connect:=func(host,name,user,env string)*pgxpool.Pool{
		t.Helper()
		cfg,e:=pgxpool.ParseConfig("postgresql://"+user+"@"+host+"/"+name+"?sslmode=disable")
		if e!=nil||cfg.ConnConfig.Host!=host||cfg.ConnConfig.Database!=name||cfg.ConnConfig.User!=user||len(cfg.ConnConfig.Fallbacks)!=0{t.Fatal("fixture config mismatch",e)}
		cfg.ConnConfig.Password=os.Getenv(env);if len(cfg.ConnConfig.Password)!=64{t.Fatal("fixture password unavailable")}
		db,e:=pgxpool.NewWithConfig(ctx,cfg);if e!=nil{t.Fatal(e)};t.Cleanup(db.Close);return db
	}
	od:=connect("postgres","phara","phara","PHARA_PAIR_OWNER_PASSWORD");md:=connect("messenger-postgres","messenger","phara_messenger","PHARA_PAIR_WRITER_PASSWORD")
	scope:=os.Getenv("PHARA_QUIET_WRITER_SCOPE");if !platform.ValidID(scope){t.Fatal("fixture scope")}
	var ready bool
	if e:=md.QueryRow(ctx,"SELECT current_user='phara_messenger' AND current_database()='messenger' AND current_user=session_user AND (SELECT max(version) FROM messenger_schema_migrations)=13 AND EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND shobj_description(oid,'pg_database')='phara-signed-fence-synthetic-fixture') AND NOT EXISTS(SELECT 1 FROM messenger_quiet_prospective_epochs) AND NOT EXISTS(SELECT 1 FROM messenger_draft_quiet_fence_context) AND NOT EXISTS(SELECT 1 FROM messenger_channels)").Scan(&ready);e!=nil||!ready{t.Fatal("fresh writer",e)}
	if e:=schema13.Check(ctx,md,scope);e!=nil{t.Fatal(e)}
	key:=func()(ed25519.PublicKey,ed25519.PrivateKey){t.Helper();p,k,e:=ed25519.GenerateKey(nil);if e!=nil{t.Fatal(e)};return p,k}
	ticketPub,_:=key();witnessPub,witness:=key();permitPub,_:=key();ownerPub,owner:=key();writerPub,writer:=key()
	var op,wp [32]byte;copy(op[:],ownerPub);copy(wp[:],writerPub)
	release:=[32]byte{91};epoch,instance:=platform.RandomID(),platform.RandomID()
	tickets:=platform.Verifier{Scope:scope,Audience:"messenger",Keys:map[string]ed25519.PublicKey{"fixture":ticketPub}}
	f,e:=auth.NewQuietVirginEpochAdmissionFixture(ctx,od,tickets,witness,permitPub,owner,wp,release,epoch);if e!=nil{t.Fatal(e)}
	ring:=prospectiveRingAttemptConfig{Scope:scope,Incarnation:f.Incarnation,DeliveryEpoch:epoch,WriterInstance:instance,WitnessKey:witnessPub,PermitKey:permitPub,Tickets:tickets}
	config:=prospectiveEpochWriterConfig{Ring:ring,OwnerKey:op,ReceiptKey:writer,ReleaseDigest:release};store:=Store{DB:md,Scope:scope}
	p,psig,e:=store.signProspectiveVirginWriterAbsenceReview(ctx,config);if e!=nil{t.Fatal(e)}
	prepared,e:=f.PrepareVirgin(ctx,p,psig);if e!=nil{t.Fatal(e)}
	a,asig,e:=f.ApproveVirgin(ctx,p,psig,prepared,true);if e!=nil{t.Fatal(e)}
	r,rsig,e:=store.prepareProspectiveVirginWriterEpochReview(ctx,config,prepared.Seed,p,psig,a,asig);if e!=nil{t.Fatal(e)}
	commit,commitSig,e:=f.CommitVirgin(ctx,p,psig,prepared,a,asig,r,rsig);if e!=nil{t.Fatal(e)}
	if e=store.commitProspectiveVirginWriterEpochReview(ctx,config,prepared.Seed,p,psig,a,asig,r,rsig,commit,commitSig);e!=nil{t.Fatal(e)}
 seed:=prepared.Seed;d,e:=seed.Digest();if e!=nil{t.Fatal(e)}
 clientTLS,serverTLS,clientPin:=fenceRuntimePairTLS(t)
 server,e:=store.PrepareOrdinaryQuietFenceWriter(ctx,"1",OrdinaryQuietFenceWriterConfig{Seed:seed,ExpectedSeed:d,ReceiptKey:writer,WitnessPublic:witnessPub,PermitPublic:permitPub,Tickets:tickets,ClientSPKI:clientPin,TLS:serverTLS});if e!=nil{t.Fatal(e)}
 listener,e:=net.Listen("tcp4","127.0.0.1:0");if e!=nil{t.Fatal(e)}
 done:=make(chan error,1);go func(){done<-server.ServeTLS(listener,"","")}();defer func(){server.Close();<-done}()
 client,e:=quietdelivery.NewProspectiveFenceRuntimeClient(seed,clientTLS);if e!=nil{t.Fatal(e)}
 if e=client.BindLoopbackFixture(listener.Addr().String());e!=nil{t.Fatal(e)}
 fxt,e:=f.PrepareWorkspaceQuietControlHTTPFixture(ctx,seed,client);if e!=nil{t.Fatal(e)};defer fxt.Stop()
 web:=httptest.NewServer(fxt.Handler);defer web.Close()
 send:=func(method,path,origin,actor,sc string,cookie bool,body map[string]any)(int,map[string]any){
  t.Helper();var raw []byte;if body!=nil{raw,e=json.Marshal(body);if e!=nil{t.Fatal(e)}}
  req,e:=http.NewRequestWithContext(ctx,method,web.URL+path,bytes.NewReader(raw));if e!=nil{t.Fatal(e)}
  req.Header.Set("X-Phara-Account",actor);req.Header.Set("X-Phara-Presence-Scope",sc);if origin!=""{req.Header.Set("Origin",origin)};if body!=nil{req.Header.Set("Content-Type","application/json")};if cookie{req.AddCookie(&http.Cookie{Name:"phara_session",Value:fxt.Cookie})}
  response,e:=web.Client().Do(req);if e!=nil{t.Fatal(e)};defer response.Body.Close()
  var got map[string]any;_ = json.NewDecoder(response.Body).Decode(&got);return response.StatusCode,got
 }
 actor:=fmt.Sprint(fxt.Account);const route="/api/auth/personal/workspace-quiet-review"
 code,session:=send("GET","/api/auth/session","",actor,scope,true,nil)
 cap,ok:=session["workspaceQuietControl"].(map[string]any);if code!=200||!ok||cap["surface"]!="workspace-optional-alerts"||cap["accountId"]!=float64(fxt.Account){t.Fatal("actual authenticated scoped capability",code)}
 if code,_=send("GET",route,"",actor,scope,false,nil);code<400{t.Fatal("no session admitted")}
 if code,_=send("GET",route,"",fmt.Sprint(fxt.Account+1),scope,true,nil);code<400{t.Fatal("foreign account admitted")}
 if code,_=send("GET",route,"",actor,platform.RandomID(),true,nil);code<400{t.Fatal("foreign scope admitted")}
 code,snap:=send("GET",route,"",actor,scope,true,nil);if code!=200||snap["pendingWriterReceipt"]!=false||snap["surface"]!="workspace-optional-alerts"{t.Fatal("initial current scoped snapshot",code,snap)}
 now:=time.Now().UTC();minute:=now.Hour()*60+now.Minute()
 body:=map[string]any{"globalGeneration":snap["globalGeneration"],"recipientGeneration":snap["recipientGeneration"],"globalVersion":snap["globalVersion"],"personalVersion":snap["personalVersion"],"availabilityRevision":snap["availabilityRevision"],"overridden":true,"schedule":map[string]any{"enabled":true,"zone":"UTC","startMinute":(minute+1439)%1440,"endMinute":(minute+3)%1440}}
 if code,_=send("PUT",route,"http://foreign.example",actor,scope,true,body);code!=403{t.Fatal("wrong origin accepted",code)}
 code,pending:=send("PUT",route,fxt.Origin,actor,scope,true,body);if code!=202||pending["pendingWriterReceipt"]!=true||pending["recipientGeneration"]!=float64(2){t.Fatal("must not claim write receipt before real signed attachment",code,pending)}
 var confirmed map[string]any
 deadline:=time.Now().Add(10*time.Second)
 for time.Now().Before(deadline){code,confirmed=send("GET",route,"",actor,scope,true,nil);if code==200&&confirmed["pendingWriterReceipt"]==false{break};time.Sleep(50*time.Millisecond)}
 if code!=200||confirmed["pendingWriterReceipt"]!=false||confirmed["recipientGeneration"]!=float64(2){t.Fatal("actual runtime did not attach signed receipt",code,confirmed)}
 if code,_=send("PUT",route,fxt.Origin,actor,scope,true,body);code!=409{t.Fatal("stale CAS accepted",code)}
 if code,_=send("PUT","/api/auth/personal/presence-review",fxt.Origin,actor,scope,true,map[string]any{"kind":"mode","expectedVersion":1,"mode":"dnd"});code!=400{t.Fatal("unscoped global DND unexpectedly enabled",code)}
 var ownerDigest,writerDigest []byte
 if e=od.QueryRow(ctx,"SELECT writer_receipt_sha256 FROM phara_quiet_prospective_fence_events WHERE recipient_id=$1 AND generation=2 AND received_at IS NOT NULL",fxt.Account).Scan(&ownerDigest);e!=nil{t.Fatal(e)}
 if e=md.QueryRow(ctx,"SELECT receipt_sha256 FROM messenger_quiet_prospective_fence_events WHERE recipient_id=$1 AND generation=2",fxt.Account).Scan(&writerDigest);e!=nil||len(ownerDigest)!=32||!bytes.Equal(ownerDigest,writerDigest){t.Fatal("real receipt mismatch",e)}
 var coherent bool
 if e=od.QueryRow(ctx,"SELECT enabled AND overridden AND version=1 FROM phara_draft_notification_quiet_preferences WHERE account_id=$1",fxt.Account).Scan(&coherent);e!=nil||!coherent{t.Fatal("real personal policy",e)}
 t.Log("PASS actual authenticated Workspace scoped quiet control, pending 202, signed runtime writer receipt confirmation, stale/origin/foreign denial, unscoped DND denied")
}
