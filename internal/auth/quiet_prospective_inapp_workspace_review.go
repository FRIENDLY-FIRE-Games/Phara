package auth

// Review-only Workspace optional alert authority. No registered endpoint,
// timer, browser renderer, native route or ordinary notification-list caller.
// A durable positive reservation is NOT a display/transport receipt.
import (
    "bytes"
    "context"
    "crypto/ed25519"
    "time"

    "github.com/jackc/pgx/v5"
    "phara/internal/quietdelivery"
)

type prospectiveWorkspaceAlertConfig struct {
    Fence prospectiveFenceOwnerConfig
    AlertKey ed25519.PrivateKey // independent of ring, owner and writer keys
}
func(c prospectiveWorkspaceAlertConfig)valid()bool{
    if !c.Fence.valid()||len(c.AlertKey)!=ed25519.PrivateKeySize||!bytes.Equal(c.AlertKey,ed25519.NewKeyFromSeed(c.AlertKey.Seed())){return false}
    pub:=c.AlertKey.Public().(ed25519.PublicKey)
    if !c.Fence.Seed.KeyDistinct(pub)||bytes.Equal(pub,c.Fence.PermitKey)||bytes.Equal(pub,c.Fence.Ring.SigningKey.Public().(ed25519.PublicKey)){return false}
    for _,k:=range c.Fence.Ring.Tickets.Keys{if bytes.Equal(pub,k){return false}}
    return true
}

// Source and ID are a trusted fresh event reference, never an alert text or
// caller-supplied policy/access boolean. Only a current unread row authorized
// by the same view as the ordinary inbox can become an optional alert.
// SQL table names are closed constants, never interpolated from the caller.
func lockWorkspaceAlertEvent(ctx context.Context,tx pgx.Tx,account int64,scope,source string,id int64,tasksDisabled bool)(quietdelivery.ProspectiveInAppEvent,error){
    var out quietdelivery.ProspectiveInAppEvent
    var q string
    switch source{
    case "task":
        if tasksDisabled{return out,errProspectivePolicy}
        q=`SELECT created_at FROM public.phara_task_notifications WHERE id=$1 AND account_id=$2 AND read_at IS NULL FOR SHARE`
    case "document":
        q=`SELECT created_at FROM public.phara_document_person_notifications WHERE id=$1 AND account_id=$2 AND read_at IS NULL FOR SHARE`
    default:return out,errProspectivePolicy
    }
    if account<=0||id<=0{return out,errProspectivePolicy}
    var row,visible time.Time
    if e:=tx.QueryRow(ctx,q,id,account).Scan(&row);e!=nil{return out,errProspectivePolicy}
    if e:=tx.QueryRow(ctx,`SELECT created_at FROM (`+contentInboxSQL+`) inbox WHERE source=$3 AND id=$4 AND read_at IS NULL`,account,tasksDisabled,source,id).Scan(&visible);e!=nil||!visible.Equal(row){return out,errProspectivePolicy}
    return quietdelivery.ProspectiveInAppEvent{Scope:scope,Recipient:account,Source:source,NotificationID:id,CreatedAtMicros:row.UnixMicro()},nil
}

