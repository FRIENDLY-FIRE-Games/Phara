//go:build phara_quiet_pair_fixture

package auth

// Tagged disposable adapter only. Uses actual epoch functions, actual owner
// actor/session/recipient witness and policy methods, never a fake permit.
import (
    "context"
    "crypto/ed25519"
    "net/http"
    "os"
    "time"

    "github.com/jackc/pgx/v5"
    "phara/internal/platform"
    "phara/internal/presence"
    "phara/internal/quietdelivery"
)

type QuietMentionPairFixture struct{
    Epoch QuietEpochAdmissionFixture
    SenderSession,RecipientSession,Handle string
    Recipient int64
    recipientHash []byte
    recipientToken string
    ring prospectiveRingReceiverOwnerConfig
    seed quietdelivery.ProspectiveFenceSeed
    permitKey ed25519.PrivateKey
    audienceSigner platform.Signer
    audienceRequest []byte
}
// Create actual second human and current receiver lease before the signed
// virgin epoch prepare: the actual initial seed must include both accounts.
func(f QuietEpochAdmissionFixture) PrepareMentionActors(ctx context.Context,host string,pin [32]byte,permitKey ed25519.PrivateKey,audienceSigner platform.Signer,request []byte)(QuietMentionPairFixture,error){
    out:=QuietMentionPairFixture{Epoch:f,ring:f.config.Ring,permitKey:permitKey,audienceSigner:audienceSigner,audienceRequest:request}
    if os.Getenv("PHARA_QUIET_MENTION_PAIR_FIXTURE")!="1"||os.Getenv("GITHUB_ACTIONS")!="true"||os.Getenv("RUNNER_ENVIRONMENT")!="github-hosted"||f.s==nil||f.s.db==nil{return out,errProspectivePolicy}
    out.ring.Host,out.ring.PeerSPKI=host,pin
    out.RecipientSession=platform.RandomID();var handleHash []byte;out.Handle,handleHash=newToken();out.recipientToken,out.recipientHash=newToken()
    e:=pgx.BeginFunc(ctx,f.s.db,func(tx pgx.Tx)error{
        if e:=tx.QueryRow(ctx,`SELECT platform_session_id::text FROM phara_web_sessions WHERE token_hash=$1 AND account_id=$2`,f.sessionHash,f.Actor).Scan(&out.SenderSession);e!=nil{return e}
        if e:=tx.QueryRow(ctx,`INSERT INTO phara_accounts(email,activated_at) VALUES('mention-recipient@example.test',clock_timestamp()) RETURNING id`).Scan(&out.Recipient);e!=nil{return e}
        lease:=platform.RandomID()
        for _,q:=range []struct{sql string;args []any}{
            {`INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,platform_session_id,platform_session_epoch) VALUES($1,$2,clock_timestamp()+interval '5 minutes',$3,1)`,[]any{out.recipientHash,out.Recipient,out.RecipientSession}},
            {`INSERT INTO phara_presence_review_choices(account_id,mode) VALUES($1,'available')`,[]any{out.Recipient}},
            {`INSERT INTO phara_presence_review_leases(id,connection_id,account_id,incarnation,session_id,session_epoch,confirmed_at,expires_at) VALUES($1,$2,$3,$4,$5,1,clock_timestamp()-interval '10 seconds',clock_timestamp()+interval '5 minutes')`,[]any{lease,platform.RandomID(),out.Recipient,f.Incarnation,out.RecipientSession}},
            {`INSERT INTO phara_presence_review_connection_handles(handle_hash,lease_id) VALUES($1,$2)`,[]any{handleHash,lease}},
            {`INSERT INTO phara_presence_review_activity(account_id,incarnation,last_activity,last_confirmed) VALUES($1,$2,clock_timestamp(),clock_timestamp())`,[]any{out.Recipient,f.Incarnation}},
        }{if _,e:=tx.Exec(ctx,q.sql,q.args...);e!=nil{return e}}
        return nil
    });return out,e
}
func(f *QuietMentionPairFixture) SetSeed(seed quietdelivery.ProspectiveFenceSeed){f.seed=seed}
func(f QuietMentionPairFixture) ReceiverHandler()http.Handler{return f.Epoch.s.prospectiveRingReceiverOwnerHandlerReview(f.ring)}
func(f QuietMentionPairFixture) Audience(ctx context.Context,ticket string,b presence.ChannelMentionAudienceBinding)(presence.ChannelMentionAudienceProof,error){
    now:=time.Now();cap,e:=f.ring.Tickets.Verify(ticket,now);if e!=nil{return presence.ChannelMentionAudienceProof{},e}
    _,body,mac,e:=presence.SignChannelMentionAudienceRequest(f.audienceRequest,now,cap,ticket,b);if e!=nil{return presence.ChannelMentionAudienceProof{},e}
    return f.Epoch.s.channelMentionAudienceReview(ctx,f.audienceRequest,f.audienceSigner,f.ring.Tickets,ticket,body,mac)
}
func(f QuietMentionPairFixture) Issue(ctx context.Context,ticket string,w quietdelivery.RingReceiverV2OwnerProof,ws []byte,source quietdelivery.ProspectiveMentionSource)(quietdelivery.ProspectiveMentionPermit,[]byte,error){return f.Epoch.s.issueProspectiveMentionPermitReview(ctx,f.ring,f.permitKey,ticket,w,ws,source)}
func(f QuietMentionPairFixture) Confirm(ctx context.Context,ticket,n string,w quietdelivery.RingReceiverV2OwnerProof,ws []byte,p quietdelivery.ProspectiveMentionPermit,ps []byte)(quietdelivery.ProspectiveMentionRevalidation,[]byte,error){return f.Epoch.s.revalidateProspectiveMentionPermitReview(ctx,f.ring,f.permitKey,ticket,n,w,ws,p,ps)}
func(f QuietMentionPairFixture) mutationBinding()prospectiveMutationBinding{return prospectiveMutationBinding{Scope:f.ring.Scope,Incarnation:f.ring.Incarnation,DeliveryEpoch:f.ring.DeliveryEpoch}}
func(f QuietMentionPairFixture) SetMode(ctx context.Context,mode presence.Mode)(int64,error){
    b:=f.mutationBinding();var p prospectivePolicySnapshot;var choice int64
    e:=pgx.BeginFunc(ctx,f.Epoch.s.db,func(tx pgx.Tx)error{var er error;p,er=lockProspectivePolicyCurrent(ctx,tx,b.Scope,b.Incarnation,b.DeliveryEpoch,f.Recipient);if er!=nil{return er};return tx.QueryRow(ctx,`SELECT version FROM phara_presence_review_choices WHERE account_id=$1`,f.Recipient).Scan(&choice)});if e!=nil{return 0,e}
    w:=prospectiveRecipientExpectation{GlobalGeneration:p.GlobalGeneration,RecipientGeneration:p.RecipientGeneration,GlobalVersion:p.Global.Version,PersonalVersion:p.Recipient.PersonalVersion,AvailabilityRevision:p.Recipient.AvailabilityRevision}
    e=f.Epoch.s.selectProspectiveModeReview(ctx,b,f.Recipient,f.recipientHash,w,choice,mode);return p.RecipientGeneration+1,e
}
func(f QuietMentionPairFixture) SetQuiet(ctx context.Context,enabled bool)(int64,error){
    b:=f.mutationBinding();var p prospectivePolicySnapshot
    e:=pgx.BeginFunc(ctx,f.Epoch.s.db,func(tx pgx.Tx)error{var er error;p,er=lockProspectivePolicyCurrent(ctx,tx,b.Scope,b.Incarnation,b.DeliveryEpoch,f.Recipient);return er});if e!=nil{return 0,e}
    schedule:=prospectiveSchedule{Zone:"UTC"};if enabled{now:=time.Now().UTC();minute:=now.Hour()*60+now.Minute();schedule=prospectiveSchedule{Enabled:true,Zone:"UTC",Start:(minute+1380)%1440,End:(minute+60)%1440}}
    e=f.Epoch.s.saveProspectiveGlobalDefaultReview(ctx,b,f.Epoch.Actor,f.Epoch.sessionHash,prospectiveGlobalExpectation{Generation:p.GlobalGeneration,Version:p.Global.Version},schedule);return p.GlobalGeneration+1,e
}
func(f QuietMentionPairFixture) fenceConfig()prospectiveFenceOwnerConfig{return prospectiveFenceOwnerConfig{Ring:f.ring,PermitKey:f.configPermitPublic(),Seed:f.seed,EventKey:f.Epoch.config.OwnerKey}}
func(f QuietMentionPairFixture) configPermitPublic()ed25519.PublicKey{return f.permitKey.Public().(ed25519.PublicKey)}
func(f QuietMentionPairFixture) SignFence(ctx context.Context,recipient,generation int64)(quietdelivery.ProspectiveFenceEnvelope,[]byte,error){return f.Epoch.s.signProspectiveFenceDeliveryReview(ctx,f.fenceConfig(),recipient,generation)}
func(f QuietMentionPairFixture) AttachFence(ctx context.Context,e quietdelivery.ProspectiveFenceEnvelope,osig []byte,r quietdelivery.ProspectiveFenceReceipt,wsig []byte)error{return f.Epoch.s.attachProspectiveFenceReceiptReview(ctx,f.fenceConfig(),e,osig,r,wsig)}

