package messenger

// Review-only source/recipient authority composition. No socket is registered,
// no frame emitted, and a durable burn is not an app ACK or a delivery claim.
import (
    "bytes"
    "context"
    "crypto/ed25519"
    "crypto/sha256"
    "encoding/hex"
    "time"

    "github.com/jackc/pgx/v5"
    "phara/internal/platform"
    "phara/internal/quietdelivery"
)

func(s Store) currentMentionPermitSource(ctx context.Context,tx pgx.Tx,claim mentionReviewClaim,inc string,expected mentionReviewAudienceBinding,proof mentionReviewSignedOwner,keys map[string]ed25519.PublicKey,state string,digest []byte)(quietdelivery.ProspectiveMentionSource,error){
    reasons,e:=s.recheckMentionReviewClaimAudienceState(ctx,tx,claim,inc,expected,proof,keys,state,digest);if e!=nil{return quietdelivery.ProspectiveMentionSource{},e}
    binding,created,now,e:=s.readMentionReviewDispatchBinding(ctx,tx,claim.Binding.DispatchID,"in-app",inc)
    if e!=nil||!mentionReviewClaimCurrent(claim,binding,now){return quietdelivery.ProspectiveMentionSource{},errMentionReviewUnavailable}
    k:=binding.Key
    source:=quietdelivery.ProspectiveMentionSource{Scope:k.Scope,Incarnation:k.Incarnation,Channel:k.Channel,Message:k.Message,Dispatch:binding.DispatchID,ClaimLease:claim.LeaseID,MessageVersion:k.MessageVersion,Sender:k.Sender,Recipient:k.Recipient,Membership:k.Membership,OriginalReasons:binding.Reasons,Reasons:reasons,CreatedAtMicros:created.UnixMicro(),ClaimUntilMicros:claim.LeaseUntil.UnixMicro()}
    if !source.ValidAt(now){return quietdelivery.ProspectiveMentionSource{},errMentionReviewUnavailable}
    return source,nil
}

func(s Store) verifyMentionPermitRecipient(ctx context.Context,tx pgx.Tx,c prospectiveRingAttemptConfig,ticket string,w quietdelivery.RingReceiverV2OwnerProof,ws []byte,p quietdelivery.ProspectiveMentionPermit,ps []byte,actual quietdelivery.ProspectiveMentionSource)(time.Time,error){
    a:=p.Authority
    if s.Scope!=c.Scope||c.Tickets.Scope!=c.Scope||c.Tickets.Audience!="messenger"||!platform.ValidID(c.WriterInstance)||a.Scope!=c.Scope||a.Incarnation!=c.Incarnation||a.DeliveryEpoch!=c.DeliveryEpoch||bytes.Equal(c.PermitKey,c.WitnessKey)||!quietdelivery.VerifyRingReceiverV2Signature(c.WitnessKey,w,ws){return time.Time{},errMentionReviewUnavailable}
    for _,k:=range c.Tickets.Keys{if bytes.Equal(k,c.PermitKey)||bytes.Equal(k,c.WitnessKey){return time.Time{},errMentionReviewUnavailable}}
    var now time.Time
    if e:=tx.QueryRow(ctx,`SELECT clock_timestamp()`).Scan(&now);e!=nil{return time.Time{},e}
    cap,e:=c.Tickets.Verify(ticket,now);hash:=sha256.Sum256([]byte(ticket))
    if e!=nil||cap.Subject!=actual.Recipient||cap.SessionID!=a.SessionID||cap.SessionEpoch!=a.SessionEpoch||!cap.Has("messenger:access")||w.TicketDigest!=hex.EncodeToString(hash[:])||!quietdelivery.VerifyProspectiveMentionPermit(c.PermitKey,now,p,ps,w,actual){return time.Time{},errMentionReviewUnavailable}
    revoked,e:=s.revoked(ctx,tx,cap);if e!=nil||revoked{return time.Time{},errMentionReviewUnavailable}
    return now,nil
}

