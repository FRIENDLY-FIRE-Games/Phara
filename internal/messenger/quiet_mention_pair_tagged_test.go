//go:build phara_quiet_pair_fixture

package messenger

import (
    "bytes"
    "context"
    "crypto/ed25519"
    "crypto/rand"
    "crypto/tls"
    "encoding/json"
    "net"
    "net/http"
    "os"
    "testing"
    "time"

    "github.com/jackc/pgx/v5"
    "github.com/jackc/pgx/v5/pgxpool"
    "phara/internal/auth"
    "phara/internal/platform"
    "phara/internal/presence"
    "phara/internal/quietdelivery"
    "phara/internal/schema13"
)

func TestProspectiveMentionActualPairedAuthority(t *testing.T){
    if os.Getenv("PHARA_QUIET_MENTION_PAIR_FIXTURE")!="1"{t.Skip("explicit isolated pair only")}
    if os.Getenv("GITHUB_ACTIONS")!="true"||os.Getenv("RUNNER_ENVIRONMENT")!="github-hosted"||os.Getenv("PHARA_QUIET_VIRGIN_PAIR_FIXTURE")!="1"{t.Fatal("not paired virgin hosted fixture")}
    ctx,cancel:=context.WithTimeout(t.Context(),60*time.Second);defer cancel()
    connect:=func(host,name,user,env string)*pgxpool.Pool{
        t.Helper();cfg,e:=pgxpool.ParseConfig("postgresql://"+user+"@"+host+"/"+name+"?sslmode=disable");if e!=nil||cfg.ConnConfig.Host!=host||cfg.ConnConfig.Database!=name||cfg.ConnConfig.User!=user||len(cfg.ConnConfig.Fallbacks)!=0{t.Fatal("fixture config mismatch",e)}
        cfg.ConnConfig.Password=os.Getenv(env);if len(cfg.ConnConfig.Password)!=64{t.Fatal("fixture password unavailable")};db,e:=pgxpool.NewWithConfig(ctx,cfg);if e!=nil{t.Fatal(e)};t.Cleanup(db.Close);return db
    }
    od:=connect("postgres","phara","phara","PHARA_PAIR_OWNER_PASSWORD");md:=connect("messenger-postgres","messenger","phara_messenger","PHARA_PAIR_WRITER_PASSWORD")
    scope:=os.Getenv("PHARA_QUIET_WRITER_SCOPE");if !platform.ValidID(scope){t.Fatal("fixture scope")}
    var ready bool
    if e:=md.QueryRow(ctx,`SELECT current_user='phara_messenger' AND current_database()='messenger' AND current_user=session_user AND (SELECT max(version) FROM messenger_schema_migrations)=13 AND EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND shobj_description(oid,'pg_database')='phara-signed-fence-synthetic-fixture') AND NOT EXISTS(SELECT 1 FROM messenger_quiet_prospective_epochs) AND NOT EXISTS(SELECT 1 FROM messenger_draft_quiet_fence_context) AND NOT EXISTS(SELECT 1 FROM messenger_channels)`).Scan(&ready);e!=nil||!ready{t.Fatal("fresh writer",e)}
    must:=func(e error){t.Helper();if e!=nil{t.Fatal(e)}};must(schema13.Check(ctx,md,scope))
    key:=func()(ed25519.PublicKey,ed25519.PrivateKey){t.Helper();p,k,e:=ed25519.GenerateKey(nil);must(e);return p,k}
    ticketPub,ticketKey:=key();witnessPub,witnessKey:=key();permitPub,permitKey:=key();ownerPub,ownerKey:=key();writerPub,writerKey:=key();audiencePub,audienceKey:=key()
    var op,wp [32]byte;copy(op[:],ownerPub);copy(wp[:],writerPub);release:=[32]byte{91};epoch,instance:=platform.RandomID(),platform.RandomID()
    tickets:=platform.Verifier{Scope:scope,Audience:"messenger",Keys:map[string]ed25519.PublicKey{"fixture":ticketPub}}
    vf,e:=auth.NewQuietVirginEpochAdmissionFixture(ctx,od,tickets,witnessKey,permitPub,ownerKey,wp,release,epoch);must(e)
    roots,cert,mtls,pin:=quietPairTLS(t)
    addresses,e:=net.LookupHost("app");if e!=nil||len(addresses)!=1||addresses[0]!="127.0.0.1"{t.Fatal("fixture app alias",e)}
    listener,e:=net.Listen("tcp4","127.0.0.1:0");must(e);defer listener.Close();_,port,e:=net.SplitHostPort(listener.Addr().String());must(e)
    request:=make([]byte,32);_,e=rand.Read(request);must(e)
    f,e:=vf.PrepareMentionActors(ctx,"app:"+port,pin,permitKey,platform.Signer{KeyID:"audience-fixture",Key:audienceKey},request);must(e)
    ring:=prospectiveRingAttemptConfig{Scope:scope,Incarnation:vf.Incarnation,DeliveryEpoch:epoch,WriterInstance:instance,WitnessKey:witnessPub,PermitKey:permitPub,Tickets:tickets}
    config:=prospectiveEpochWriterConfig{Ring:ring,OwnerKey:op,ReceiptKey:writerKey,ReleaseDigest:release};store:=Store{DB:md,Scope:scope}
    // Actual signed virgin owner approval, writer receipt, owner commit and writer commit.
    // No raw epoch/fence insertion or synthetic digest used for positive path.
    closure,cls,e:=store.signProspectiveVirginWriterAbsenceReview(ctx,config);must(e)
    prepared,e:=vf.PrepareVirgin(ctx,closure,cls);must(e);f.SetSeed(prepared.Seed)
    a,as,e:=vf.ApproveVirgin(ctx,closure,cls,prepared,true);must(e)
    receipt,rs,e:=store.prepareProspectiveVirginWriterEpochReview(ctx,config,prepared.Seed,closure,cls,a,as);must(e)
    committed,cs,e:=vf.CommitVirgin(ctx,closure,cls,prepared,a,as,receipt,rs);must(e)
    must(store.commitProspectiveVirginWriterEpochReview(ctx,config,prepared.Seed,closure,cls,a,as,receipt,rs,committed,cs))
    fence:=prospectiveFenceWriterConfig{Ring:ring,Seed:prepared.Seed,ReceiptKey:writerKey}
    publish:=func(recipient,generation int64){t.Helper();env,osig,e:=f.SignFence(ctx,recipient,generation);must(e);r,ws,e:=store.applyProspectiveFenceDeliveryReview(ctx,fence,env,osig);must(e);must(f.AttachFence(ctx,env,osig,r,ws))}
    server:=&http.Server{Handler:f.ReceiverHandler(),TLSConfig:&tls.Config{MinVersion:tls.VersionTLS13,MaxVersion:tls.VersionTLS13,ClientAuth:tls.RequireAndVerifyClientCert,ClientCAs:roots,Certificates:[]tls.Certificate{cert}},ReadHeaderTimeout:2*time.Second,ReadTimeout:2*time.Second,WriteTimeout:2*time.Second}
    done:=make(chan error,1);go func(){done<-server.ServeTLS(listener,"","")}();defer func(){server.Close();<-done}()
    client,e:=quietdelivery.NewRingReceiverV2ClientReview("https://app:"+port,mtls,witnessPub);must(e);defer client.Close()
    signer:=platform.Signer{KeyID:"fixture",Key:ticketKey}
    issueTicket:=func(account int64,session string,admin bool)(string,platform.Capability){t.Helper();permissions:=[]string{"messenger:access"};if admin{permissions=append(permissions,"platform:admin")};now:=time.Now();ticket,e:=signer.Issue(platform.Capability{Subject:account,SessionID:session,SessionEpoch:1,Permissions:permissions},now,scope,now.Add(time.Minute));must(e);cap,e:=tickets.Verify(ticket,now);must(e);return ticket,cap}
    senderTicket,senderCap:=issueTicket(vf.Actor,f.SenderSession,true);recipientTicket,_:=issueTicket(f.Recipient,f.RecipientSession,false)
    keys:=map[string]ed25519.PublicKey{"audience-fixture":audiencePub}
    var captured mentionReviewAudienceBinding
    audience:=func(ctx context.Context,ticket string,b mentionReviewAudienceBinding)(mentionReviewSignedOwner,error){captured=b;return f.Audience(ctx,ticket,b)}
    composition:=&mentionReviewSendComposition{incarnation:vf.Incarnation,audienceKeys:keys,audience:audience};identity:=channelFilesCheck(func(context.Context,string)(bool,error){return true,nil})
    type sourceCase struct{room Channel;message Message;binding mentionReviewAudienceBinding;claim mentionReviewClaim}
    send:=func(kind string,claimWanted bool)sourceCase{
        t.Helper();room,e:=store.CreateChannel(ctx,vf.Actor,channelInput{Kind:"text",Visibility:"private",Name:"Mention fixture "+platform.RandomID()[:8]});must(e);must(store.ChangeMember(ctx,vf.Actor,room.ID,f.Recipient,true))
        input:=MessageInput{ClientMessageID:platform.RandomID(),SchemaVersion:MessageSchemaVersion,Body:json.RawMessage(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"channelMention","attrs":{"kind":"`+kind+`","serverScope":"`+scope+`"}}]}]}`)}
        result,e:=store.sendMessageWithAttachmentsReview(ctx,senderCap,senderTicket,room.ID,input,nil,identity,nil,nil,nil,composition);must(e);if result.Duplicate{t.Fatal("unexpected duplicate")}
        var n int;must(md.QueryRow(ctx,`SELECT count(*) FROM messenger_channel_mention_review_intent WHERE message_id=$1::uuid`,result.Message.ID).Scan(&n))
        out:=sourceCase{room:room,message:result.Message,binding:captured};if !claimWanted{if n!=0{t.Fatal("offline/away Here expanded",n)};return out};if n!=1{t.Fatal("wrong actual recipient count",n)}
        var dispatch string;must(md.QueryRow(ctx,`SELECT dispatch_id::text FROM messenger_channel_mention_review_intent WHERE message_id=$1::uuid AND recipient_id=$2`,result.Message.ID,f.Recipient).Scan(&dispatch))
        must(pgx.BeginFunc(ctx,md,func(tx pgx.Tx)error{var ok bool;var er error;out.claim,ok,er=store.claimMentionReviewDispatch(ctx,tx,dispatch,"in-app",vf.Incarnation);if er!=nil{return er};if !ok{return errMentionReviewUnavailable};return nil}));return out
    }
    fresh:=func(x sourceCase)(mentionReviewAudienceBinding,mentionReviewSignedOwner){t.Helper();b:=x.binding;b.Challenge=platform.RandomID();proof,e:=f.Audience(ctx,senderTicket,b);must(e);return b,proof}
    derive:=func(x sourceCase,b mentionReviewAudienceBinding,proof mentionReviewSignedOwner)(quietdelivery.ProspectiveMentionSource,error){var source quietdelivery.ProspectiveMentionSource;e:=pgx.BeginFunc(ctx,md,func(tx pgx.Tx)error{var er error;source,er=store.currentMentionPermitSource(ctx,tx,x.claim,vf.Incarnation,b,proof,keys,"pending",nil);return er});return source,e}
    witness:=func()(quietdelivery.RingReceiverV2OwnerProof,[]byte){t.Helper();now:=time.Now();q:=quietdelivery.RingReceiverV2Request{Scope:scope,Incarnation:vf.Incarnation,DeliveryEpoch:epoch,Connection:platform.RandomID(),Challenge:platform.RandomID(),EchoObservedAt:now.UnixMilli(),ChallengeExpiresAt:now.Add(2*time.Second).UnixMilli(),Handle:f.Handle};w,ws,e:=client.Fetch(ctx,recipientTicket,q);must(e);return w,ws}
    // Positive actual committed @here and owner-signed permit. No fake authority.
    x:=send("here",true);b,proof:=fresh(x);source,e:=derive(x,b,proof);must(e);if source.Reasons!=mentionReviewHere{t.Fatal("actual Here not bound")}
    w,ws:=witness();p,ps,e:=f.Issue(ctx,recipientTicket,w,ws,source);must(e);if !quietdelivery.VerifyProspectiveMentionPermit(permitPub,time.Now(),p,ps,w,source){t.Fatal("actual owner permit invalid")}
    must(store.burnProspectiveMentionAttempt(ctx,ring,recipientTicket,w,ws,p,ps,x.claim,b,proof,keys))
    if e=store.burnProspectiveMentionAttempt(ctx,ring,recipientTicket,w,ws,p,ps,x.claim,b,proof,keys);e==nil{t.Fatal("writer replay admitted")}
    if _,sig,e:=f.Issue(ctx,recipientTicket,w,ws,source);e==nil||len(sig)!=0{t.Fatal("owner replay admitted")}
    time.Sleep(2*time.Millisecond);b,proof=fresh(x);nonce:=platform.RandomID();confirm,confirmSig,e:=f.Confirm(ctx,recipientTicket,nonce,w,ws,p,ps);must(e)
    must(pgx.BeginFunc(ctx,md,func(tx pgx.Tx)error{_,er:=store.revalidateProspectiveMentionAttempt(ctx,tx,ring,recipientTicket,w,ws,p,ps,x.claim,b,proof,keys,nonce,confirm,confirmSig);return er}))
    digest,e:=quietdelivery.ProspectiveMentionPermitDigest(p);must(e);var ownerDigest,writerDigest,claimDigest []byte
    must(od.QueryRow(ctx,`SELECT permit_binding_sha256 FROM phara_quiet_prospective_permit_epochs WHERE dispatch_id=$1::uuid AND surface='in-app'`,source.Dispatch).Scan(&ownerDigest));must(md.QueryRow(ctx,`SELECT permit_binding_sha256 FROM messenger_quiet_prospective_attempts WHERE dispatch_id=$1::uuid AND surface='in-app' AND acknowledged_at IS NULL`,source.Dispatch).Scan(&writerDigest));must(md.QueryRow(ctx,`SELECT permit_digest FROM messenger_channel_mention_review_dispatch WHERE dispatch_id=$1::uuid AND state='consumed' AND acknowledged_at IS NULL`,source.Dispatch).Scan(&claimDigest))
    if !bytes.Equal(ownerDigest,digest[:])||!bytes.Equal(writerDigest,digest[:])||!bytes.Equal(claimDigest,digest[:]){t.Fatal("owner/writer/claim digest mismatch")}
    // Real owner DND and quiet mutations with signed writer receipt. A valid
    // committed @all intent is not permission to alert under either policy.
    denyPolicy:=func(name string){t.Helper();x:=send("all",true);b,proof:=fresh(x);source,e:=derive(x,b,proof);must(e);w,ws:=witness();if _,sig,e:=f.Issue(ctx,recipientTicket,w,ws,source);e==nil||len(sig)!=0{t.Fatal(name,"issued alert permit")};var count int;must(od.QueryRow(ctx,`SELECT count(*) FROM phara_quiet_prospective_permit_epochs WHERE dispatch_id=$1::uuid`,source.Dispatch).Scan(&count));if count!=0{t.Fatal(name,"persisted permit")}}
    gen,e:=f.SetMode(ctx,presence.DoNotDisturb);must(e);publish(f.Recipient,gen);denyPolicy("DND")
    gen,e=f.SetMode(ctx,presence.Available);must(e);publish(f.Recipient,gen)
    gen,e=f.SetQuiet(ctx,true);must(e);publish(0,gen);denyPolicy("quiet hours")
    gen,e=f.SetQuiet(ctx,false);must(e);publish(0,gen)
    gen,e=f.SetMode(ctx,presence.ManualAway);must(e);publish(f.Recipient,gen);away:=send("here",false)
    gen,e=f.SetMode(ctx,presence.Available);must(e);publish(f.Recipient,gen)
    // Simulate passage of five minutes by moving only this fixture's volatile
    // activity row, no policy/fence change or fabricated permission.
    _,e=od.Exec(ctx,`UPDATE phara_presence_review_activity SET last_activity=clock_timestamp()-interval '6 minutes' WHERE account_id=$1`,f.Recipient);must(e)
    b,proof=fresh(away);verified,e:=verifyMentionReviewOwner(b,proof,keys,time.Now(),true);must(e);found:=false;for _,entry:=range verified.payload.Entries{if entry.Account==f.Recipient{found=entry.Status=="away"}};if !found{t.Fatal("actual auto-away not derived")}
    rejoin:=send("all",true);b,proof=fresh(rejoin);source,e=derive(rejoin,b,proof);must(e);w,ws=witness();rp,rps,e:=f.Issue(ctx,recipientTicket,w,ws,source);must(e)
    must(store.ChangeMember(ctx,vf.Actor,rejoin.room.ID,f.Recipient,false));must(store.ChangeMember(ctx,vf.Actor,rejoin.room.ID,f.Recipient,true));if e=store.burnProspectiveMentionAttempt(ctx,ring,recipientTicket,w,ws,rp,rps,rejoin.claim,b,proof,keys);e==nil{t.Fatal("rejoin retained old interval")}
    var permits,attempts,acks int;must(od.QueryRow(ctx,`SELECT count(*) FROM phara_quiet_prospective_permit_epochs`).Scan(&permits));must(md.QueryRow(ctx,`SELECT count(*),count(acknowledged_at) FROM messenger_quiet_prospective_attempts`).Scan(&attempts,&acks));if permits!=2||attempts!=1||acks!=0{t.Fatal("unexpected durable authority or fake ACK",permits,attempts,acks)}
    must(schema13.Check(ctx,md,scope));t.Log("PASS actual signed virgin epoch/fence receipts, M073 owner mTLS witness and HMAC audience, actual M013 committed selection, identical durable permit/attempt/claim digest, DND/quiet/Away/auto-away/rejoin/replay denied, zero ACK")
}
