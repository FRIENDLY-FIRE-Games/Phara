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
	"phara/internal/quietdelivery"
	"phara/internal/schema73"
)

func TestProspectiveEpochActualFreshOwnerPairedAdmission(t *testing.T){
	if os.Getenv("PHARA_QUIET_EPOCH_PAIR_FIXTURE")!="1"||os.Getenv("GITHUB_ACTIONS")!="true"||os.Getenv("RUNNER_ENVIRONMENT")!="github-hosted"{t.Skip("separate marked hosted pair")}
	ctx,cancel:=context.WithTimeout(t.Context(),40*time.Second);defer cancel()
	connect:=func(host,name,user,env string)*pgxpool.Pool{
		t.Helper();cfg,e:=pgxpool.ParseConfig("postgresql://"+user+"@"+host+"/"+name+"?sslmode=disable");if e!=nil||cfg.ConnConfig.Host!=host||cfg.ConnConfig.Database!=name||cfg.ConnConfig.User!=user||len(cfg.ConnConfig.Fallbacks)!=0{t.Fatal("fixture config mismatch",e)}
		cfg.ConnConfig.Password=os.Getenv(env);if len(cfg.ConnConfig.Password)!=64{t.Fatal("fixture password unavailable")}
		db,e:=pgxpool.NewWithConfig(ctx,cfg);if e!=nil{t.Fatal(e)};t.Cleanup(db.Close);return db
	}
	od:=connect("postgres","phara","phara","PHARA_PAIR_OWNER_PASSWORD");md:=connect("messenger-postgres","messenger","phara_messenger","PHARA_PAIR_WRITER_PASSWORD")
	scope:=os.Getenv("PHARA_QUIET_WRITER_SCOPE");if !platform.ValidID(scope){t.Fatal("fixture scope")}
	var ready bool
	if e:=md.QueryRow(ctx,"SELECT current_user='phara_messenger' AND current_database()='messenger' AND current_user=session_user AND EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND shobj_description(oid,'pg_database')='phara-signed-fence-synthetic-fixture') AND NOT EXISTS(SELECT 1 FROM messenger_quiet_prospective_epochs) AND NOT EXISTS(SELECT 1 FROM messenger_draft_quiet_fence_context) AND NOT EXISTS(SELECT 1 FROM messenger_channels)").Scan(&ready);e!=nil||!ready{t.Fatal("fresh writer",e)}
	if e:=schema73.CheckMessenger(ctx,md,scope);e!=nil{t.Fatal(e)}
	key:=func()(ed25519.PublicKey,ed25519.PrivateKey){t.Helper();p,k,e:=ed25519.GenerateKey(nil);if e!=nil{t.Fatal(e)};return p,k}
	ticketPub,_:=key();witnessPub,witness:=key();permitPub,_:=key();ownerPub,owner:=key();writerPub,writer:=key()
	var op,wp [32]byte;copy(op[:],ownerPub);copy(wp[:],writerPub)
	release:=[32]byte{91};epoch,instance:=platform.RandomID(),platform.RandomID()
	tickets:=platform.Verifier{Scope:scope,Audience:"messenger",Keys:map[string]ed25519.PublicKey{"fixture":ticketPub}}
	f,e:=auth.NewQuietEpochAdmissionFixture(ctx,od,tickets,witness,permitPub,owner,wp,release,epoch);if e!=nil{t.Fatal(e)}
	exec:=func(q string,args ...any){t.Helper();if _,e:=md.Exec(ctx,q,args...);e!=nil{t.Fatal(e)}}
	exec("INSERT INTO messenger_draft_quiet_fence_inbox(event_id,server_scope,incarnation,kind,recipient_id,generation,body_hash,deadline,drain_state,terminal_at) VALUES($1,$2,$3,'global',0,$4,$5,clock_timestamp(),'unconfirmed',clock_timestamp())",f.Predecessor,scope,f.PriorIncarnation,f.Generation,bytes.Repeat([]byte{7},32))
	exec("INSERT INTO messenger_draft_quiet_fence_context VALUES(true,$1,$2,$3,'unknown',$4)",scope,f.PriorIncarnation,f.Generation,f.Predecessor)
	ring:=prospectiveRingAttemptConfig{Scope:scope,Incarnation:f.Incarnation,DeliveryEpoch:epoch,WriterInstance:instance,WitnessKey:witnessPub,PermitKey:permitPub,Tickets:tickets}
	config:=prospectiveEpochWriterConfig{Ring:ring,OwnerKey:op,ReceiptKey:writer,ReleaseDigest:release}
	store:=Store{DB:md,Scope:scope}
	exec("UPDATE messenger_draft_quiet_fence_context SET phase='open' WHERE singleton")
	if _,_,e=store.signProspectiveEpochClosureReview(ctx,config,f.PriorIncarnation,f.Predecessor,f.Generation);e==nil{t.Fatal("open legacy writer signed closure")}
	exec("UPDATE messenger_draft_quiet_fence_context SET phase='unknown' WHERE singleton")
	c,csig,e:=store.signProspectiveEpochClosureReview(ctx,config,f.PriorIncarnation,f.Predecessor,f.Generation);if e!=nil{t.Fatal(e)}
	p,e:=f.Prepare(ctx,c,csig);if e!=nil{t.Fatal(e)}
	var count int
	if e=od.QueryRow(ctx,"SELECT count(*) FROM phara_quiet_prospective_epochs").Scan(&count);e!=nil||count!=0{t.Fatal("prepare fabricated approval",count,e)}
	if _,_,e=f.Approve(ctx,c,csig,p,false);e==nil{t.Fatal("wrong fresh password approved")}
	if e=od.QueryRow(ctx,"SELECT count(*) FROM phara_quiet_prospective_epochs").Scan(&count);e!=nil||count!=0{t.Fatal("failed challenge wrote epoch",count,e)}
	if _,e=od.Exec(ctx,"UPDATE phara_draft_notification_quiet_policy SET version=version+1 WHERE singleton");e!=nil{t.Fatal(e)}
	if _,_,e=f.Approve(ctx,c,csig,p,true);e==nil{t.Fatal("stale policy snapshot approved")}
	p,e=f.Prepare(ctx,c,csig);if e!=nil{t.Fatal(e)}
	a,asig,e:=f.Approve(ctx,c,csig,p,true);if e!=nil{t.Fatal("real fresh password/TOTP approval",e)}
	if _,_,e=f.Approve(ctx,c,csig,p,true);e==nil{t.Fatal("challenge replay approved")}
	if e=od.QueryRow(ctx,"SELECT count(*) FROM phara_quiet_prospective_policy_fences").Scan(&count);e!=nil||count!=0{t.Fatal("pending owner created maps",count,e)}
	if _,_,e=store.prepareProspectiveWriterEpochReview(ctx,config,p.Seed,c,csig,a,make([]byte,64));e==nil{t.Fatal("forged owner approval prepared writer")}
	r,rsig,e:=store.prepareProspectiveWriterEpochReview(ctx,config,p.Seed,c,csig,a,asig);if e!=nil{t.Fatal(e)}
	r2,rsig2,e:=store.prepareProspectiveWriterEpochReview(ctx,config,p.Seed,c,csig,a,asig);if e!=nil||r2!=r||!bytes.Equal(rsig,rsig2){t.Fatal("non-idempotent writer prepare",e)}
	checkWriter:=func(want bool){t.Helper();e:=pgx.BeginFunc(ctx,md,func(tx pgx.Tx)error{
		return lockProspectiveFenceWriterEpoch(ctx,tx,prospectiveFenceWriterConfig{Ring:ring,Seed:p.Seed,ReceiptKey:writer})
	});if (e==nil)!=want{t.Fatalf("writer epoch admission want=%t %v",want,e)}}
	checkWriter(false)
	if _,_,e=f.Commit(ctx,c,csig,p,a,asig,r,make([]byte,64));e==nil{t.Fatal("forged writer receipt committed owner")}
	commit,commitSig,e:=f.Commit(ctx,c,csig,p,a,asig,r,rsig);if e!=nil{t.Fatal(e)}
	checkWriter(false)
	c2,c2sig,e:=f.Commit(ctx,c,csig,p,a,asig,r,rsig);if e!=nil||c2!=commit||!bytes.Equal(c2sig,commitSig){t.Fatal("owner commit replay differed",e)}
	if e=store.commitProspectiveWriterEpochReview(ctx,config,p.Seed,c,csig,a,asig,r,rsig,commit,make([]byte,64));e==nil{t.Fatal("forged owner commit accepted")}
	if e=store.commitProspectiveWriterEpochReview(ctx,config,p.Seed,c,csig,a,asig,r,rsig,commit,commitSig);e!=nil{t.Fatal(e)}
	if e=store.commitProspectiveWriterEpochReview(ctx,config,p.Seed,c,csig,a,asig,r,rsig,commit,commitSig);e!=nil{t.Fatal("writer commit replay",e)}
	checkWriter(true)
	if e=od.QueryRow(ctx,"SELECT count(*) FROM phara_quiet_prospective_epochs WHERE committed_at IS NOT NULL AND writer_receipt_sha256 IS NOT NULL").Scan(&count);e!=nil||count!=1{t.Fatal("exact owner commit",count,e)}
	if e=md.QueryRow(ctx,"SELECT count(*) FROM messenger_quiet_prospective_epochs WHERE committed_at IS NOT NULL AND owner_commit_sha256 IS NOT NULL").Scan(&count);e!=nil||count!=1{t.Fatal("exact writer commit",count,e)}
	t.Log("PASS actual fresh password/TOTP pending owner, signed closure, writer durable prepare/receipt, owner verified commit, writer exact commit and replay")
}