// Private real transport fixture only. Unlike old direct helper, every sender
// audience and recipient permit/revalidation request crosses actual TLS.
func(f QuietMentionPairFixture) PrivateTransportHandler(ctx context.Context)(http.Handler,error){
 if os.Getenv("PHARA_QUIET_MENTION_TRANSPORT_FIXTURE")!="1"||os.Getenv("PHARA_QUIET_MENTION_PAIR_FIXTURE")!="1"||os.Getenv("GITHUB_ACTIONS")!="true"||os.Getenv("RUNNER_ENVIRONMENT")!="github-hosted"{return nil,errProspectivePolicy}
 s:=f.Epoch.s
 if e:=s.ConfigureOrdinaryPresence(ctx,"1");e!=nil{return nil,e}
 audience,e:=s.OrdinaryMentionAudienceHandler(ctx,OrdinaryMentionAudienceConfig{Host:f.ring.Host,Scope:f.ring.Scope,Incarnation:f.ring.Incarnation,PeerSPKI:f.ring.PeerSPKI,Request:f.audienceRequest,Signer:f.audienceSigner,Verifier:f.ring.Tickets})
 if e!=nil{return nil,e}
 mux:=http.NewServeMux();mux.Handle(quietdelivery.RingReceiverV2Path,s.prospectiveRingReceiverOwnerHandlerReview(f.ring));mux.Handle(quietdelivery.MentionAudiencePath,audience)
 permit:=s.prospectiveMentionPermitHandlerReview(f.ring,f.permitKey);mux.Handle(quietdelivery.MentionPermitIssuePath,permit);mux.Handle(quietdelivery.MentionPermitRevalidatePath,permit)
 return mux,nil
}

