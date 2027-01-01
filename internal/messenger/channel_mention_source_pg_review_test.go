package messenger

// Actual real send/recipient ACL transaction, optional synthetic owner proof.
// This review-only fixture is never a numbered migration or runtime route.
import (
    "context"
    "crypto/ed25519"
    "crypto/rand"
    "encoding/json"
    "os"
    "strings"
    "testing"
    "time"

    "github.com/jackc/pgx/v5"
    "github.com/jackc/pgx/v5/pgxpool"
    "phara/internal/platform"
    "phara/internal/presence"
    "phara/internal/schema11"
    "phara/internal/schema13"
    "phara/internal/schema72"
    "phara/internal/schema73"
    "phara/internal/testfixture"
)

// The prior reviewed schema is used only after exact fixed fixture admission.
// Ordinary M013 readiness intentionally does not approve these extra tables.
const mentionSourceDisposableDDL=`
CREATE TABLE messenger_channel_mention_review_rate (
 scope uuid NOT NULL, incarnation uuid NOT NULL, author_id bigint NOT NULL CHECK(author_id>0),
 bucket text NOT NULL CHECK(bucket='global' OR bucket ~ '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'),
 window_started timestamptz NOT NULL,last_at timestamptz NOT NULL CHECK(last_at>=window_started),
 count integer NOT NULL CHECK(count BETWEEN 1 AND 5), PRIMARY KEY(scope,incarnation,author_id,bucket));
CREATE TABLE messenger_channel_mention_review_intent (
 scope uuid NOT NULL,incarnation uuid NOT NULL,channel_id uuid NOT NULL,message_id uuid NOT NULL,
 message_version bigint NOT NULL CHECK(message_version=1), sender_id bigint NOT NULL CHECK(sender_id>0),
 recipient_id bigint NOT NULL CHECK(recipient_id>0 AND recipient_id<>sender_id),membership_id bigint NOT NULL CHECK(membership_id>0),
 reasons smallint NOT NULL CHECK(reasons BETWEEN 1 AND 7),dispatch_id uuid NOT NULL UNIQUE,created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(scope,incarnation,channel_id,message_id,recipient_id),
 FOREIGN KEY(channel_id,message_id) REFERENCES messenger_messages(channel_id,id),
 FOREIGN KEY(membership_id,channel_id,recipient_id) REFERENCES messenger_channel_members(id,channel_id,account_id));
CREATE TABLE messenger_channel_mention_review_dispatch (
 dispatch_id uuid NOT NULL REFERENCES messenger_channel_mention_review_intent(dispatch_id),surface text NOT NULL CHECK(surface='in-app'),
 state text NOT NULL DEFAULT 'pending' CHECK(state IN('pending','suppressed','consumed','app-accepted')),
 lease_id uuid,lease_until timestamptz,permit_digest bytea,acknowledged_at timestamptz,
 PRIMARY KEY(dispatch_id,surface),CHECK((lease_id IS NULL)=(lease_until IS NULL)),CHECK(permit_digest IS NULL OR octet_length(permit_digest)=32),
 CHECK(state NOT IN('consumed','app-accepted') OR (lease_id IS NOT NULL AND permit_digest IS NOT NULL)),CHECK((state='app-accepted')=(acknowledged_at IS NOT NULL)));`

