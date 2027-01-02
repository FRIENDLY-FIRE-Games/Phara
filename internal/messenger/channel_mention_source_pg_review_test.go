package messenger

// Actual real send/recipient ACL transaction, optional synthetic owner proof.
// Uses the registered M010 durable storage preserved by exact M013, never a runtime route.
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
    var present bool
    if e=db.QueryRow(ctx,`SELECT to_regclass('messenger_channel_mention_review_intent') IS NOT NULL AND to_regclass('messenger_channel_mention_review_rate') IS NOT NULL AND to_regclass('messenger_channel_mention_review_dispatch') IS NOT NULL`).Scan(&present);e!=nil||!present{t.Fatal("exact M013 missing registered M010 mention storage",e)}
    mkRoom:=func(name string)Channel{t.Helper();room,e:=s.CreateChannel(ctx,1,channelInput{Kind:"text",Visibility:"private",Name:name});if e!=nil{t.Fatal(e)};for _,account:=range []int64{2,3,4,5,6}{if e=s.ChangeMember(ctx,1,room.ID,account,true);e!=nil{t.Fatal(e)}};return room}
    hereRoom,allRoom:=mkRoom("Here fixture"),mkRoom("All fixture")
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
    recipient:=cap;recipient.Subject=2;recipient.SessionID=platform.RandomID()
    inbox:=func(c platform.Capability,want []string){t.Helper();page,e:=s.mentionInbox(ctx,c,nil);if e!=nil||len(page.Rows)!=len(want){t.Fatalf("actual unread inbox %v: %v",page,e)};for j,id:=range want{if page.Rows[j].MessageID!=id{t.Fatal("wrong inbox identity",page)}}}
    inbox(recipient,[]string{result.Message.ID});inbox(cap,nil)
    preview:=result.Message;if e=projectChannelMentionRead(&preview,s.Scope,false);e!=nil||strings.Contains(string(preview.Body),`"channelMention"`)||!strings.Contains(string(preview.Body),"@here"){t.Fatal("old client literal",e,string(preview.Body))}
    var membership int64;if e=db.QueryRow(ctx,`SELECT membership_id FROM messenger_channel_mention_review_intent WHERE message_id=$1::uuid AND recipient_id=$2`,result.Message.ID,recipient.Subject).Scan(&membership);e!=nil{t.Fatal(e)}
    receiptKey:=make([]byte,32);receiptKey[0]=1
    proof:=ReceiptProof{MessageID:result.Message.ID,Token:receiptToken(receiptKey,recipient,membership,hereRoom.ID,result.Message.ID,result.Message.Seq)}
    if changed,e:=s.RecordReceipts(ctx,recipient,receiptKey,hereRoom.ID,[]ReceiptProof{proof},false);e!=nil||!changed{t.Fatal("delivery receipt",e)};inbox(recipient,[]string{result.Message.ID})
    if changed,e:=s.RecordReceipts(ctx,recipient,receiptKey,hereRoom.ID,[]ReceiptProof{proof},true);e!=nil||!changed{t.Fatal("read receipt",e)};inbox(recipient,nil)
    review(true);online=false;review(false);online=true
    if e=s.ChangeMember(ctx,1,hereRoom.ID,2,false);e!=nil{t.Fatal(e)};if e=s.ChangeMember(ctx,1,hereRoom.ID,2,true);e!=nil{t.Fatal(e)};review(false)
    all:=typed("all","");inboxOnly:=*composition;inboxOnly.inboxOnly=os.Getenv("PHARA_MENTION_PERMIT_PG_FIXTURE")!="1";allResult,e:=s.sendMessageWithAttachmentsReview(ctx,cap,ticket,allRoom.ID,all,nil,auth,nil,nil,nil,&inboxOnly);if e!=nil{t.Fatal(e)}
    read(allResult.Message.ID);if len(ids)!=4||ids[0]!=2||ids[1]!=3||ids[2]!=4||ids[3]!=5{t.Fatalf("all wrong recipients %v",ids)};for _,mask:=range masks{if mask!=mentionReviewAll{t.Fatal("wrong all mask",masks)}}
    if inboxOnly.inboxOnly {
    inbox(recipient,[]string{allResult.Message.ID})
    if _,e=s.sendMessageWithAttachmentsReview(ctx,cap,ticket,allRoom.ID,typed("all",""),nil,auth,nil,nil,nil,&inboxOnly);e==nil{t.Fatal("rate limit failed")}
    if e=db.QueryRow(ctx,`SELECT count(*) FROM messenger_channel_mention_review_dispatch d JOIN messenger_channel_mention_review_intent i USING(dispatch_id) WHERE i.message_id=$1::uuid AND d.state='suppressed' AND d.lease_id IS NULL`,allResult.Message.ID).Scan(&count);e!=nil||count!=4{t.Fatal("source intents not terminally suppressed",e,count)}
    if e=s.ChangeMember(ctx,1,allRoom.ID,2,false);e!=nil{t.Fatal(e)};inbox(recipient,nil);if e=s.ChangeMember(ctx,1,allRoom.ID,2,true);e!=nil{t.Fatal(e)};inbox(recipient,nil)
    if _,e=db.Exec(ctx,`INSERT INTO messenger_session_revocations(session_id,account_id,session_epoch) VALUES($1,$2,$3)`,recipient.SessionID,recipient.Subject,recipient.SessionEpoch);e!=nil{t.Fatal(e)};if _,e=s.mentionInbox(ctx,recipient,nil);e==nil{t.Fatal("revoked session inbox")}
    }
    if e=db.QueryRow(ctx,`SELECT count(*) FROM messenger_channel_mention_review_dispatch WHERE acknowledged_at IS NOT NULL OR permit_digest IS NOT NULL OR state IN ('consumed','app-accepted')`).Scan(&count);e!=nil||count!=0{t.Fatal("source test fabricated delivery",e,count)}
    if os.Getenv("PHARA_MENTION_PERMIT_PG_FIXTURE")=="1"{testMentionProspectiveAttempt(t,ctx,s,allResult.Message.ID,captured,proofFor,composition.audienceKeys)}
    if e=schema13.Check(ctx,db,s.Scope);e!=nil{t.Fatal("source changed registered M013 catalogue",e)}
}
