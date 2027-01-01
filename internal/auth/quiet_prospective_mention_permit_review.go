package auth

// Review-only private owner composition. No HTTP handler or receiver route:
// authenticated Messenger transport is still required before use. Source ACL is
// independently checked by Messenger; owner validates current recipient policy.
import (
    "bytes"
    "context"
    "crypto/ed25519"
    "encoding/hex"
    "time"

    "github.com/jackc/pgx/v5"
    "phara/internal/platform"
    "phara/internal/presence"
    "phara/internal/quietdelivery"
    "phara/internal/schema73"
)
func validMentionOwner(c prospectiveRingReceiverOwnerConfig,key ed25519.PrivateKey,w quietdelivery.RingReceiverV2OwnerProof,ws []byte)bool{
    if len(c.SigningKey)!=ed25519.PrivateKeySize||len(key)!=ed25519.PrivateKeySize||!bytes.Equal(key,ed25519.NewKeyFromSeed(key.Seed()))||bytes.Equal(key,c.SigningKey)||c.Tickets.Scope!=c.Scope||c.Tickets.Audience!="messenger"||w.Scope!=c.Scope||w.Incarnation!=c.Incarnation||w.DeliveryEpoch!=c.DeliveryEpoch||!quietdelivery.VerifyRingReceiverV2Signature(c.SigningKey.Public().(ed25519.PublicKey),w,ws){return false}
    if len(c.Tickets.Keys)==0||len(c.Tickets.Keys)>8||!bytes.Equal(c.SigningKey,ed25519.NewKeyFromSeed(c.SigningKey.Seed())){return false}
    for _,k:=range c.Tickets.Keys{if len(k)!=ed25519.PublicKeySize||bytes.Equal(k,key.Public().(ed25519.PublicKey))||bytes.Equal(k,c.SigningKey.Public().(ed25519.PublicKey)){return false}}
    return true
}
// The same current confirmed recipient lease used for the witness is already locked. Here also needs current activity, and unknown/unbound presence denies.
func lockMentionHereCurrent(ctx context.Context,tx pgx.Tx,w quietdelivery.RingReceiverV2OwnerProof,policy prospectivePolicySnapshot,reasons int16,until time.Time)(time.Time,error){
    if reasons & presence.MentionReasonHere==0{return until,nil}
    if policy.Recipient.Mode!="available"{return time.Time{},errProspectivePolicy}
    var activity time.Time;var unknown bool
    if e:=tx.QueryRow(ctx,`SELECT last_activity FROM phara_presence_review_activity WHERE account_id=$1 AND incarnation=$2::uuid FOR SHARE`,w.Recipient,w.Incarnation).Scan(&activity);e!=nil||activity.After(policy.ObservedAt)||!activity.Add(5*time.Minute).After(policy.ObservedAt){return time.Time{},errProspectivePolicy}
    if e:=tx.QueryRow(ctx,`SELECT EXISTS(SELECT 1 FROM phara_presence_review_leases l JOIN phara_web_sessions w ON w.account_id=l.account_id AND w.platform_session_id=l.session_id AND w.platform_session_epoch=l.session_epoch WHERE l.account_id=$1 AND l.incarnation=$2::uuid AND l.expires_at>$3 AND w.expires_at>$3 AND NOT EXISTS(SELECT 1 FROM phara_presence_review_connection_handles h WHERE h.lease_id=l.id))`,w.Recipient,w.Incarnation,policy.ObservedAt).Scan(&unknown);e!=nil||unknown{return time.Time{},errProspectivePolicy}
    return minTimeProspective(until,activity.Add(5*time.Minute)),nil
}
func(s *Service) issueProspectiveMentionPermitReview(parent context.Context,c prospectiveRingReceiverOwnerConfig,key ed25519.PrivateKey,ticket string,w quietdelivery.RingReceiverV2OwnerProof,ws []byte,source quietdelivery.ProspectiveMentionSource)(quietdelivery.ProspectiveMentionPermit,[]byte,error){
    deny:=func()(quietdelivery.ProspectiveMentionPermit,[]byte,error){return quietdelivery.ProspectiveMentionPermit{},nil,errProspectivePolicy}
    if s==nil||s.db==nil||!validMentionOwner(c,key,w,ws)||!source.ValidAt(time.Now())||source.Scope!=w.Scope||source.Incarnation!=w.Incarnation||source.Recipient!=w.Recipient{return deny()}
    ctx,cancel:=context.WithTimeout(parent,quietdelivery.ProspectiveInAppPermitTTL);defer cancel()
    var p quietdelivery.ProspectiveMentionPermit;var sig []byte
    e:=pgx.BeginFunc(ctx,s.db,func(tx pgx.Tx)error{
        if e:=schema73.CheckOwnerTx(ctx,tx);e!=nil{return e}
        policy,until,e:=lockProspectiveRingPermitCurrent(ctx,tx,c,ticket,w);if e!=nil{return e}
        now:=policy.ObservedAt
        if !source.ValidAt(now)||(source.Reasons & presence.MentionReasonHere!=0&&policy.Recipient.Mode!="available"){return errProspectivePolicy}
        until,e=lockMentionHereCurrent(ctx,tx,w,policy,source.Reasons,until);if e!=nil{return e}
        until=minTimeProspective(until,time.UnixMicro(source.ClaimUntilMicros),time.UnixMicro(source.CreatedAtMicros).Add(5*time.Second))
        if until.UnixMilli()<=now.UnixMilli(){return errProspectivePolicy}
        receiver,e:=quietdelivery.ReceiverProofDigest(w);if e!=nil{return e}
        p=quietdelivery.ProspectiveMentionPermit{Source:source,Authority:quietdelivery.ProspectiveRingPermit{Scope:w.Scope,Incarnation:w.Incarnation,DeliveryEpoch:w.DeliveryEpoch,DispatchID:source.Dispatch,Recipient:w.Recipient,SessionID:w.SessionID,SessionEpoch:w.SessionEpoch,ReceiverDigest:receiver,GlobalDigest:hex.EncodeToString(policy.GlobalDigest[:]),RecipientDigest:hex.EncodeToString(policy.RecipientDigest[:]),GlobalGeneration:policy.GlobalGeneration,RecipientGeneration:policy.RecipientGeneration,ObservedAt:now.UnixMilli(),ExpiresAt:until.UnixMilli()}}
        digest,e:=quietdelivery.ProspectiveMentionPermitDigest(p);if e!=nil{return e}
        a:=p.Authority
        tag,e:=tx.Exec(ctx,`INSERT INTO public.phara_quiet_prospective_permit_epochs(dispatch_id,server_scope,presence_incarnation,delivery_epoch,surface,permit_binding_sha256,issued_at,expires_at) SELECT $1::uuid,$2::uuid,$3::uuid,$4::uuid,'in-app',$5,$6,$7 WHERE NOT EXISTS(SELECT 1 FROM phara_draft_quiet_durable_permits WHERE dispatch_id=$1::uuid) ON CONFLICT DO NOTHING`,source.Dispatch,w.Scope,w.Incarnation,w.DeliveryEpoch,digest[:],time.UnixMilli(a.ObservedAt),time.UnixMilli(a.ExpiresAt))
        if e!=nil||tag.RowsAffected()!=1{return errProspectivePolicy}
        raw,e:=quietdelivery.ProspectiveMentionPermitBytes(p);if e!=nil{return e};sig=ed25519.Sign(key,raw);return nil
    })
    if e!=nil||ctx.Err()!=nil||!quietdelivery.VerifyProspectiveMentionPermit(key.Public().(ed25519.PublicKey),time.Now(),p,sig,w,source){return deny()}
    return p,sig,nil
}
func(s *Service) revalidateProspectiveMentionPermitReview(parent context.Context,c prospectiveRingReceiverOwnerConfig,key ed25519.PrivateKey,ticket,nonce string,w quietdelivery.RingReceiverV2OwnerProof,ws []byte,p quietdelivery.ProspectiveMentionPermit,ps []byte)(quietdelivery.ProspectiveMentionRevalidation,[]byte,error){
    deny:=func()(quietdelivery.ProspectiveMentionRevalidation,[]byte,error){return quietdelivery.ProspectiveMentionRevalidation{},nil,errProspectivePolicy}
    if s==nil||s.db==nil||!platform.ValidID(nonce)||nonce==p.Source.Dispatch||!validMentionOwner(c,key,w,ws)||!quietdelivery.VerifyProspectiveMentionPermit(key.Public().(ed25519.PublicKey),time.Now(),p,ps,w,p.Source){return deny()}
    ctx,cancel:=context.WithTimeout(parent,quietdelivery.ProspectiveInAppPermitTTL);defer cancel()
    var out quietdelivery.ProspectiveMentionRevalidation;var sig []byte
    e:=pgx.BeginFunc(ctx,s.db,func(tx pgx.Tx)error{
        if e:=schema73.CheckOwnerTx(ctx,tx);e!=nil{return e}
        policy,until,e:=lockProspectiveRingPermitCurrent(ctx,tx,c,ticket,w);if e!=nil{return e};now:=policy.ObservedAt;a:=p.Authority
        if (p.Source.Reasons & presence.MentionReasonHere!=0&&policy.Recipient.Mode!="available")||!quietdelivery.VerifyProspectiveMentionPermit(key.Public().(ed25519.PublicKey),now,p,ps,w,p.Source)||a.GlobalGeneration!=policy.GlobalGeneration||a.RecipientGeneration!=policy.RecipientGeneration||a.GlobalDigest!=hex.EncodeToString(policy.GlobalDigest[:])||a.RecipientDigest!=hex.EncodeToString(policy.RecipientDigest[:]){return errProspectivePolicy}
        digest,e:=quietdelivery.ProspectiveMentionPermitDigest(p);if e!=nil{return e}
        var actual []byte;var issued,expires time.Time
        if e=tx.QueryRow(ctx,`SELECT permit_binding_sha256,issued_at,expires_at FROM public.phara_quiet_prospective_permit_epochs WHERE dispatch_id=$1::uuid AND server_scope=$2::uuid AND presence_incarnation=$3::uuid AND delivery_epoch=$4::uuid AND surface='in-app' FOR SHARE`,a.DispatchID,a.Scope,a.Incarnation,a.DeliveryEpoch).Scan(&actual,&issued,&expires);e!=nil||!bytes.Equal(actual,digest[:])||issued.UnixMilli()!=a.ObservedAt||expires.UnixMilli()!=a.ExpiresAt{return errProspectivePolicy}
        until,e=lockMentionHereCurrent(ctx,tx,w,policy,p.Source.Reasons,until);if e!=nil{return e}
        until=minTimeProspective(until,expires,now.Add(250*time.Millisecond));if until.UnixMilli()<=now.UnixMilli(){return errProspectivePolicy}
        out=quietdelivery.ProspectiveMentionRevalidation{Nonce:nonce,PermitDigest:hex.EncodeToString(digest[:]),ObservedAt:now.UnixMilli(),ExpiresAt:until.UnixMilli()}
        raw,e:=quietdelivery.ProspectiveMentionRevalidationBytes(out);if e!=nil{return e};sig=ed25519.Sign(key,raw);return nil
    })
    if e!=nil||ctx.Err()!=nil||!quietdelivery.VerifyProspectiveMentionRevalidation(key.Public().(ed25519.PublicKey),time.Now(),p,nonce,out,sig){return deny()}
    return out,sig,nil
}