// Validate actual bound owner session, current opaque lease, committed exact
// seed, global then recipient policy/fence and current inbox visibility. The
// connection hash is provided by an authenticated same-origin owner handler,
// not a user-selected recipient or arbitrary destination. No mutations to
// the existing notification row, reads, unread counters or chat/call state.
func(s *Service) reserveProspectiveWorkspaceAlertReview(parent context.Context,c prospectiveWorkspaceAlertConfig,account int64,sessionHash,connectionHash []byte,source string,id int64)(quietdelivery.ProspectiveInAppPermit,quietdelivery.ProspectiveInAppReceiver,[]byte,error){
    deny:=func()(quietdelivery.ProspectiveInAppPermit,quietdelivery.ProspectiveInAppReceiver,[]byte,error){return quietdelivery.ProspectiveInAppPermit{},quietdelivery.ProspectiveInAppReceiver{},nil,errProspectivePolicy}
    if s==nil||s.db==nil||!c.valid()||account<=0||len(sessionHash)!=32||len(connectionHash)!=32||bytes.Equal(sessionHash,connectionHash)||bytes.Equal(connectionHash,make([]byte,32))||id<=0{return deny()}
    ctx,cancel:=context.WithTimeout(parent,quietdelivery.ProspectiveInAppPermitTTL);defer cancel()
    b:=c.Fence.Seed.Binding
    var p quietdelivery.ProspectiveInAppPermit
    var receiver quietdelivery.ProspectiveInAppReceiver
    var sig []byte
    e:=pgx.BeginFunc(ctx,s.db,func(tx pgx.Tx)error{
        // This verifies the actual M073 catalogue, committed predecessor,
        // seed digest and complete immutable current global/recipient map.
        generation,e:=lockProspectiveOwnerDeliveryMap(ctx,tx,c.Fence,account);if e!=nil{return e}
        policy,e:=lockProspectivePolicyCurrent(ctx,tx,b.Scope,b.Incarnation,b.DeliveryEpoch,account);if e!=nil||policy.RecipientGeneration!=generation{return errProspectivePolicy}
        f,e:=lockPresenceReviewIdentity(ctx,tx,account,sessionHash);if e!=nil||f.proof.Binding.Scope!=b.Scope||f.proof.Binding.Incarnation!=b.Incarnation{return errProspectivePolicy}
        var leaseUntil time.Time
        receiver=quietdelivery.ProspectiveInAppReceiver{Scope:b.Scope,Incarnation:b.Incarnation,DeliveryEpoch:b.DeliveryEpoch,Recipient:account,SessionID:f.proof.SessionID,SessionEpoch:f.proof.Epoch}
        if e=tx.QueryRow(ctx,`SELECT l.id::text,l.connection_id::text,l.expires_at FROM public.phara_presence_review_leases l JOIN public.phara_presence_review_connection_handles h ON h.lease_id=l.id WHERE h.handle_hash=$1 AND l.account_id=$2 AND l.session_id=$3::uuid AND l.session_epoch=$4 AND l.incarnation=$5::uuid AND l.expires_at>clock_timestamp() FOR SHARE OF l,h`,connectionHash,account,f.proof.SessionID,f.proof.Epoch,b.Incarnation).Scan(&receiver.LeaseID,&receiver.ConnectionID,&leaseUntil);e!=nil{return errProspectivePolicy}
        receiver.ExpiresAt=minTimeProspective(f.expiry,leaseUntil).UnixMilli()
        event,e:=lockWorkspaceAlertEvent(ctx,tx,account,b.Scope,source,id,s.tasksDisabled);if e!=nil{return e}
        // DB wall time after every identity/source lock, not caller time or
        // transaction start. No polling/replay of old inbox history.
        if e=tx.QueryRow(ctx,`SELECT clock_timestamp()`).Scan(&policy.ObservedAt);e!=nil{return e}
        now:=policy.ObservedAt
        created:=time.UnixMicro(event.CreatedAtMicros)
        until:=minTimeProspective(now.Add(quietdelivery.ProspectiveInAppPermitTTL),time.UnixMilli(receiver.ExpiresAt),created.Add(quietdelivery.ProspectiveInAppEventLifetime))
        if created.After(now)||!until.After(now){return errProspectivePolicy}
        allowed,e:=policy.permitsOptional(until);if e!=nil||!allowed{return errProspectivePolicy}
        p,e=quietdelivery.NewProspectiveInAppPermit(event,receiver,policy.GlobalDigest,policy.RecipientDigest,policy.GlobalGeneration,policy.RecipientGeneration,now,until);if e!=nil{return e}
        digest,e:=quietdelivery.ProspectiveInAppPermitDigest(p);if e!=nil{return e}
        // Same immutable event across all browser tabs, sessions and delivery
        // epochs obtains at most one positive owner reservation. Old unknown
        // epoch identities are not reused. This is not a consumer ACK.
        tag,e:=tx.Exec(ctx,`INSERT INTO public.phara_quiet_prospective_permit_epochs(dispatch_id,server_scope,presence_incarnation,delivery_epoch,surface,permit_binding_sha256,issued_at,expires_at) SELECT $1::uuid,$2::uuid,$3::uuid,$4::uuid,'in-app',$5,$6,$7 WHERE NOT EXISTS(SELECT 1 FROM public.phara_draft_quiet_durable_permits WHERE dispatch_id=$1::uuid) ON CONFLICT DO NOTHING`,p.DispatchID,b.Scope,b.Incarnation,b.DeliveryEpoch,digest[:],time.UnixMilli(p.ObservedAt),time.UnixMilli(p.ExpiresAt))
        if e!=nil||tag.RowsAffected()!=1{return errProspectivePolicy}
        raw,e:=quietdelivery.ProspectiveInAppPermitBytes(p);if e!=nil{return e}
        sig=ed25519.Sign(c.AlertKey,raw)
        return presenceReviewIdentityStillCurrent(ctx,tx,f)
    })
    // Never return a possibly uncommitted or expired signature; no retry on
    // uncertain commit. List/read state is unaffected even if alert denied.
    if e!=nil||ctx.Err()!=nil||!quietdelivery.VerifyProspectiveInAppPermit(c.AlertKey.Public().(ed25519.PublicKey),time.Now(),p,sig,p.Event,receiver){return deny()}
    return p,receiver,sig,nil
}