func TestMentionReviewActualM013SendPostgres(t *testing.T){
    if os.Getenv("PHARA_MENTION_SOURCE_PG_FIXTURE")!="1"{t.Skip("explicit isolated mention-source fixture only")}
    if os.Getenv("GITHUB_ACTIONS")!="true"||os.Getenv("RUNNER_ENVIRONMENT")!="github-hosted"{t.Fatal("not disposable hosted fixture")}
    cfg,e:=pgxpool.ParseConfig(os.Getenv("PHARA_TEST_MESSENGER_DATABASE_URL"));if e!=nil{t.Fatal(e)}
    ctx,cancel:=context.WithTimeout(t.Context(),45*time.Second);defer cancel()
    admin,e:=pgxpool.NewWithConfig(ctx,cfg);if e!=nil{t.Fatal(e)};defer admin.Close()
    db,cleanup:=testfixture.FixedMessenger(t,ctx,admin,cfg,"mentionsource");defer cleanup()
    s:=Store{DB:db,Scope:platform.RandomID()}
    t.Setenv("PHARA_MESSENGER_M010_APPROVAL",schema72.MessengerPin);t.Setenv("PHARA_MESSENGER_M011_APPROVAL",schema11.CatalogPin);t.Setenv("PHARA_MESSENGER_M012_APPROVAL",schema73.MessengerPin)
    if e=s.migrate(ctx,schema73.MessengerVersion);e!=nil{t.Fatal(e)}
    t.Setenv("PHARA_MESSENGER_M013_APPROVAL",schema13.CatalogPin);if e=s.Migrate(ctx);e!=nil{t.Fatal(e)}
    if e=schema13.Check(ctx,db,s.Scope);e!=nil{t.Fatal("exact synthetic M013",e)}
    var absent bool
    if e=db.QueryRow(ctx,`SELECT to_regclass('messenger_channel_mention_review_intent') IS NULL`).Scan(&absent);e!=nil||!absent{t.Fatal("ordinary migration registered mention storage",e)}
    mkRoom:=func(name string)Channel{t.Helper();room,e:=s.CreateChannel(ctx,1,channelInput{Kind:"text",Visibility:"private",Name:name});if e!=nil{t.Fatal(e)};for _,account:=range []int64{2,3,4,5,6}{if e=s.ChangeMember(ctx,1,room.ID,account,true);e!=nil{t.Fatal(e)}};return room}
    hereRoom,allRoom:=mkRoom("Here fixture"),mkRoom("All fixture")
    if _,e=db.Exec(ctx,mentionSourceDisposableDDL);e!=nil{t.Fatal("separate unnumbered fixture DDL",e)}
    s.discussionsReview=true
    cap:=platform.Capability{Subject:1,SessionID:platform.RandomID(),SessionEpoch:1,ServerScope:s.Scope,ExpiresAt:time.Now().Add(time.Minute).Unix(),Permissions:[]string{"messenger:access"}}
    auth:=channelFilesCheck(func(context.Context,string)(bool,error){return true,nil})
    ticket:="synthetic-not-an-owner-ticket"
    pub,key,e:=ed25519.GenerateKey(rand.Reader);if e!=nil{t.Fatal(e)}
    inc:=platform.RandomID();ownerCalls:=0;var captured mentionReviewAudienceBinding;online:=true
    proofFor:=func(b mentionReviewAudienceBinding)(mentionReviewSignedOwner,error){
        now:=time.Now();q:=presence.ChannelMentionAudienceRequest{Binding:b,TicketDigest:strings.Repeat("a",64),IssuedAtMs:now.UnixMilli(),ExpiresAtMs:now.Add(1500*time.Millisecond).UnixMilli()}
        var entries []presence.ChannelMentionAudienceEntry
        for _,m:=range b.Members{status:="unknown";human:=m.Account!=6;if !human{status="offline"}else if b.Kinds&mentionReviewHere!=0{switch m.Account{case 1:status="online";case 2:if online{status="online"}else{status="away"};case 3:status="away";case 4:status="dnd";case 5:status="offline"}}
            entries=append(entries,presence.ChannelMentionAudienceEntry{Account:m.Account,Membership:m.Membership,ActiveHuman:human,Status:status})}
        return presence.SignChannelMentionAudienceProof(platform.Signer{KeyID:"fixture",Key:key},now,q,entries)
    }
    composition:=&mentionReviewSendComposition{incarnation:inc,audienceKeys:map[string]ed25519.PublicKey{"fixture":pub},audience:func(_ context.Context,_ string,b mentionReviewAudienceBinding)(mentionReviewSignedOwner,error){ownerCalls++;captured=b;return proofFor(b)}}
    rootInput:=MessageInput{ClientMessageID:platform.RandomID(),SchemaVersion:MessageSchemaVersion,Body:json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"fixture root"}]}]}`)}
    root,e:=s.SendMessage(ctx,cap,ticket,hereRoom.ID,rootInput,nil,auth);if e!=nil{t.Fatal(e)}
    typed:=func(kind,root string)MessageInput{return MessageInput{ClientMessageID:platform.RandomID(),SchemaVersion:MessageSchemaVersion,ThreadRootID:root,Body:json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"channelMention","attrs":{"kind":"`+kind+`","serverScope":"`+s.Scope+`"}}]}]}`)}}
    here:=typed("here",root.Message.ID)
    if _,e=s.SendMessage(ctx,cap,ticket,hereRoom.ID,here,nil,auth);e==nil{t.Fatal("ordinary typed send unexpectedly accepted")}
    result,e:=s.sendMessageWithAttachmentsReview(ctx,cap,ticket,hereRoom.ID,here,nil,auth,nil,nil,nil,composition);if e!=nil||result.Duplicate{t.Fatal("actual reviewed message send",e)}
    again,e:=s.sendMessageWithAttachmentsReview(ctx,cap,ticket,hereRoom.ID,here,nil,auth,nil,nil,nil,composition);if e!=nil||!again.Duplicate||again.Message.ID!=result.Message.ID||ownerCalls!=1{t.Fatal("retry re-expanded audience",e,ownerCalls)}
    var ids []int64;var masks []int16
    read:=func(message string){t.Helper();if e:=db.QueryRow(ctx,`SELECT array_agg(recipient_id ORDER BY recipient_id),array_agg(reasons ORDER BY recipient_id) FROM messenger_channel_mention_review_intent WHERE message_id=$1::uuid`,message).Scan(&ids,&masks);e!=nil{t.Fatal(e)}}
    read(result.Message.ID);if len(ids)!=1||ids[0]!=2||masks[0]!=mentionReviewHere{t.Fatalf("here wrong audience %v %v",ids,masks)}
    var count int;var dispatch string
    if e=db.QueryRow(ctx,`SELECT count(*) FROM messenger_discussion_follows WHERE channel_id=$1::uuid AND account_id=1 AND root_id=$2::uuid`,hereRoom.ID,root.Message.ID).Scan(&count);e!=nil||count!=1{t.Fatal("M013 follow lost",e,count)}
    if e=db.QueryRow(ctx,`SELECT count(*) FROM messenger_channel_event_log WHERE message_id=$1::uuid AND event_type='message.created'`,result.Message.ID).Scan(&count);e!=nil||count!=1{t.Fatal("duplicate created event",e,count)}
    if e=db.QueryRow(ctx,`SELECT dispatch_id::text FROM messenger_channel_mention_review_intent WHERE message_id=$1::uuid`,result.Message.ID).Scan(&dispatch);e!=nil{t.Fatal(e)}
    var claim mentionReviewClaim
    if e=pgx.BeginFunc(ctx,db,func(tx pgx.Tx)error{var ok bool;var er error;claim,ok,er=s.claimMentionReviewDispatch(ctx,tx,dispatch,"in-app",inc);if er!=nil{return er};if !ok{return errMentionReviewUnavailable};return nil});e!=nil{t.Fatal("claim",e)}
    review:=func(want bool){t.Helper();b:=captured;b.Challenge=platform.RandomID();proof,e:=proofFor(b);if e!=nil{t.Fatal(e)};var reasons int16;e=pgx.BeginFunc(ctx,db,func(tx pgx.Tx)error{var er error;reasons,er=s.recheckMentionReviewClaimWithAudience(ctx,tx,claim,inc,b,proof,composition.audienceKeys);return er});if want&&(e!=nil||reasons!=mentionReviewHere)||!want&&e==nil{t.Fatalf("current recipient check want=%t reasons=%d: %v",want,reasons,e)}}
    review(true);online=false;review(false);online=true
    if e=s.ChangeMember(ctx,1,hereRoom.ID,2,false);e!=nil{t.Fatal(e)};if e=s.ChangeMember(ctx,1,hereRoom.ID,2,true);e!=nil{t.Fatal(e)};review(false)
    all:=typed("all","");allResult,e:=s.sendMessageWithAttachmentsReview(ctx,cap,ticket,allRoom.ID,all,nil,auth,nil,nil,nil,composition);if e!=nil{t.Fatal(e)}
    read(allResult.Message.ID);if len(ids)!=4||ids[0]!=2||ids[1]!=3||ids[2]!=4||ids[3]!=5{t.Fatalf("all wrong recipients %v",ids)};for _,mask:=range masks{if mask!=mentionReviewAll{t.Fatal("wrong all mask",masks)}}
    if e=db.QueryRow(ctx,`SELECT count(*) FROM messenger_channel_mention_review_dispatch WHERE acknowledged_at IS NOT NULL OR permit_digest IS NOT NULL OR state IN ('consumed','app-accepted')`).Scan(&count);e!=nil||count!=0{t.Fatal("source test fabricated delivery",e,count)}
}
