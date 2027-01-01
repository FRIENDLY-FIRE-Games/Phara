package messenger

// Real disposable Messenger PostgreSQL writer attempt, synthetic owner
// signatures only. Actual owner transaction was independently tested. No
// websocket, membership, real owner approval or actual delivery here.
import (
    "bytes"
    "crypto/ed25519"
    "encoding/base64"
    "encoding/hex"
    "encoding/json"
    "os"
    "testing"
    "time"

    "github.com/jackc/pgx/v5/pgxpool"
    "phara/internal/platform"
    "phara/internal/quietdelivery"
    "phara/internal/schema13"
)

func TestProspectiveRingAttemptActualPostgres(t *testing.T){
    if os.Getenv("PHARA_QUIET_WRITER_PG_FIXTURE")!="1"{t.Skip("isolated hosted fixture only")}
    if os.Getenv("GITHUB_ACTIONS")!="true"||os.Getenv("RUNNER_ENVIRONMENT")!="github-hosted"{t.Fatal("not hosted fixture")}
    ctx:=t.Context()
    cfg,e:=pgxpool.ParseConfig("postgresql://phara_messenger@/messenger?host=/var/run/postgresql&sslmode=disable")
    if e!=nil||cfg.ConnConfig.Host!="/var/run/postgresql"||cfg.ConnConfig.User!="phara_messenger"||cfg.ConnConfig.Database!="messenger"||len(cfg.ConnConfig.Fallbacks)!=0{t.Fatal("not exact fixture connection",e)}
    db,e:=pgxpool.NewWithConfig(ctx,cfg);if e!=nil{t.Fatal(e)};defer db.Close()
    var ready bool
    if e=db.QueryRow(ctx,`SELECT current_user='phara_messenger' AND current_database()='messenger' AND current_user=session_user AND inet_client_addr() IS NULL AND (SELECT max(version) FROM messenger_schema_migrations)=13 AND EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND shobj_description(oid,'pg_database')='phara-signed-fence-synthetic-fixture') AND NOT EXISTS(SELECT 1 FROM messenger_quiet_prospective_attempts) AND NOT EXISTS(SELECT 1 FROM messenger_voice_social_preferences)`).Scan(&ready);e!=nil||!ready{t.Fatal("not fresh marked synthetic fixture",e)}
    scope:=os.Getenv("PHARA_QUIET_WRITER_SCOPE");if !platform.ValidID(scope){t.Fatal("fixture scope missing")}
    if e:=schema13.Check(ctx,db,scope);e!=nil{t.Fatal("exact M013 writer fixture",e)}
    inc,epoch,instance,event:=platform.RandomID(),platform.RandomID(),platform.RandomID(),platform.RandomID()
    store:=Store{DB:db,Scope:scope}
    exec:=func(q string,args ...any){t.Helper();if _,e:=db.Exec(ctx,q,args...);e!=nil{t.Fatal(e)}}
    exec(`INSERT INTO messenger_draft_quiet_fence_inbox(event_id,server_scope,incarnation,kind,recipient_id,generation,body_hash,deadline,drain_state,terminal_at) VALUES($1,$2,$3,'global',0,123,$4,clock_timestamp(), 'unconfirmed',clock_timestamp())`,event,scope,inc,bytes.Repeat([]byte{1},32))
    exec(`INSERT INTO messenger_quiet_prospective_epochs(delivery_epoch,server_scope,presence_incarnation,predecessor_event,predecessor_disposition,approval_nonce,owner_approval_sha256,release_manifest_sha256,prior_writer_closure_sha256,policy_snapshot_sha256,writer_instance,prepared_at,expires_at,owner_commit_sha256,committed_at) VALUES($1,$2,$3,$4,'unconfirmed',$5,$6,$6,$6,$6,$7,clock_timestamp()-interval '10 seconds',clock_timestamp()+interval '1 minute',$8,clock_timestamp())`,epoch,scope,inc,event,platform.RandomID(),bytes.Repeat([]byte{2},32),instance,bytes.Repeat([]byte{3},32))
    gd,rd:=bytes.Repeat([]byte{4},32),bytes.Repeat([]byte{5},32)
    const recipient,sender int64=31,32
    exec(`INSERT INTO messenger_quiet_prospective_policy_fences(delivery_epoch,recipient_id,generation,policy_binding_sha256,phase,projected_at) VALUES($1,0,1,$2,'current',clock_timestamp()),($1,$3,1,$4,'current',clock_timestamp())`,epoch,gd,recipient,rd)
    ticketPub,ticketKey,e:=ed25519.GenerateKey(nil);if e!=nil{t.Fatal(e)}
    witnessPub,witnessKey,e:=ed25519.GenerateKey(nil);if e!=nil{t.Fatal(e)}
    permitPub,permitKey,e:=ed25519.GenerateKey(nil);if e!=nil{t.Fatal(e)}
    c:=prospectiveRingAttemptConfig{Scope:scope,Incarnation:inc,DeliveryEpoch:epoch,WriterInstance:instance,WitnessKey:witnessPub,PermitKey:permitPub,Tickets:platform.Verifier{Scope:scope,Audience:"messenger",Keys:map[string]ed25519.PublicKey{"fixture":ticketPub}}}
    signer:=platform.Signer{KeyID:"fixture",Key:ticketKey}
    session:=platform.RandomID()
    makePermit:=func(dispatch string)(string,quietdelivery.RingReceiverV2OwnerProof,[]byte,quietdelivery.ProspectiveRingPermit,[]byte){
        t.Helper()
        now:=time.Now()
        ticket,e:=signer.Issue(platform.Capability{Subject:recipient,SessionID:session,SessionEpoch:1,Permissions:[]string{"messenger:access"}},now,scope,now.Add(time.Minute));if e!=nil{t.Fatal(e)}
        cap,e:=c.Tickets.Verify(ticket,now);if e!=nil{t.Fatal(e)}
        q:=quietdelivery.RingReceiverV2Request{Scope:scope,Incarnation:inc,DeliveryEpoch:epoch,Connection:platform.RandomID(),Challenge:platform.RandomID(),EchoObservedAt:now.UnixMilli(),ChallengeExpiresAt:now.Add(2*time.Second).UnixMilli(),Handle:base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{9},32))}
        w,e:=quietdelivery.BuildRingReceiverV2OwnerProof(now,q,cap,ticket,platform.RandomID(),now.Add(time.Minute),now.Add(time.Minute));if e!=nil{t.Fatal(e)}
        wb,e:=quietdelivery.RingReceiverV2SigningBytes(w);if e!=nil{t.Fatal(e)}
        d,e:=quietdelivery.ReceiverProofDigest(w);if e!=nil{t.Fatal(e)}
        p:=quietdelivery.ProspectiveRingPermit{Scope:scope,Incarnation:inc,DeliveryEpoch:epoch,DispatchID:dispatch,Recipient:recipient,SessionID:session,SessionEpoch:1,ReceiverDigest:d,GlobalDigest:hex.EncodeToString(gd),RecipientDigest:hex.EncodeToString(rd),GlobalGeneration:1,RecipientGeneration:1,ObservedAt:now.UnixMilli(),ExpiresAt:now.Add(time.Second).UnixMilli()}
        pb,e:=quietdelivery.ProspectiveRingPermitBytes(p);if e!=nil{t.Fatal(e)}
        return ticket,w,ed25519.Sign(witnessKey,wb),p,ed25519.Sign(permitKey,pb)
    }
    call:=func(dispatch string,version int64,want bool)quietdelivery.ProspectiveRingPermit{
        t.Helper()
        ticket,w,ws,p,ps:=makePermit(dispatch)
        e:=store.burnProspectiveRingAttempt(ctx,c,ticket,dispatch,sender,version,w,ws,p,ps)
        if (e==nil)!=want{t.Fatalf("actual writer attempt expected=%t err=%v",want,e)};return p
    }
    first:=platform.RandomID()
    p:=call(first,0,true)
    frame:=ringReceiverDeliveryV2{Type:"ring.receiver.delivery.v2",Connection:platform.RandomID(),Challenge:platform.RandomID(),Dispatch:first,Nonce:platform.RandomID()}
    ack:=ringReceiverAckV2{Type:"ring.receiver.ack.v2",Connection:frame.Connection,Challenge:frame.Challenge,Dispatch:first,Nonce:platform.RandomID()}
    raw,_:=json.Marshal(ack);if store.recordProspectiveRingAck(ctx,p,frame,raw){t.Fatal("wrong ACK nonce accepted")}
    ack.Nonce=frame.Nonce;raw,_=json.Marshal(ack);if !store.recordProspectiveRingAck(ctx,p,frame,raw)||store.recordProspectiveRingAck(ctx,p,frame,raw){t.Fatal("exact ACK CAS not one-use")}
    call(first,0,false)
    exec(`UPDATE messenger_quiet_prospective_policy_fences SET phase='unknown' WHERE delivery_epoch=$1 AND recipient_id=$2`,epoch,recipient)
    call(platform.RandomID(),0,false)
    exec(`UPDATE messenger_quiet_prospective_policy_fences SET phase='current',generation=2 WHERE delivery_epoch=$1 AND recipient_id=$2`,epoch,recipient)
    call(platform.RandomID(),0,false)
    exec(`UPDATE messenger_quiet_prospective_policy_fences SET generation=1 WHERE delivery_epoch=$1 AND recipient_id=$2`,epoch,recipient)
    exec(`INSERT INTO messenger_voice_social_preferences(account_id,version,ring_enabled,do_not_disturb) VALUES($1,1,true,true)`,recipient)
    call(platform.RandomID(),1,false)
    exec(`UPDATE messenger_voice_social_preferences SET version=2,do_not_disturb=false WHERE account_id=$1`,recipient)
    call(platform.RandomID(),1,false)
    p2:=call(platform.RandomID(),2,true);store.markProspectiveRingUnconfirmed(p2)
    exec(`INSERT INTO messenger_session_revocations(session_id,account_id,session_epoch) VALUES($1,$2,1)`,session,recipient)
    call(platform.RandomID(),2,false)
    exec(`DELETE FROM messenger_session_revocations WHERE session_id=$1`,session)
    exec(`UPDATE messenger_quiet_prospective_epochs SET retired_at=clock_timestamp() WHERE delivery_epoch=$1`,epoch)
    call(platform.RandomID(),2,false)
    var burns,acks,unknown int
    if e=db.QueryRow(ctx,`SELECT count(*),count(acknowledged_at),count(unconfirmed_at) FROM messenger_quiet_prospective_attempts`).Scan(&burns,&acks,&unknown);e!=nil||burns!=2||acks!=1||unknown!=1{t.Fatal("unexpected durable attempts/ACK",burns,acks,e)}
    t.Log("PASS real writer pre-write durable attempts; replay, unknown/stale projection, local DND/version, revoked session and retired epoch rejected; exact synthetic ACK CAS and unconfirmed state")
}
