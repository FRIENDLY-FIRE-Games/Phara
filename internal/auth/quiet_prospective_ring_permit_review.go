package auth

// Review-only actual current owner ring authorization. No listener or ordinary
// runtime. A receiver witness is independently signed and checked again
// against the current account, session and opaque owner lease before a fresh
// permit is signed and durably recorded. No retry on uncertain commit.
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

func(s *Service) issueProspectiveRingPermitReview(parent context.Context,c prospectiveRingReceiverOwnerConfig,permitKey ed25519.PrivateKey,ticket,dispatch string,w quietdelivery.RingReceiverV2OwnerProof,witnessSig []byte)(quietdelivery.ProspectiveRingPermit,[]byte,error){
    deny:=func()(quietdelivery.ProspectiveRingPermit,[]byte,error){return quietdelivery.ProspectiveRingPermit{},nil,errProspectivePolicy}
    if s==nil||s.db==nil||!platform.ValidID(dispatch)||len(c.SigningKey)!=ed25519.PrivateKeySize||len(permitKey)!=ed25519.PrivateKeySize||!bytes.Equal(permitKey,ed25519.NewKeyFromSeed(permitKey.Seed()))||bytes.Equal(permitKey,c.SigningKey)||c.Tickets.Scope!=c.Scope||c.Tickets.Audience!="messenger"||w.Scope!=c.Scope||w.Incarnation!=c.Incarnation||w.DeliveryEpoch!=c.DeliveryEpoch||!quietdelivery.VerifyRingReceiverV2Signature(c.SigningKey.Public().(ed25519.PublicKey),w,witnessSig){return deny()}
    pub:=permitKey.Public().(ed25519.PublicKey)
    for _,k:=range c.Tickets.Keys{if bytes.Equal(k,pub){return deny()}}
    ctx,cancel:=context.WithTimeout(parent,quietdelivery.ProspectiveRingPermitTTL);defer cancel()
    var p quietdelivery.ProspectiveRingPermit
    var sig []byte
    e:=pgx.BeginFunc(ctx,s.db,func(tx pgx.Tx)error{
        now:=time.Now()
        cap,e:=c.Tickets.Verify(ticket,now)
        hash:=sha256.Sum256([]byte(ticket))
        if e!=nil||cap.Subject!=w.Recipient||cap.SessionID!=w.SessionID||cap.SessionEpoch!=w.SessionEpoch||cap.ServerScope!=w.Scope||!cap.Has("messenger:access")||w.TicketDigest!=hex.EncodeToString(hash[:])||w.ObservedAt>now.UnixMilli()||w.ExpiresAt<=now.UnixMilli(){return errProspectivePolicy}
        policy,e:=lockProspectivePolicyCurrent(ctx,tx,w.Scope,w.Incarnation,w.DeliveryEpoch,w.Recipient)
        if e!=nil{return e}
        var sessionUntil,leaseUntil time.Time
        var admin bool
        if e=tx.QueryRow(ctx,`SELECT a.is_first_admin AND s.mfa_verified,s.expires_at FROM phara_accounts a JOIN phara_web_sessions s ON s.account_id=a.id WHERE a.id=$1 AND s.platform_session_id=$2::uuid AND s.platform_session_epoch=$3 AND s.expires_at>clock_timestamp() FOR SHARE OF s`,w.Recipient,w.SessionID,w.SessionEpoch).Scan(&admin,&sessionUntil);e!=nil||admin!=cap.Has("platform:admin")||sessionUntil.Unix()<cap.ExpiresAt{return errProspectivePolicy}
        if e=tx.QueryRow(ctx,`SELECT l.expires_at FROM phara_presence_review_leases l JOIN phara_presence_review_connection_handles h ON h.lease_id=l.id WHERE l.id=$1::uuid AND l.account_id=$2 AND l.session_id=$3::uuid AND l.session_epoch=$4 AND l.incarnation=$5::uuid AND l.expires_at>clock_timestamp() FOR SHARE OF l,h`,w.DeviceLease,w.Recipient,w.SessionID,w.SessionEpoch,w.Incarnation).Scan(&leaseUntil);e!=nil{return errProspectivePolicy}
        if e=tx.QueryRow(ctx,`SELECT clock_timestamp()`).Scan(&policy.ObservedAt);e!=nil{return e}
        now=policy.ObservedAt
        if _,e=c.Tickets.Verify(ticket,now);e!=nil{return errProspectivePolicy}
        until:=now.Add(quietdelivery.ProspectiveRingPermitTTL)
        for _,v:=range []time.Time{sessionUntil,leaseUntil,time.Unix(cap.ExpiresAt,0),time.UnixMilli(w.ExpiresAt)}{if v.Before(until){until=v}}
        allowed,e:=policy.permitsOptional(until)
        if e!=nil||!allowed||until.UnixMilli()<=now.UnixMilli(){return errProspectivePolicy}
        receiver,e:=quietdelivery.ReceiverProofDigest(w);if e!=nil{return e}
        p=quietdelivery.ProspectiveRingPermit{Scope:w.Scope,Incarnation:w.Incarnation,DeliveryEpoch:w.DeliveryEpoch,DispatchID:dispatch,Recipient:w.Recipient,SessionID:w.SessionID,SessionEpoch:w.SessionEpoch,ReceiverDigest:receiver,GlobalDigest:hex.EncodeToString(policy.GlobalDigest[:]),RecipientDigest:hex.EncodeToString(policy.RecipientDigest[:]),GlobalGeneration:policy.GlobalGeneration,RecipientGeneration:policy.RecipientGeneration,ObservedAt:now.UnixMilli(),ExpiresAt:until.UnixMilli()}
        digest,e:=quietdelivery.ProspectiveRingPermitDigest(p);if e!=nil{return e}
        // Never reuse a dispatch already burned by the old unknown epoch.
        tag,e:=tx.Exec(ctx,`INSERT INTO public.phara_quiet_prospective_permit_epochs(dispatch_id,server_scope,presence_incarnation,delivery_epoch,surface,permit_binding_sha256,issued_at,expires_at) SELECT $1::uuid,$2::uuid,$3::uuid,$4::uuid,'incoming-ring',$5,$6,$7 WHERE NOT EXISTS(SELECT 1 FROM phara_draft_quiet_durable_permits WHERE dispatch_id=$1::uuid) ON CONFLICT DO NOTHING`,dispatch,w.Scope,w.Incarnation,w.DeliveryEpoch,digest[:],time.UnixMilli(p.ObservedAt),time.UnixMilli(p.ExpiresAt))
        if e!=nil||tag.RowsAffected()!=1{return errProspectivePolicy}
        body,e:=quietdelivery.ProspectiveRingPermitBytes(p);if e!=nil{return e}
        sig=ed25519.Sign(permitKey,body)
        return nil
    })
    if e!=nil||ctx.Err()!=nil||!quietdelivery.VerifyProspectiveRingPermit(pub,time.Now(),p,sig,w,dispatch){return deny()}
    return p,sig,nil
}
