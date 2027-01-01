//go:build phara_quiet_pair_fixture

package auth

// Disposable hosted test only. Ordinary binaries never compile this adapter.
// This establishes synthetic test rows, not a real epoch approval or runtime.
import (
    "bytes"
    "context"
    "crypto/ed25519"
    "errors"
    "net/http"
    "os"

    "github.com/jackc/pgx/v5"
    "github.com/jackc/pgx/v5/pgxpool"
    "phara/internal/platform"
    "phara/internal/quietdelivery"
    "phara/internal/schema73"
)

type QuietPairFixture struct{
    Scope,Incarnation,Epoch,Session,Handle string
    Recipient int64
    GlobalDigest,RecipientDigest [32]byte
    Handler http.Handler
}
func NewQuietPairFixture(ctx context.Context,db *pgxpool.Pool,host string,pin [32]byte,tickets platform.Verifier,witnessKey,permitKey ed25519.PrivateKey)(QuietPairFixture,error){
    var f QuietPairFixture
    deny:=errors.New("not exact disposable quiet pair fixture")
    if os.Getenv("PHARA_QUIET_PAIR_FIXTURE")!="1"||os.Getenv("GITHUB_ACTIONS")!="true"||os.Getenv("RUNNER_ENVIRONMENT")!="github-hosted"||db==nil{return f,deny}
    var ready bool
    if e:=db.QueryRow(ctx,`SELECT current_user='phara' AND current_database()='phara' AND current_user=session_user AND (SELECT max(version) FROM phara_schema_migrations)=73 AND EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND shobj_description(oid,'pg_database')='phara-signed-fence-synthetic-fixture') AND to_regclass('public.quiet_owner_synthetic_fixture') IS NULL AND NOT EXISTS(SELECT 1 FROM phara_accounts) AND NOT EXISTS(SELECT 1 FROM phara_platform_config WHERE capture_enabled) AND NOT EXISTS(SELECT 1 FROM phara_quiet_prospective_epochs)`).Scan(&ready);e!=nil||!ready{return f,deny}
    if e:=schema73.CheckOwner(ctx,db);e!=nil{return f,e}
    f.Epoch,f.Session=platform.RandomID(),platform.RandomID()
    e:=pgx.BeginFunc(ctx,db,func(tx pgx.Tx)error{
        if e:=tx.QueryRow(ctx,`SELECT p.server_scope::text,e.incarnation::text FROM phara_platform_config p CROSS JOIN phara_presence_review_epoch e WHERE p.singleton AND e.singleton AND e.phase='open'`).Scan(&f.Scope,&f.Incarnation);e!=nil||f.Scope!=tickets.Scope{return deny}
        if e:=tx.QueryRow(ctx,`INSERT INTO phara_accounts(email,activated_at) VALUES('quiet-pair@example.test',clock_timestamp()) RETURNING id`).Scan(&f.Recipient);e!=nil{return e}
        _,hash:=newToken();var handleHash []byte;f.Handle,handleHash=newToken()
        lease,event:=platform.RandomID(),platform.RandomID()
        for _,q:=range []struct{sql string;args []any}{
            {`INSERT INTO phara_web_sessions(token_hash,account_id,expires_at,platform_session_id,platform_session_epoch) VALUES($1,$2,clock_timestamp()+interval '5 minutes',$3,1)`,[]any{hash,f.Recipient,f.Session}},
            {`INSERT INTO phara_presence_review_leases(id,connection_id,account_id,incarnation,session_id,session_epoch,confirmed_at,expires_at) VALUES($1,$2,$3,$4,$5,1,clock_timestamp()-interval '10 seconds',clock_timestamp()+interval '5 minutes')`,[]any{lease,platform.RandomID(),f.Recipient,f.Incarnation,f.Session}},
            {`INSERT INTO phara_presence_review_connection_handles(handle_hash,lease_id) VALUES($1,$2)`,[]any{handleHash,lease}},
            {`INSERT INTO phara_draft_quiet_fence_outbox(event_id,server_scope,incarnation,kind,recipient_id,generation,drain_state,drain_terminal_at) VALUES($1,$2,$3,'global',0,123,'unconfirmed',clock_timestamp())`,[]any{event,f.Scope,f.Incarnation}},
            {`INSERT INTO phara_quiet_prospective_epochs(delivery_epoch,server_scope,presence_incarnation,predecessor_event,predecessor_disposition,approval_nonce,actor_id,session_hash,session_epoch,authority_revision,challenge_hash,intent_hash,release_manifest_sha256,prior_writer_closure_sha256,policy_snapshot_sha256,approved_at,expires_at,writer_receipt_sha256,committed_at) VALUES($1,$2,$3,$4,'unconfirmed',$5,$6,$7,1,0,$8,$8,$8,$8,$8,clock_timestamp()-interval '5 seconds',clock_timestamp()+interval '1 minute',$9,clock_timestamp())`,[]any{f.Epoch,f.Scope,f.Incarnation,event,platform.RandomID(),f.Recipient,hash,bytes.Repeat([]byte{1},32),bytes.Repeat([]byte{2},32)}},
            {`INSERT INTO phara_presence_review_choices(account_id,mode) VALUES($1,'available')`,[]any{f.Recipient}},
        }{if _,e:=tx.Exec(ctx,q.sql,q.args...);e!=nil{return e}}
        p,e:=lockProspectivePolicyActual(ctx,tx,f.Scope,f.Incarnation,f.Epoch,f.Recipient);if e!=nil{return e}
        f.GlobalDigest,f.RecipientDigest=p.GlobalDigest,p.RecipientDigest
        if _,e=tx.Exec(ctx,`INSERT INTO phara_quiet_prospective_policy_fences(delivery_epoch,recipient_id,generation,policy_binding_sha256,projected_at) VALUES($1,0,1,$2,clock_timestamp()),($1,$3,1,$4,clock_timestamp())`,f.Epoch,f.GlobalDigest[:],f.Recipient,f.RecipientDigest[:]);e!=nil{return e}
        return nil
    })
    if e!=nil{return f,e}
    s:=&Service{db:db}
    conf:=prospectiveRingReceiverOwnerConfig{Host:host,Scope:f.Scope,Incarnation:f.Incarnation,DeliveryEpoch:f.Epoch,PeerSPKI:pin,Tickets:tickets,SigningKey:witnessKey}
    mux:=http.NewServeMux();mux.Handle(quietdelivery.RingReceiverV2Path,s.prospectiveRingReceiverOwnerHandlerReview(conf));h:=s.prospectiveRingPermitHandlerReview(conf,permitKey);mux.Handle(quietdelivery.RingPermitIssuePath,h);mux.Handle(quietdelivery.RingPermitRevalidatePath,h)
    f.Handler=mux
    return f,nil
}

