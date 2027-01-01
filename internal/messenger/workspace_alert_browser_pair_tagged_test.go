//go:build phara_quiet_pair_fixture

package messenger

import (
	"context"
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
// Browser fixture is paired only after this real owner admission succeeds.
func TestWorkspaceAlertActualAuthenticatedBrowserPairReview(t *testing.T){
	if os.Getenv("PHARA_WORKSPACE_ALERT_BROWSER_FIXTURE")!="1"||os.Getenv("PHARA_QUIET_VIRGIN_PAIR_FIXTURE")!="1"||os.Getenv("GITHUB_ACTIONS")!="true"||os.Getenv("RUNNER_ENVIRONMENT")!="github-hosted"{t.Skip("separate marked hosted browser pair")}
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
	browser,e:=auth.NewWorkspaceAlertBrowserFixture(ctx,f);if e!=nil{t.Fatal(e)}
	ring:=prospectiveRingAttemptConfig{Scope:scope,Incarnation:f.Incarnation,DeliveryEpoch:epoch,WriterInstance:instance,WitnessKey:witnessPub,PermitKey:permitPub,Tickets:tickets}
	config:=prospectiveEpochWriterConfig{Ring:ring,OwnerKey:op,ReceiptKey:writer,ReleaseDigest:release};store:=Store{DB:md,Scope:scope}
	p,psig,e:=store.signProspectiveVirginWriterAbsenceReview(ctx,config);if e!=nil{t.Fatal(e)}
	prepared,e:=f.PrepareVirgin(ctx,p,psig);if e!=nil{t.Fatal(e)}
	a,asig,e:=f.ApproveVirgin(ctx,p,psig,prepared,true);if e!=nil{t.Fatal(e)}
	r,rsig,e:=store.prepareProspectiveVirginWriterEpochReview(ctx,config,prepared.Seed,p,psig,a,asig);if e!=nil{t.Fatal(e)}
	commit,commitSig,e:=f.CommitVirgin(ctx,p,psig,prepared,a,asig,r,rsig);if e!=nil{t.Fatal(e)}
	if e=store.commitProspectiveVirginWriterEpochReview(ctx,config,prepared.Seed,p,psig,a,asig,r,rsig,commit,commitSig);e!=nil{t.Fatal(e)}
	if os.Getenv("PHARA_WORKSPACE_ALERT_OPTIN_FIXTURE")=="1"{if e=browser.ServeOptIn(ctx,prepared.Seed);e!=nil{t.Fatal("actual opt-in browser pair",e)};t.Log("PASS actual opt-in ordinary registered route and authenticated capability") }else if e=browser.Serve(ctx,prepared.Seed);e!=nil{t.Fatal("actual browser pair",e)}
	t.Log("PASS actual paired signed fresh epoch, actual authenticated browser lease/DOM ACK, normal committed comment source, exact reservation and unread inbox unchanged; transient only")
}
