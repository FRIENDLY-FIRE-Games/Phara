//go:build phara_quiet_pair_fixture

package messenger

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"phara/internal/auth"
	"phara/internal/platform"
	"phara/internal/presence"
	"phara/internal/quietdelivery"
	"phara/internal/schema73"
)
func TestProspectiveFenceActualPairedReceipt(t *testing.T){
	if os.Getenv("PHARA_QUIET_FENCE_PAIR_FIXTURE")!="1"||os.Getenv("GITHUB_ACTIONS")!="true"||os.Getenv("RUNNER_ENVIRONMENT")!="github-hosted"{t.Skip("exact separate hosted marked pair")}
	ctx,cancel:=context.WithTimeout(t.Context(),40*time.Second);defer cancel()
	connect:=func(host,name,user,env string)*pgxpool.Pool{
		t.Helper();cfg,e:=pgxpool.ParseConfig("postgresql://"+user+"@"+host+"/"+name+"?sslmode=disable");if e!=nil||cfg.ConnConfig.Host!=host||cfg.ConnConfig.Database!=name||cfg.ConnConfig.User!=user||len(cfg.ConnConfig.Fallbacks)!=0{t.Fatal("fixture config mismatch",e)}
		cfg.ConnConfig.Password=os.Getenv(env);if len(cfg.ConnConfig.Password)!=64{t.Fatal("fixture password unavailable")}
		db,e:=pgxpool.NewWithConfig(ctx,cfg);if e!=nil{t.Fatal(e)};t.Cleanup(db.Close);return db
	}
	od:=connect("postgres","phara","phara","PHARA_PAIR_OWNER_PASSWORD")
	md:=connect("messenger-postgres","messenger","phara_messenger","PHARA_PAIR_WRITER_PASSWORD")
	scope:=os.Getenv("PHARA_QUIET_WRITER_SCOPE");if !platform.ValidID(scope){t.Fatal("fixture scope")}
	var ready bool
	if e:=md.QueryRow(ctx,"SELECT current_user='phara_messenger' AND current_database()='messenger' AND current_user=session_user AND EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND shobj_description(oid,'pg_database')='phara-signed-fence-synthetic-fixture') AND NOT EXISTS(SELECT 1 FROM messenger_quiet_prospective_epochs) AND NOT EXISTS(SELECT 1 FROM messenger_channels)").Scan(&ready);e!=nil||!ready{t.Fatal("fresh exact writer",e)}
	if e:=schema73.CheckMessenger(ctx,md,scope);e!=nil{t.Fatal(e)}
	key:=func()(ed25519.PublicKey,ed25519.PrivateKey){t.Helper();p,k,e:=ed25519.GenerateKey(nil);if e!=nil{t.Fatal(e)};return p,k}
	ticketPub,_:=key();witnessPub,witness:=key();permitPub,_:=key();_,ownerKey:=key();writerPub,writerKey:=key()
	tickets:=platform.Verifier{Scope:scope,Audience:"messenger",Keys:map[string]ed25519.PublicKey{"fixture":ticketPub}}
	f,e:=auth.NewQuietFencePairReviewFixture(ctx,od,tickets,witness,permitPub,ownerKey,writerPub,platform.RandomID());if e!=nil{t.Fatal(e)}
	b:=f.Seed.Binding;h,e:=f.Seed.Digest();if e!=nil{t.Fatal(e)}
	exec:=func(q string,args ...any){t.Helper();if _,e:=md.Exec(ctx,q,args...);e!=nil{t.Fatal(e)}}
	exec("INSERT INTO messenger_draft_quiet_fence_inbox(event_id,server_scope,incarnation,kind,recipient_id,generation,body_hash,deadline,drain_state,terminal_at) VALUES($1,$2,$3,'global',0,123,$4,clock_timestamp(),'unconfirmed',clock_timestamp())",f.PreviousEvent,scope,b.Incarnation,bytes.Repeat([]byte{1},32))
	exec("INSERT INTO messenger_quiet_prospective_epochs(delivery_epoch,server_scope,presence_incarnation,predecessor_event,predecessor_disposition,approval_nonce,owner_approval_sha256,release_manifest_sha256,prior_writer_closure_sha256,policy_snapshot_sha256,writer_instance,prepared_at,expires_at,owner_commit_sha256,committed_at) VALUES($1,$2,$3,$4,'unconfirmed',$5,$6,$6,$6,$7,$8,clock_timestamp()-interval '10 seconds',clock_timestamp()+interval '1 minute',$9,clock_timestamp())",b.DeliveryEpoch,scope,b.Incarnation,f.PreviousEvent,platform.RandomID(),bytes.Repeat([]byte{2},32),h[:],b.WriterInstance,bytes.Repeat([]byte{3},32))
	for _,target:=range f.Seed.Targets{exec("INSERT INTO messenger_quiet_prospective_policy_fences(delivery_epoch,recipient_id,generation,policy_binding_sha256,phase,projected_at) VALUES($1,$2,1,$3,'current',clock_timestamp())",b.DeliveryEpoch,target.Recipient,target.PolicyDigest[:])}
	ring:=prospectiveRingAttemptConfig{Scope:scope,Incarnation:b.Incarnation,DeliveryEpoch:b.DeliveryEpoch,WriterInstance:b.WriterInstance,WitnessKey:witnessPub,PermitKey:permitPub,Tickets:tickets}
	config:=prospectiveFenceWriterConfig{Ring:ring,Seed:f.Seed,ReceiptKey:writerKey}
	store:=Store{DB:md,Scope:scope}
	must:=func(e error){t.Helper();if e!=nil{t.Fatal(e)}}
	gd,_:=f.Seed.Initial(0);rd,_:=f.Seed.Initial(f.Recipient)
	permit:=quietdelivery.ProspectiveRingPermit{Recipient:f.Recipient,GlobalGeneration:1,RecipientGeneration:1,GlobalDigest:hex.EncodeToString(gd[:]),RecipientDigest:hex.EncodeToString(rd[:])}
	fenceCheck:=func(want bool){t.Helper();e:=pgx.BeginFunc(ctx,md,func(tx pgx.Tx)error{return lockProspectiveWriterFence(ctx,tx,ring,permit)});if (e==nil)!=want{t.Fatalf("writer fence expected %t: %v",want,e)}}
	fenceCheck(true)
	must(f.SetMode(ctx,1,1,1,presence.DoNotDisturb))
	must(f.SetMode(ctx,2,2,2,presence.ManualAway))
	if _,_,e=f.Sign(ctx,3);e==nil{t.Fatal("owner signed later without earlier receipt")}
	event,sig,e:=f.Sign(ctx,2);must(e)
	if r,ws,e:=store.applyProspectiveFenceDeliveryReview(ctx,config,event,make([]byte,64));e==nil||len(ws)!=0||!r.ReceivedAt.IsZero(){t.Fatal("invalid owner signature applied")}
	r,ws,e:=store.applyProspectiveFenceDeliveryReview(ctx,config,event,sig);must(e);fenceCheck(false)
	mustReceipt:=func(r quietdelivery.ProspectiveFenceReceipt,ws []byte){t.Helper();if _,e:=quietdelivery.ProspectiveFenceReceiptDigest(f.Seed,event,r,ws);e!=nil{t.Fatal("receipt signature",e)}}
	mustReceipt(r,ws)
	r2,ws2,e:=store.applyProspectiveFenceDeliveryReview(ctx,config,event,sig);must(e)
	if r2!=r||!bytes.Equal(ws,ws2){t.Fatal("exact replay changed durable receipt")}
	if e=f.Attach(ctx,event,sig,r,make([]byte,64));e==nil{t.Fatal("forged receipt attached")}
	must(f.Attach(ctx,event,sig,r,ws));must(f.Attach(ctx,event,sig,r,ws))
	olderEvent,olderSig:=event,sig
	event,sig,e=f.Sign(ctx,3);must(e)
	r,ws,e=store.applyProspectiveFenceDeliveryReview(ctx,config,event,sig);must(e);mustReceipt(r,ws);must(f.Attach(ctx,event,sig,r,ws))
	if _,_,e=store.applyProspectiveFenceDeliveryReview(ctx,config,olderEvent,olderSig);e==nil{t.Fatal("historical replay accepted")}
	permit.RecipientGeneration=3;permit.RecipientDigest=hex.EncodeToString(event.Event.PolicyDigest[:]);fenceCheck(true)
	var n int
	if e=od.QueryRow(ctx,"SELECT count(*) FROM phara_quiet_prospective_fence_events WHERE writer_receipt_sha256 IS NOT NULL AND received_at IS NOT NULL").Scan(&n);e!=nil||n!=2{t.Fatal("owner receipt count",n,e)}
	if e=md.QueryRow(ctx,"SELECT count(*) FROM messenger_quiet_prospective_fence_events").Scan(&n);e!=nil||n!=2{t.Fatal("writer receipt count",n,e)}
	// Synthetic owner-signed gap can never fabricate missing precursor.
	gap:=event;gap.Event.Generation=5;gap.Event.EventID=platform.RandomID();gap.Event.PolicyDigest=[32]byte{99};gap.Event.OccurredAt=time.Now()
	gap.EventDigest,e=quietdelivery.ProspectivePolicyFenceDigest(gap.Event);must(e)
	gap.PreviousPolicyDigest=event.Event.PolicyDigest;gap.PreviousEventDigest=event.EventDigest
	gap.PreviousReceiptDigest,e=quietdelivery.ProspectiveFenceReceiptDigest(f.Seed,event,r,ws);must(e)
	gs,e:=quietdelivery.SignProspectiveFence(f.Seed,gap,ownerKey);must(e)
	if _,_,e=store.applyProspectiveFenceDeliveryReview(ctx,config,gap,gs);e==nil{t.Fatal("gap acknowledged")}
	fenceCheck(false)
	if _,_,e=store.applyProspectiveFenceDeliveryReview(ctx,config,event,sig);e==nil{t.Fatal("unknown projection reopened by retry")}
	if e=md.QueryRow(ctx,"SELECT count(*) FROM messenger_quiet_prospective_fence_events").Scan(&n);e!=nil||n!=2{t.Fatal("gap fabricated durable receipt",n,e)}
	t.Log("PASS actual owner mutations, signed immutable delivery, real writer projection/receipt, owner exact attachment, replay/gap/sticky denial and old permit invalidation")
}