// Commits both the existing M010 claim consumption and M012 durable attempt
// in one transaction. Unknown commit or any mismatch cannot be retried.
// A real socket owner must hold the original in-memory attempt; persisted rows
// alone never authorize a later write or resumption.
func(s Store) burnProspectiveMentionAttempt(parent context.Context,c prospectiveRingAttemptConfig,ticket string,w quietdelivery.RingReceiverV2OwnerProof,ws []byte,p quietdelivery.ProspectiveMentionPermit,ps []byte,claim mentionReviewClaim,expected mentionReviewAudienceBinding,proof mentionReviewSignedOwner,keys map[string]ed25519.PublicKey)error{
    if s.DB==nil{return errMentionReviewUnavailable}
    ctx,cancel:=context.WithTimeout(parent,quietdelivery.ProspectiveInAppPermitTTL);defer cancel()
    e:=pgx.BeginFunc(ctx,s.DB,func(tx pgx.Tx)error{
        a:=p.Authority
        if e:=lockProspectiveWriterFence(ctx,tx,c,a);e!=nil{return e}
        source,e:=s.currentMentionPermitSource(ctx,tx,claim,c.Incarnation,expected,proof,keys,"pending",nil);if e!=nil{return e}
        now,e:=s.verifyMentionPermitRecipient(ctx,tx,c,ticket,w,ws,p,ps,source);if e!=nil{return e}
        digest,e:=quietdelivery.ProspectiveMentionPermitDigest(p);if e!=nil{return e}
        receiver,e:=hex.DecodeString(a.ReceiverDigest);if e!=nil||len(receiver)!=32{return errMentionReviewUnavailable}
        tag,e:=tx.Exec(ctx,`INSERT INTO public.messenger_quiet_prospective_attempts(dispatch_id,server_scope,presence_incarnation,delivery_epoch,surface,permit_binding_sha256,recipient_id,receiver_binding_sha256,admitted_at,expires_at) SELECT $1::uuid,$2::uuid,$3::uuid,$4::uuid,'in-app',$5,$6,$7,$8,$9 WHERE NOT EXISTS(SELECT 1 FROM messenger_draft_quiet_writer_claims WHERE dispatch_id=$1::uuid) ON CONFLICT DO NOTHING`,source.Dispatch,a.Scope,a.Incarnation,a.DeliveryEpoch,digest[:],source.Recipient,receiver,now,time.UnixMilli(a.ExpiresAt))
        if e!=nil||tag.RowsAffected()!=1{return errMentionReviewUnavailable}
        tag,e=tx.Exec(ctx,`UPDATE messenger_channel_mention_review_dispatch SET state='consumed',permit_digest=$4 WHERE dispatch_id=$1::uuid AND surface='in-app' AND state='pending' AND lease_id=$2::uuid AND lease_until=$3 AND lease_until>clock_timestamp() AND permit_digest IS NULL`,source.Dispatch,claim.LeaseID,claim.LeaseUntil,digest[:])
        if e!=nil||tag.RowsAffected()!=1{return errMentionReviewUnavailable};return nil
    })
    if e!=nil||ctx.Err()!=nil||p.Authority.ExpiresAt<=time.Now().UnixMilli(){return errMentionReviewUnavailable};return nil
}

// Final locked *eligibility* check for the original live socket attempt only.
// No write is implemented here. A future single socket writer must run this
// in its write transaction, use a fresh nonce and current peer proof, bound
// the write by both expiries, and never retry or reconstruct from storage.
func(s Store) revalidateProspectiveMentionAttempt(ctx context.Context,tx pgx.Tx,c prospectiveRingAttemptConfig,ticket string,w quietdelivery.RingReceiverV2OwnerProof,ws []byte,p quietdelivery.ProspectiveMentionPermit,ps []byte,claim mentionReviewClaim,expected mentionReviewAudienceBinding,proof mentionReviewSignedOwner,keys map[string]ed25519.PublicKey,nonce string,confirmation quietdelivery.ProspectiveMentionRevalidation,cs []byte)(time.Time,error){
    a:=p.Authority
    if e:=lockProspectiveWriterFence(ctx,tx,c,a);e!=nil{return time.Time{},e}
    digest,e:=quietdelivery.ProspectiveMentionPermitDigest(p);if e!=nil{return time.Time{},e}
    source,e:=s.currentMentionPermitSource(ctx,tx,claim,c.Incarnation,expected,proof,keys,"consumed",digest[:]);if e!=nil{return time.Time{},e}
    now,e:=s.verifyMentionPermitRecipient(ctx,tx,c,ticket,w,ws,p,ps,source);if e!=nil{return time.Time{},e}
    var actual,receiver []byte;var admitted,expiry time.Time
    if e=tx.QueryRow(ctx,`SELECT permit_binding_sha256,receiver_binding_sha256,admitted_at,expires_at FROM public.messenger_quiet_prospective_attempts WHERE dispatch_id=$1::uuid AND delivery_epoch=$2::uuid AND recipient_id=$3 AND surface='in-app' AND acknowledged_at IS NULL AND unconfirmed_at IS NULL FOR SHARE`,source.Dispatch,a.DeliveryEpoch,source.Recipient).Scan(&actual,&receiver,&admitted,&expiry);e!=nil||!bytes.Equal(actual,digest[:])||hex.EncodeToString(receiver)!=a.ReceiverDigest||expiry.UnixMilli()!=a.ExpiresAt{return time.Time{},errMentionReviewUnavailable}
    if e=tx.QueryRow(ctx,`SELECT clock_timestamp()`).Scan(&now);e!=nil||!quietdelivery.VerifyProspectiveMentionRevalidation(c.PermitKey,now,p,nonce,confirmation,cs){return time.Time{},errMentionReviewUnavailable}
    owner,e:=verifyMentionReviewOwner(expected,proof,keys,now,expected.Kinds&mentionReviewHere!=0);if e!=nil||time.UnixMilli(owner.payload.IssuedAtMs).Before(admitted)||time.UnixMilli(confirmation.ObservedAt).Before(admitted)||now.Sub(time.UnixMilli(owner.payload.IssuedAtMs))>250*time.Millisecond{return time.Time{},errMentionReviewUnavailable}
    until:=time.UnixMilli(confirmation.ExpiresAt);if expiry.Before(until){until=expiry};if proofExpiry:=time.UnixMilli(owner.payload.ExpiresAtMs);proofExpiry.Before(until){until=proofExpiry};if !until.After(now){return time.Time{},errMentionReviewUnavailable};return until,nil
}
