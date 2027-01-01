package messenger

// Review-only durable pre-write attempt; never writes to a socket. An actual
// negotiated same-connection receiver and fresh owner revalidation plus the
// existing ordinary source/recipient membership checks remain mandatory before
// any later optional write. A successful burn cannot be reused or retried.
import (
    "bytes"
    "context"
    "crypto/ed25519"
    "crypto/sha256"
    "encoding/hex"
    "errors"
    "time"

    "github.com/jackc/pgx/v5"
    "phara/internal/platform"
    "phara/internal/quietdelivery"
)

var errProspectiveRingAttempt=errors.New("prospective ring attempt unavailable")
type prospectiveRingAttemptConfig struct{
    Scope,Incarnation,DeliveryEpoch,WriterInstance string
    WitnessKey,PermitKey ed25519.PublicKey
    Tickets platform.Verifier
}
func lockProspectiveWriterFence(ctx context.Context,tx pgx.Tx,c prospectiveRingAttemptConfig,p quietdelivery.ProspectiveRingPermit)error{
    var ready bool
    if e:=tx.QueryRow(ctx,`SELECT current_database()='messenger' AND current_user='phara_messenger' AND current_user=session_user AND EXISTS(SELECT 1 FROM pg_roles WHERE rolname=current_user AND rolcanlogin AND NOT (rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls)) AND EXISTS(SELECT 1 FROM pg_database d JOIN pg_roles r ON r.oid=d.datdba WHERE d.datname=current_database() AND r.rolname='phara_messenger_bootstrap') AND (SELECT array_agg(version ORDER BY version) FROM public.messenger_schema_migrations)=ARRAY(SELECT generate_series(1,12))`).Scan(&ready);e!=nil||!ready{return errProspectiveRingAttempt}
    var epoch string
    if e:=tx.QueryRow(ctx,`SELECT delivery_epoch::text FROM public.messenger_quiet_prospective_epochs WHERE server_scope=$1::uuid AND presence_incarnation=$2::uuid AND delivery_epoch=$3::uuid AND writer_instance=$4::uuid AND owner_commit_sha256 IS NOT NULL AND committed_at IS NOT NULL AND retired_at IS NULL FOR SHARE`,c.Scope,c.Incarnation,c.DeliveryEpoch,c.WriterInstance).Scan(&epoch);e!=nil||epoch!=c.DeliveryEpoch{return errProspectiveRingAttempt}
    for _,want:=range []struct{id,generation int64;digest string}{{0,p.GlobalGeneration,p.GlobalDigest},{p.Recipient,p.RecipientGeneration,p.RecipientDigest}}{
        var generation int64;var digest []byte
        if e:=tx.QueryRow(ctx,`SELECT generation,policy_binding_sha256 FROM public.messenger_quiet_prospective_policy_fences WHERE delivery_epoch=$1::uuid AND recipient_id=$2 AND phase='current' FOR SHARE`,epoch,want.id).Scan(&generation,&digest);e!=nil||generation!=want.generation||hex.EncodeToString(digest)!=want.digest{return errProspectiveRingAttempt}
    }
    return nil
}
func(s Store) burnProspectiveRingAttempt(parent context.Context,c prospectiveRingAttemptConfig,ticket,dispatch string,sender,localVersion int64,w quietdelivery.RingReceiverV2OwnerProof,witnessSig []byte,p quietdelivery.ProspectiveRingPermit,permitSig []byte)error{
    if s.DB==nil||s.Scope!=c.Scope||c.Tickets.Scope!=c.Scope||c.Tickets.Audience!="messenger"||!platform.ValidID(c.WriterInstance)||p.Scope!=c.Scope||p.Incarnation!=c.Incarnation||p.DeliveryEpoch!=c.DeliveryEpoch||sender<=0||sender==p.Recipient||localVersion<0||bytes.Equal(c.PermitKey,c.WitnessKey)||!quietdelivery.VerifyRingReceiverV2Signature(c.WitnessKey,w,witnessSig)||!quietdelivery.VerifyProspectiveRingPermit(c.PermitKey,time.Now(),p,permitSig,w,dispatch){return errProspectiveRingAttempt}
    for _,k:=range c.Tickets.Keys{if bytes.Equal(k,c.PermitKey)||bytes.Equal(k,c.WitnessKey){return errProspectiveRingAttempt}}
    ctx,cancel:=context.WithTimeout(parent,quietdelivery.ProspectiveRingPermitTTL);defer cancel()
    err:=pgx.BeginFunc(ctx,s.DB,func(tx pgx.Tx)error{
        if e:=lockProspectiveWriterFence(ctx,tx,c,p);e!=nil{return e}
        var lock bool
        if e:=tx.QueryRow(ctx,`SELECT pg_try_advisory_xact_lock(hashtextextended('messenger:voice-social:'||$1::bigint::text,0))`,p.Recipient).Scan(&lock);e!=nil||!lock{return errProspectiveRingAttempt}
        pref,e:=readVoiceSocialPreferences(ctx,tx,p.Recipient)
        if e!=nil||!voiceRingPolicyMatches(pref,sender,localVersion){return errProspectiveRingAttempt}
        var now time.Time
        if e=tx.QueryRow(ctx,`SELECT clock_timestamp()`).Scan(&now);e!=nil{return e}
        cap,e:=c.Tickets.Verify(ticket,now);hash:=sha256.Sum256([]byte(ticket))
        if e!=nil||cap.Subject!=p.Recipient||cap.SessionID!=p.SessionID||cap.SessionEpoch!=p.SessionEpoch||w.TicketDigest!=hex.EncodeToString(hash[:])||!quietdelivery.VerifyProspectiveRingPermit(c.PermitKey,now,p,permitSig,w,dispatch){return errProspectiveRingAttempt}
        revoked,e:=s.revoked(ctx,tx,cap);if e!=nil||revoked{return errProspectiveRingAttempt}
        digest,e:=quietdelivery.ProspectiveRingPermitDigest(p);if e!=nil{return e}
        receiver,e:=hex.DecodeString(p.ReceiverDigest);if e!=nil||len(receiver)!=32{return errProspectiveRingAttempt}
        deadline:=time.UnixMilli(p.ExpiresAt)
        if !deadline.After(now){return errProspectiveRingAttempt}
        tag,e:=tx.Exec(ctx,`INSERT INTO public.messenger_quiet_prospective_attempts(dispatch_id,server_scope,presence_incarnation,delivery_epoch,surface,permit_binding_sha256,recipient_id,receiver_binding_sha256,admitted_at,expires_at) SELECT $1::uuid,$2::uuid,$3::uuid,$4::uuid,'incoming-ring',$5,$6,$7,$8,$9 WHERE NOT EXISTS(SELECT 1 FROM messenger_draft_quiet_writer_claims WHERE dispatch_id=$1::uuid) ON CONFLICT DO NOTHING`,dispatch,p.Scope,p.Incarnation,p.DeliveryEpoch,digest[:],p.Recipient,receiver,now,deadline)
        if e!=nil||tag.RowsAffected()!=1{return errProspectiveRingAttempt}
        return nil
    })
    if err!=nil||ctx.Err()!=nil||p.ExpiresAt<=time.Now().UnixMilli(){return errProspectiveRingAttempt}
    return nil
}
