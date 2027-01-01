package messenger

// Real M013 source rows and durable attempt constraints, synthetic owner
// signatures and epoch/fence seed only. No actual socket or delivery receipt.
import (
    "bytes"
    "context"
    "crypto/ed25519"
    "encoding/base64"
    "encoding/hex"
    "testing"
    "time"

    "github.com/jackc/pgx/v5"
    "phara/internal/platform"
    "phara/internal/quietdelivery"
)
func testMentionProspectiveAttempt(t *testing.T,ctx context.Context,s Store,message string,expected mentionReviewAudienceBinding,proofFor func(mentionReviewAudienceBinding)(mentionReviewSignedOwner,error),keys map[string]ed25519.PublicKey){
    t.Helper();db:=s.DB;scope:=s.Scope;inc:=expected.Incarnation;epoch,instance,event:=platform.RandomID(),platform.RandomID(),platform.RandomID()
    exec:=func(q string,args ...any){t.Helper();if _,e:=db.Exec(ctx,q,args...);e!=nil{t.Fatal(e)}}
    exec(`INSERT INTO messenger_draft_quiet_fence_inbox(event_id,server_scope,incarnation,kind,recipient_id,generation,body_hash,deadline,drain_state,terminal_at) VALUES($1,$2,$3,'global',0,123,$4,clock_timestamp(),'unconfirmed',clock_timestamp())`,event,scope,inc,bytes.Repeat([]byte{1},32))
    exec(`INSERT INTO messenger_quiet_prospective_epochs(delivery_epoch,server_scope,presence_incarnation,predecessor_event,predecessor_disposition,approval_nonce,owner_approval_sha256,release_manifest_sha256,prior_writer_closure_sha256,policy_snapshot_sha256,writer_instance,prepared_at,expires_at,owner_commit_sha256,committed_at) VALUES($1,$2,$3,$4,'unconfirmed',$5,$6,$6,$6,$6,$7,clock_timestamp()-interval '10 seconds',clock_timestamp()+interval '1 minute',$8,clock_timestamp())`,epoch,scope,inc,event,platform.RandomID(),bytes.Repeat([]byte{2},32),instance,bytes.Repeat([]byte{3},32))
    gd,rd:=bytes.Repeat([]byte{4},32),bytes.Repeat([]byte{5},32);const recipient int64=2
    exec(`INSERT INTO messenger_quiet_prospective_policy_fences(delivery_epoch,recipient_id,generation,policy_binding_sha256,phase,projected_at) VALUES($1,0,1,$2,'current',clock_timestamp()),($1,$3,1,$4,'current',clock_timestamp())`,epoch,gd,recipient,rd)
    tpub,tkey,e:=ed25519.GenerateKey(nil);if e!=nil{t.Fatal(e)};wpub,wkey,e:=ed25519.GenerateKey(nil);if e!=nil{t.Fatal(e)};ppub,pkey,e:=ed25519.GenerateKey(nil);if e!=nil{t.Fatal(e)}
    c:=prospectiveRingAttemptConfig{Scope:scope,Incarnation:inc,DeliveryEpoch:epoch,WriterInstance:instance,WitnessKey:wpub,PermitKey:ppub,Tickets:platform.Verifier{Scope:scope,Audience:"messenger",Keys:map[string]ed25519.PublicKey{"fixture":tpub}}}
    var dispatch string;if e=db.QueryRow(ctx,`SELECT dispatch_id::text FROM messenger_channel_mention_review_intent WHERE message_id=$1::uuid AND recipient_id=$2`,message,recipient).Scan(&dispatch);e!=nil{t.Fatal(e)}
    var claim mentionReviewClaim
    if e=pgx.BeginFunc(ctx,db,func(tx pgx.Tx)error{var ok bool;var er error;claim,ok,er=s.claimMentionReviewDispatch(ctx,tx,dispatch,"in-app",inc);if er!=nil{return er};if !ok{return errMentionReviewUnavailable};return nil});e!=nil{t.Fatal("durable source claim",e)}
    fresh:=func()(mentionReviewAudienceBinding,mentionReviewSignedOwner){t.Helper();b:=expected;b.Challenge=platform.RandomID();proof,e:=proofFor(b);if e!=nil{t.Fatal(e)};return b,proof}
    b,proof:=fresh();var source quietdelivery.ProspectiveMentionSource
    if e=pgx.BeginFunc(ctx,db,func(tx pgx.Tx)error{var er error;source,er=s.currentMentionPermitSource(ctx,tx,claim,inc,b,proof,keys,"pending",nil);return er});e!=nil{t.Fatal("actual narrowed source",e)}
    now:=time.Now();session:=platform.RandomID();signer:=platform.Signer{KeyID:"fixture",Key:tkey}
    ticket,e:=signer.Issue(platform.Capability{Subject:recipient,SessionID:session,SessionEpoch:1,Permissions:[]string{"messenger:access"}},now,scope,now.Add(time.Minute));if e!=nil{t.Fatal(e)}
    cap,e:=c.Tickets.Verify(ticket,now);if e!=nil{t.Fatal(e)}
    q:=quietdelivery.RingReceiverV2Request{Scope:scope,Incarnation:inc,DeliveryEpoch:epoch,Connection:platform.RandomID(),Challenge:platform.RandomID(),EchoObservedAt:now.UnixMilli(),ChallengeExpiresAt:now.Add(2*time.Second).UnixMilli(),Handle:base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{9},32))}
    w,e:=quietdelivery.BuildRingReceiverV2OwnerProof(now,q,cap,ticket,platform.RandomID(),now.Add(time.Minute),now.Add(time.Minute));if e!=nil{t.Fatal(e)};wb,_:=quietdelivery.RingReceiverV2SigningBytes(w);ws:=ed25519.Sign(wkey,wb);receiver,_:=quietdelivery.ReceiverProofDigest(w)
    p:=quietdelivery.ProspectiveMentionPermit{Source:source,Authority:quietdelivery.ProspectiveRingPermit{Scope:scope,Incarnation:inc,DeliveryEpoch:epoch,DispatchID:dispatch,Recipient:recipient,SessionID:session,SessionEpoch:1,ReceiverDigest:receiver,GlobalDigest:hex.EncodeToString(gd),RecipientDigest:hex.EncodeToString(rd),GlobalGeneration:1,RecipientGeneration:1,ObservedAt:now.UnixMilli(),ExpiresAt:now.Add(800*time.Millisecond).UnixMilli()}}
    pb,_:=quietdelivery.ProspectiveMentionPermitBytes(p);ps:=ed25519.Sign(pkey,pb)
    // Signature alone cannot bypass an unknown writer policy projection.
    exec(`UPDATE messenger_quiet_prospective_policy_fences SET phase='unknown' WHERE delivery_epoch=$1 AND recipient_id=$2`,epoch,recipient)
    if e=s.burnProspectiveMentionAttempt(ctx,c,ticket,w,ws,p,ps,claim,b,proof,keys);e==nil{t.Fatal("unknown policy admitted")}
    exec(`UPDATE messenger_quiet_prospective_policy_fences SET phase='current' WHERE delivery_epoch=$1 AND recipient_id=$2`,epoch,recipient)
    if e=s.burnProspectiveMentionAttempt(ctx,c,ticket,w,ws,p,ps,claim,b,proof,keys);e!=nil{t.Fatal("actual durable mention burn",e)}
    if e=s.burnProspectiveMentionAttempt(ctx,c,ticket,w,ws,p,ps,claim,b,proof,keys);e==nil{t.Fatal("duplicate burn accepted")}
    time.Sleep(2*time.Millisecond) // proof timestamp is millisecond precision
    b,proof=fresh();n:=platform.RandomID();d,_:=quietdelivery.ProspectiveMentionPermitDigest(p);now=time.Now()
    confirmation:=quietdelivery.ProspectiveMentionRevalidation{Nonce:n,PermitDigest:hex.EncodeToString(d[:]),ObservedAt:now.UnixMilli(),ExpiresAt:now.Add(200*time.Millisecond).UnixMilli()};raw,_:=quietdelivery.ProspectiveMentionRevalidationBytes(confirmation);cs:=ed25519.Sign(pkey,raw)
    verify:=func(want bool){t.Helper();e:=pgx.BeginFunc(ctx,db,func(tx pgx.Tx)error{_,er:=s.revalidateProspectiveMentionAttempt(ctx,tx,c,ticket,w,ws,p,ps,claim,b,proof,keys,n,confirmation,cs);return er});if (e==nil)!=want{t.Fatalf("final eligibility want=%t: %v",want,e)}}
    verify(true)
    exec(`UPDATE messenger_quiet_prospective_policy_fences SET generation=2 WHERE delivery_epoch=$1 AND recipient_id=$2`,epoch,recipient);verify(false)
    var rows,acks int;if e=db.QueryRow(ctx,`SELECT count(*),count(acknowledged_at) FROM messenger_quiet_prospective_attempts WHERE dispatch_id=$1::uuid AND surface='in-app'`,dispatch).Scan(&rows,&acks);e!=nil||rows!=1||acks!=0{t.Fatal("wrong durable attempt or fabricated ACK",rows,acks,e)}
    if e=db.QueryRow(ctx,`SELECT count(*) FROM messenger_channel_mention_review_dispatch WHERE dispatch_id=$1::uuid AND state='consumed' AND permit_digest=$2 AND acknowledged_at IS NULL`,dispatch,d[:]).Scan(&rows);e!=nil||rows!=1{t.Fatal("M010/M012 atomic burn not bound",rows,e)}
}