// Hosted browser pair only: actual ordinary owner session cookie and real
// presence-connect route; no raw ticket or synthetic handle returned to browser.
func(f QuietMentionPairFixture) BrowserAuthFixture()(http.Handler,string,error){
 if os.Getenv("PHARA_QUIET_MENTION_BROWSER_FIXTURE")!="1"||os.Getenv("PHARA_QUIET_MENTION_TRANSPORT_FIXTURE")!="1"||os.Getenv("GITHUB_ACTIONS")!="true"||os.Getenv("RUNNER_ENVIRONMENT")!="github-hosted"||f.Epoch.s==nil||f.recipientToken==""{return nil,"",errProspectivePolicy}
 f.Epoch.s.origin="http://127.0.0.1:19092"
 mux:=http.NewServeMux();f.Epoch.s.Register(mux);return mux,f.recipientToken,nil
}

// Hosted exact startup pair only: real approved owner config, actual
// configured signed fence worker and normal dedicated private mention server.
func(f QuietMentionPairFixture) PrepareOrdinaryMentionOwnerFixture(ctx context.Context,writer *quietdelivery.ProspectiveFenceRuntimeClient,tlsConfig platform.PrivateMTLSServerConfigReview)(*http.Server,func(),error){
 off:=func(){}
 if os.Getenv("PHARA_QUIET_MENTION_ORDINARY_STARTUP_FIXTURE")!="1"||os.Getenv("PHARA_QUIET_MENTION_BROWSER_FIXTURE")!="1"||os.Getenv("PHARA_QUIET_FENCE_RUNTIME_FIXTURE")!="1"||os.Getenv("GITHUB_ACTIONS")!="true"||os.Getenv("RUNNER_ENVIRONMENT")!="github-hosted"||writer==nil{return nil,off,errProspectivePolicy}
 s:=f.Epoch.s;d,e:=f.seed.Digest();if e!=nil{return nil,off,e}
 _,alert,e:=ed25519.GenerateKey(nil);if e!=nil{return nil,off,e}
 if e=s.ConfigureOrdinaryPresence(ctx,"1");e!=nil{return nil,off,e}
 cfg:=OrdinaryWorkspaceAlertConfig{Seed:f.seed,ExpectedSeed:d,AlertKey:alert,ExpectedAlertPublic:alert.Public().(ed25519.PublicKey),OwnerEventKey:f.Epoch.config.OwnerKey,RingWitnessKey:f.ring.SigningKey,PermitPublic:f.configPermitPublic(),Tickets:f.ring.Tickets}
 stopAlert,e:=s.ConfigureOrdinaryWorkspaceAlerts(ctx,"1",cfg);if e!=nil{return nil,off,e}
 stopFence,e:=s.startOrdinaryQuietFenceRuntimeClient(ctx,s.workspaceAlertReviewConfig.Fence,writer);if e!=nil{stopAlert();return nil,off,e}
 stop:=func(){stopFence();stopAlert()}
 server,e:=s.PrepareOrdinaryMentionOwnerServer(ctx,"1",OrdinaryMentionOwnerConfig{PeerSPKI:f.ring.PeerSPKI,AudienceRequest:f.audienceRequest,AudienceSigner:f.audienceSigner,PermitKey:f.permitKey,TLS:tlsConfig})
 if e!=nil{stop();return nil,off,e}
 return server,stop,nil
}
