//go:build phara_quiet_pair_fixture

package messenger

import (
 "bytes"
 "context"
 "crypto/ed25519"
 "encoding/hex"
 "net"
 "os"
 "testing"
 "time"

 "github.com/jackc/pgx/v5/pgxpool"
 "phara/internal/auth"
 "phara/internal/platform"
 "phara/internal/quietdelivery"
 "phara/internal/schema13"
)
func TestProspectiveVirginOperatorActualHTTPSPair(t *testing.T){
 if os.Getenv("PHARA_QUIET_VIRGIN_OPERATOR_FIXTURE")!="1"||os.Getenv("PHARA_QUIET_VIRGIN_PAIR_FIXTURE")!="1"||os.Getenv("GITHUB_ACTIONS")!="true"||os.Getenv("RUNNER_ENVIRONMENT")!="github-hosted"{t.Skip("separate marked hosted owner operator pair")}
 ctx,cancel:=context.WithTimeout(t.Context(),70*time.Second);defer cancel()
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
 release:=[32]byte{96};epoch,instance:=platform.RandomID(),platform.RandomID()
 tickets:=platform.Verifier{Scope:scope,Audience:"messenger",Keys:map[string]ed25519.PublicKey{"fixture":ticketPub}}
 f,e:=auth.NewQuietVirginEpochAdmissionFixture(ctx,od,tickets,witness,permitPub,owner,wp,release,epoch);if e!=nil{t.Fatal(e)}
 pin:=quietdelivery.VirginEpochPin{Binding:quietdelivery.ProspectiveFenceBinding{Scope:scope,Incarnation:f.Incarnation,DeliveryEpoch:epoch,WriterInstance:instance},OwnerKey:op,WriterKey:wp,ReleaseDigest:release}
 store:=Store{DB:md,Scope:scope};clientTLS,serverTLS,clientPin:=fenceRuntimePairTLS(t)
 server,e:=store.PrepareOrdinaryVirginEpochWriter(ctx,"1",OrdinaryVirginEpochWriterConfig{Pin:pin,ReceiptKey:writer,WitnessPublic:witnessPub,PermitPublic:permitPub,Tickets:tickets,ClientSPKI:clientPin,TLS:serverTLS});if e!=nil{t.Fatal(e)}
 listener,e:=net.Listen("tcp4","127.0.0.1:8446");if e!=nil{t.Fatal(e)}
 done:=make(chan error,1);go func(){done<-server.ServeTLS(listener,"","")}();defer func(){server.Close();<-done}()
 badTLS:=clientTLS;badTLS.OwnerSPKI[0]^=1
 bad,e:=quietdelivery.NewVirginEpochClient(pin,badTLS);if e!=nil{t.Fatal(e)};defer bad.Close()
 if _,e=bad.Absence(ctx);e==nil{t.Fatal("wrong TLS accepted")}
 fixture,e:=f.NewVirginOperatorFixture(ctx,pin,clientTLS);if e!=nil{t.Fatal(e)};defer fixture.Close()
 if got,e:=fixture.Capability(ctx,pin,false);e!=nil||!got{t.Fatal("actual owner console capability",e)}
 if got,e:=fixture.Capability(ctx,pin,true);e!=nil||got{t.Fatal("foreign console capability exposed",e)}
 t.Log("PASS actual authenticated current owner console capability and foreign denial")
 req:=func(action,challenge string,foreign,wrongOrigin bool)(int,string,string){t.Helper();status,c,seed,e:=fixture.Request(ctx,action,challenge,foreign,wrongOrigin);if e!=nil{t.Fatal(e)};return status,c,seed}
 if code,_,_:=req("prepare","",true,false);code!=403{t.Fatalf("foreign prepare %d",code)}
 if code,_,_:=req("prepare","",false,true);code!=403{t.Fatalf("wrong origin prepare %d",code)}
 code,challenge,seed:=req("prepare","",false,false);if code!=200||!platform.ValidID(challenge)||len(seed)!=64{t.Fatal("prepare",code)}
 var clean bool
 if e=od.QueryRow(ctx,"SELECT NOT EXISTS(SELECT 1 FROM phara_quiet_prospective_epochs) AND NOT EXISTS(SELECT 1 FROM phara_draft_quiet_fence_context)").Scan(&clean);e!=nil||!clean{t.Fatal("prepare fabricated owner epoch",e)}
 if code,_,_:=req("approve",platform.RandomID(),false,false);code!=403{t.Fatal("wrong challenge",code)}
 if code,_,_:=req("resume",challenge,false,false);code!=403{t.Fatal("resume before approval",code)}
 code,_,raw:=req("approve",challenge,false,false);if code!=200||raw!=seed{t.Fatal("real approval/writer result",code)}
 var d [32]byte
 if h,e:=hex.DecodeString(raw);e!=nil||len(h)!=32{t.Fatal("summary digest")}else{copy(d[:],h)}
 exact,e:=fixture.ReadProvisioningSeed(ctx,pin,d);if e!=nil||exact.Binding!=pin.Binding||len(exact.Targets)!=3{t.Fatal("local owner exact seed",e)}
 writerExact,e:=store.ReadCommittedVirginWriterSeed(ctx,pin,d);if e!=nil||writerExact.Binding!=pin.Binding||len(writerExact.Targets)!=3{t.Fatal("local writer exact seed",e)}
 if h,e:=exact.Digest();e!=nil||h!=d{t.Fatal("owner reconstructed digest",e)}
 if h,e:=writerExact.Digest();e!=nil||h!=d{t.Fatal("writer reconstructed digest",e)}
 wrong:=d;wrong[0]^=1
 if _,e=fixture.ReadProvisioningSeed(ctx,pin,wrong);e==nil{t.Fatal("owner accepted wrong digest")}
 if _,e=store.ReadCommittedVirginWriterSeed(ctx,pin,wrong);e==nil{t.Fatal("writer accepted wrong digest")}
 badPin:=pin;badPin.ReleaseDigest[0]^=1
 if _,e=fixture.ReadProvisioningSeed(ctx,badPin,d);e==nil{t.Fatal("owner accepted wrong release")}
 if _,e=store.ReadCommittedVirginWriterSeed(ctx,badPin,d);e==nil{t.Fatal("writer accepted wrong release")}
 t.Log("PASS actual summary-only owner HTTPS response, protected local owner/writer exact committed seed recomputation, wrong digest and release denied, no export")
 var ownerDigest,writerDigest []byte
 if e=od.QueryRow(ctx,"SELECT policy_snapshot_sha256 FROM phara_quiet_prospective_epochs WHERE delivery_epoch=$1::uuid AND committed_at IS NOT NULL AND writer_receipt_sha256 IS NOT NULL AND retired_at IS NULL",epoch).Scan(&ownerDigest);e!=nil{t.Fatal(e)}
 if e=md.QueryRow(ctx,"SELECT policy_snapshot_sha256 FROM messenger_quiet_prospective_epochs WHERE delivery_epoch=$1::uuid AND committed_at IS NOT NULL AND owner_commit_sha256 IS NOT NULL AND retired_at IS NULL",epoch).Scan(&writerDigest);e!=nil||!bytes.Equal(ownerDigest,d[:])||!bytes.Equal(writerDigest,d[:]){t.Fatal("paired durable seed mismatch",e)}
 if code,_,_:=req("approve",challenge,false,false);code!=403{t.Fatal("approval replay",code)}
 code,_,again:=req("resume",challenge,false,false);if code!=200||raw!=again{t.Fatal("exact resume",code)}
 if e=od.QueryRow(ctx,"SELECT NOT EXISTS(SELECT 1 FROM phara_quiet_prospective_fence_events) AND NOT EXISTS(SELECT 1 FROM phara_quiet_prospective_permit_epochs)").Scan(&clean);e!=nil||!clean{t.Fatal("unexpected owner delivery authority",e)}
 if e=md.QueryRow(ctx,"SELECT NOT EXISTS(SELECT 1 FROM messenger_quiet_prospective_attempts) AND NOT EXISTS(SELECT 1 FROM messenger_quiet_prospective_fence_events)").Scan(&clean);e!=nil||!clean{t.Fatal("unexpected writer delivery authority",e)}
 if _,e=od.Exec(ctx,"DELETE FROM phara_web_sessions WHERE account_id=$1",f.Actor);e!=nil{t.Fatal(e)}
 if code,_,_:=req("resume",challenge,false,false);code!=401{t.Fatal("revoked owner resumed",code)}
 t.Log("PASS actual registered HTTPS owner fresh password/TOTP virgin admission, independently pinned private mTLS writer signed durable commit confirmation, exact seed and replay, denied foreign/origin/pin/challenge/revoked owner, no delivery")
}
