//go:build phara_quiet_pair_fixture

package messenger

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/auth"
	"phara/internal/platform"
	"phara/internal/schema13"
)
func TestProspectiveEpochActualVirginClosurePair(t *testing.T){
	if os.Getenv("PHARA_QUIET_VIRGIN_PAIR_FIXTURE")!="1"||os.Getenv("GITHUB_ACTIONS")!="true"||os.Getenv("RUNNER_ENVIRONMENT")!="github-hosted"{t.Skip("separate marked hosted virgin pair")}
	ctx,cancel:=context.WithTimeout(t.Context(),50*time.Second);defer cancel()
	connect:=func(host,name,user,env string)*pgxpool.Pool{
		t.Helper();cfg,e:=pgxpool.ParseConfig("postgresql://"+user+"@"+host+"/"+name+"?sslmode=disable");if e!=nil||cfg.ConnConfig.Host!=host||cfg.ConnConfig.Database!=name||cfg.ConnConfig.User!=user||len(cfg.ConnConfig.Fallbacks)!=0{t.Fatal("fixture config mismatch",e)}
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
	must:=func(e error){t.Helper();if e!=nil{t.Fatal(e)}}
	// A restored-style unknown but nonempty context is not virgin. The
	// fixture removes only its own synthetic row after checking refusal.
	_,e=md.Exec(ctx,"INSERT INTO messenger_draft_quiet_fence_context VALUES(true,$1,$2,1,'unknown',NULL)",scope,platform.RandomID());must(e)
	if _,_,e=store.signProspectiveVirginWriterAbsenceReview(ctx,config);e==nil{t.Fatal("nonvirgin writer signed absence")}
	_,e=md.Exec(ctx,"DELETE FROM messenger_draft_quiet_fence_context WHERE singleton");must(e)
	p,psig,e:=store.signProspectiveVirginWriterAbsenceReview(ctx,config);must(e)
	_,e=od.Exec(ctx,"INSERT INTO phara_draft_quiet_fence_context VALUES(true,$1,$2,1,'unknown')",scope,platform.RandomID());must(e)
	if _,e=f.PrepareVirgin(ctx,p,psig);e==nil{t.Fatal("nonvirgin owner prepared")}
	_,e=od.Exec(ctx,"DELETE FROM phara_draft_quiet_fence_context WHERE singleton");must(e)
	prepared,e:=f.PrepareVirgin(ctx,p,psig);must(e)
	var clean bool
	must(od.QueryRow(ctx,"SELECT NOT EXISTS(SELECT 1 FROM phara_draft_quiet_fence_context) AND NOT EXISTS(SELECT 1 FROM phara_draft_quiet_fence_outbox) AND NOT EXISTS(SELECT 1 FROM phara_quiet_prospective_epochs)").Scan(&clean));if !clean{t.Fatal("prepare wrote closure")}
	if _,_,e=f.ApproveVirgin(ctx,p,psig,prepared,false);e==nil{t.Fatal("wrong fresh password approved")}
	must(od.QueryRow(ctx,"SELECT NOT EXISTS(SELECT 1 FROM phara_draft_quiet_fence_outbox) AND NOT EXISTS(SELECT 1 FROM phara_quiet_prospective_epochs)").Scan(&clean));if !clean{t.Fatal("failed auth created history")}
	a,asig,e:=f.ApproveVirgin(ctx,p,psig,prepared,true);must(e)
	must(od.QueryRow(ctx,"SELECT (SELECT count(*)=1 AND bool_and(phase='unknown' AND global_generation=1) FROM phara_draft_quiet_fence_context) AND (SELECT count(*)=1 AND bool_and(event_id=$1::uuid AND drain_state='unconfirmed' AND dead_at=occurred_at AND attempts=0 AND drain_required=0 AND drain_acknowledged=0 AND lease_id IS NULL AND inbox_received_at IS NULL) FROM phara_draft_quiet_fence_outbox) AND NOT EXISTS(SELECT 1 FROM phara_quiet_prospective_policy_fences) AND (SELECT count(*)=1 AND bool_and(committed_at IS NULL AND writer_receipt_sha256 IS NULL) FROM phara_quiet_prospective_epochs)",p.ClosureEvent).Scan(&clean));if !clean{t.Fatal("owner closure fabricated delivery or commit")}
	ar,arsig,e:=f.ResumeVirgin(ctx,p,psig,prepared);if e!=nil||ar!=a||!bytes.Equal(arsig,asig){t.Fatal("lost approval recovery not exact",e)}
	if _,_,e=f.ApproveVirgin(ctx,p,psig,prepared,true);e==nil{t.Fatal("fresh challenge replay")}
	if _,_,e=store.prepareProspectiveVirginWriterEpochReview(ctx,config,prepared.Seed,p,psig,a,make([]byte,64));e==nil{t.Fatal("forged approval created writer closure")}
	must(md.QueryRow(ctx,writerVirginEmpty).Scan(&clean));if !clean{t.Fatal("forged approval changed writer")}
	r,rsig,e:=store.prepareProspectiveVirginWriterEpochReview(ctx,config,prepared.Seed,p,psig,a,asig);must(e)
	r2,rsig2,e:=store.prepareProspectiveVirginWriterEpochReview(ctx,config,prepared.Seed,p,psig,a,asig);if e!=nil||r2!=r||!bytes.Equal(rsig2,rsig){t.Fatal("writer prepare replay changed receipt",e)}
	must(md.QueryRow(ctx,"SELECT (SELECT count(*)=1 AND bool_and(phase='unknown' AND event_id=$1::uuid) FROM messenger_draft_quiet_fence_context) AND (SELECT count(*)=1 AND bool_and(event_id=$1::uuid AND drain_state='unconfirmed' AND terminal_at=received_at AND deadline=received_at AND required=0 AND acknowledged=0) FROM messenger_draft_quiet_fence_inbox) AND (SELECT count(*)=1 AND bool_and(committed_at IS NULL AND owner_commit_sha256 IS NULL) FROM messenger_quiet_prospective_epochs)",p.ClosureEvent).Scan(&clean));if !clean{t.Fatal("writer closure fabricated ACK or commit")}
	checkWriter:=func(want bool){t.Helper();e:=pgx.BeginFunc(ctx,md,func(tx pgx.Tx)error{return lockProspectiveFenceWriterEpoch(ctx,tx,prospectiveFenceWriterConfig{Ring:ring,Seed:prepared.Seed,ReceiptKey:writer})});if (e==nil)!=want{t.Fatalf("writer admission want=%t %v",want,e)}}
	checkWriter(false)
	if _,_,e=f.CommitVirgin(ctx,p,psig,prepared,a,asig,r,make([]byte,64));e==nil{t.Fatal("forged receipt committed owner")}
	commit,commitSig,e:=f.CommitVirgin(ctx,p,psig,prepared,a,asig,r,rsig);must(e)
	checkWriter(false)
	c2,c2sig,e:=f.CommitVirgin(ctx,p,psig,prepared,a,asig,r,rsig);if e!=nil||c2!=commit||!bytes.Equal(c2sig,commitSig){t.Fatal("owner commit retry",e)}
	must(store.commitProspectiveVirginWriterEpochReview(ctx,config,prepared.Seed,p,psig,a,asig,r,rsig,commit,commitSig))
	must(store.commitProspectiveVirginWriterEpochReview(ctx,config,prepared.Seed,p,psig,a,asig,r,rsig,commit,commitSig))
	checkWriter(true)
	if _,_,e=store.signProspectiveVirginWriterAbsenceReview(ctx,config);e==nil{t.Fatal("second virgin proof reopened initialized system")}
	if _,e=f.PrepareVirgin(ctx,p,psig);e==nil{t.Fatal("second virgin owner preparation")}
	t.Log("PASS explicit fresh virgin closure, exact empty histories, no fake old delivery/receipt, lost response replay, paired pending/commit and sticky nonvirgin denial")
}
