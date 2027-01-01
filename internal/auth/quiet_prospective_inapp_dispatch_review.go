package auth

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"phara/internal/quietdelivery"
)

// Private owner admission input is the authenticated session cookie hash and
// connection handle hash from same-origin context, never a request-selected
// recipient. No HTTP route or socket authority is registered. The transport
// must pin the returned receiver and public key independently of envelopes.
type workspaceAlertAdmissionReview struct {
	Receiver quietdelivery.ProspectiveInAppReceiver
	PublicKey ed25519.PublicKey
	sessionHash, connectionHash [32]byte
}

func lockWorkspaceAlertReceiverReview(ctx context.Context, tx pgx.Tx, c prospectiveWorkspaceAlertConfig, account int64, sessionHash, connectionHash []byte)(quietdelivery.ProspectiveInAppReceiver,presenceOwnerIdentity,error){
	var receiver quietdelivery.ProspectiveInAppReceiver
	if account<=0||len(sessionHash)!=32||len(connectionHash)!=32||bytes.Equal(sessionHash,connectionHash)||bytes.Equal(connectionHash,make([]byte,32)){return receiver,presenceOwnerIdentity{},errProspectivePolicy}
	b:=c.Fence.Seed.Binding
	f,e:=lockPresenceReviewIdentity(ctx,tx,account,sessionHash)
	if e!=nil||f.proof.Binding.Scope!=b.Scope||f.proof.Binding.Incarnation!=b.Incarnation{return receiver,f,errProspectivePolicy}
	receiver=quietdelivery.ProspectiveInAppReceiver{Scope:b.Scope,Incarnation:b.Incarnation,DeliveryEpoch:b.DeliveryEpoch,Recipient:account,SessionID:f.proof.SessionID,SessionEpoch:f.proof.Epoch}
	var leaseUntil time.Time
	if e=tx.QueryRow(ctx,`SELECT l.id::text,l.connection_id::text,l.expires_at FROM public.phara_presence_review_leases l JOIN public.phara_presence_review_connection_handles h ON h.lease_id=l.id WHERE h.handle_hash=$1 AND l.account_id=$2 AND l.session_id=$3::uuid AND l.session_epoch=$4 AND l.incarnation=$5::uuid AND l.expires_at>clock_timestamp() FOR SHARE OF l,h`,connectionHash,account,f.proof.SessionID,f.proof.Epoch,b.Incarnation).Scan(&receiver.LeaseID,&receiver.ConnectionID,&leaseUntil);e!=nil{return receiver,f,errProspectivePolicy}
	receiver.ExpiresAt=minTimeProspective(f.expiry,leaseUntil).UnixMilli()
	return receiver,f,nil
}

func(s *Service) admitWorkspaceAlertConnectionReview(parent context.Context,c prospectiveWorkspaceAlertConfig,account int64,sessionHash,connectionHash []byte)(workspaceAlertAdmissionReview,error){
	var out workspaceAlertAdmissionReview
	if s==nil||s.db==nil||!c.valid(){return out,errProspectivePolicy}
	ctx,cancel:=context.WithTimeout(parent,time.Second);defer cancel()
	e:=pgx.BeginFunc(ctx,s.db,func(tx pgx.Tx)error{
		if _,e:=lockProspectiveOwnerDeliveryMap(ctx,tx,c.Fence,account);e!=nil{return e}
		receiver, f,e:=lockWorkspaceAlertReceiverReview(ctx,tx,c,account,sessionHash,connectionHash)
		if e!=nil{return e}
		out.Receiver=receiver
		return presenceReviewIdentityStillCurrent(ctx,tx,f)
	})
	if e!=nil||ctx.Err()!=nil{return workspaceAlertAdmissionReview{},errProspectivePolicy}
	copy(out.sessionHash[:],sessionHash);copy(out.connectionHash[:],connectionHash)
	out.PublicKey=bytes.Clone(c.AlertKey.Public().(ed25519.PublicKey))
	return out,nil
}

// Match exact fresh comment source after serializing against normal space,
// team, task and comment edits. Read the notification row ONLY after the
// comment lock, respecting the ordinary comment mutation ordering.
func(s *Service) lockWorkspaceCommentAlertSourceReview(ctx context.Context,tx pgx.Tx,scope string,event workspaceAlertSourceReview)(quietdelivery.ProspectiveInAppEvent,error){
	var zero quietdelivery.ProspectiveInAppEvent
	if event.Source!="task"||event.Kind!=""||!validWorkspaceAlertSourceReview(event)||s.tasksDisabled{return zero,errProspectivePolicy}
	var space,task,comment int64
	if e:=tx.QueryRow(ctx,`SELECT t.space_id,n.task_id,n.comment_id FROM phara_task_notifications n JOIN phara_tasks t ON t.id=n.task_id WHERE n.id=$1 AND n.account_id=$2 AND n.read_at IS NULL AND n.comment_id IS NOT NULL`,event.NotificationID,event.AccountID).Scan(&space,&task,&comment);e!=nil{return zero,errProspectivePolicy}
	if _,e:=lockLibraryPolicy(ctx,tx,space);e!=nil{return zero,errProspectivePolicy}
	var active bool
	if e:=tx.QueryRow(ctx,`SELECT NOT archived FROM phara_tasks WHERE id=$1 AND space_id=$2 FOR SHARE`,task,space).Scan(&active);e!=nil||!active{return zero,errProspectivePolicy}
	if e:=tx.QueryRow(ctx,`SELECT removed_at IS NULL FROM phara_task_comments WHERE id=$1 AND task_id=$2 FOR SHARE`,comment,task).Scan(&active);e!=nil||!active{return zero,errProspectivePolicy}
	// A re-add rotates actual row ID; equality below prohibits old refs.
	got,e:=lockWorkspaceAlertEvent(ctx,tx,event.AccountID,scope,event.Source,event.NotificationID,s.tasksDisabled)
	if e!=nil||got.CreatedAtMicros!=event.CreatedAt.UnixMicro(){return zero,errProspectivePolicy}
	if e=tx.QueryRow(ctx,`SELECT EXISTS(SELECT 1 FROM phara_task_notifications n JOIN phara_task_comment_mentions m ON m.comment_id=n.comment_id AND m.account_id=n.account_id WHERE n.id=$1 AND n.account_id=$2 AND n.task_id=$3 AND n.comment_id=$4 AND n.read_at IS NULL)`,event.NotificationID,event.AccountID,task,comment).Scan(&active);e!=nil||!active{return zero,errProspectivePolicy}
	return got,nil
}

// The one write capability is private to the independently authenticated,
// admitted same-origin transport. The callback must honor cancellation and
// the supplied write deadline, never queue for later or multiplex a recipient.
// Success means only that this transport returned from its write, not receipt.
type workspaceAlertWriteReview func(context.Context,workspaceAlertReviewEnvelope)error

// Reservation and final write are deliberately separate private boundaries;
// a fixture can mutate real DB state between them without replacing either
// authority check. The in-memory reservation capability is also one-use.
type workspaceAlertReservedReview struct{
	permit quietdelivery.ProspectiveInAppPermit
	receiver quietdelivery.ProspectiveInAppReceiver
	signature []byte
	consumed atomic.Bool
}
func(s *Service) reserveWorkspaceCommentDispatchReview(parent context.Context,c prospectiveWorkspaceAlertConfig,a workspaceAlertAdmissionReview,event workspaceAlertSourceReview)(*workspaceAlertReservedReview,error){
	if s==nil||s.db==nil||!c.valid()||!validWorkspaceAlertSourceReview(event)||event.AccountID!=a.Receiver.Recipient||!bytes.Equal(a.PublicKey,c.AlertKey.Public().(ed25519.PublicKey)){return nil,errProspectivePolicy}
	p,receiver,sig,e:=s.reserveProspectiveWorkspaceAlertReview(parent,c,event.AccountID,a.sessionHash[:],a.connectionHash[:],event.Source,event.NotificationID)
	if e!=nil||receiver!=a.Receiver||p.Event.CreatedAtMicros!=event.CreatedAt.UnixMicro(){return nil,errProspectivePolicy}
	return &workspaceAlertReservedReview{permit:p,receiver:receiver,signature:bytes.Clone(sig)},nil
}
func(s *Service) dispatchWorkspaceCommentAlertReview(parent context.Context,c prospectiveWorkspaceAlertConfig,a workspaceAlertAdmissionReview,event workspaceAlertSourceReview,write workspaceAlertWriteReview)error{
	if write==nil{return errProspectivePolicy}
	// Durable committed reservation precedes any possible write.
	reserved,e:=s.reserveWorkspaceCommentDispatchReview(parent,c,a,event);if e!=nil{return e}
	return s.finishWorkspaceCommentDispatchReview(parent,c,a,event,reserved,write)
}
func(s *Service) finishWorkspaceCommentDispatchReview(parent context.Context,c prospectiveWorkspaceAlertConfig,a workspaceAlertAdmissionReview,event workspaceAlertSourceReview,reserved *workspaceAlertReservedReview,write workspaceAlertWriteReview)error{
	if reserved==nil||!reserved.consumed.CompareAndSwap(false,true)||s==nil||s.db==nil||!c.valid()||write==nil||!validWorkspaceAlertSourceReview(event)||event.AccountID!=a.Receiver.Recipient||!bytes.Equal(a.PublicKey,c.AlertKey.Public().(ed25519.PublicKey)){return errProspectivePolicy}
	p,receiver,sig:=reserved.permit,reserved.receiver,reserved.signature
	if receiver!=a.Receiver||p.Event.CreatedAtMicros!=event.CreatedAt.UnixMicro()||p.Event.NotificationID!=event.NotificationID||p.Event.Recipient!=event.AccountID||p.Event.Source!=event.Source{return errProspectivePolicy}
	digest,e:=quietdelivery.ProspectiveInAppPermitDigest(p);if e!=nil{return e}
	raw,e:=quietdelivery.ProspectiveInAppPermitBytes(p);if e!=nil{return e}
	env:=workspaceAlertEnvelopeReview(raw,sig)
	ctx,cancel:=context.WithDeadline(parent,time.UnixMilli(p.ExpiresAt));defer cancel()
	return pgx.BeginFunc(ctx,s.db,func(tx pgx.Tx)error{
		b:=c.Fence.Seed.Binding
		generation,e:=lockProspectiveOwnerDeliveryMap(ctx,tx,c.Fence,event.AccountID);if e!=nil{return e}
		policy,e:=lockProspectivePolicyCurrent(ctx,tx,b.Scope,b.Incarnation,b.DeliveryEpoch,event.AccountID)
		if e!=nil||generation!=policy.RecipientGeneration||p.RecipientGeneration!=generation||p.GlobalGeneration!=policy.GlobalGeneration||p.GlobalDigest!=hex.EncodeToString(policy.GlobalDigest[:])||p.RecipientDigest!=hex.EncodeToString(policy.RecipientDigest[:]){return errProspectivePolicy}
		actual,f,e:=lockWorkspaceAlertReceiverReview(ctx,tx,c,event.AccountID,a.sessionHash[:],a.connectionHash[:])
		if e!=nil||actual!=receiver{return errProspectivePolicy}
		actualEvent,e:=s.lockWorkspaceAlertSourceReview(ctx,tx,b.Scope,event)
		if e!=nil||actualEvent!=p.Event{return errProspectivePolicy}
		var reservation []byte
		if e=tx.QueryRow(ctx,`SELECT permit_binding_sha256 FROM public.phara_quiet_prospective_permit_epochs WHERE dispatch_id=$1::uuid AND server_scope=$2::uuid AND presence_incarnation=$3::uuid AND delivery_epoch=$4::uuid AND surface='in-app' AND issued_at=$5 AND expires_at=$6 FOR SHARE`,p.DispatchID,b.Scope,b.Incarnation,b.DeliveryEpoch,time.UnixMilli(p.ObservedAt),time.UnixMilli(p.ExpiresAt)).Scan(&reservation);e!=nil||!bytes.Equal(reservation,digest[:]){return errProspectivePolicy}
		if e=tx.QueryRow(ctx,`SELECT clock_timestamp()`).Scan(&policy.ObservedAt);e!=nil{return e}
		if !quietdelivery.VerifyProspectiveInAppPermit(a.PublicKey,policy.ObservedAt,p,sig,actualEvent,actual){return errProspectivePolicy}
		allowed,e:=policy.permitsOptional(time.UnixMilli(p.ExpiresAt));if e!=nil||!allowed||presenceReviewIdentityStillCurrent(ctx,tx,f)!=nil{return errProspectivePolicy}
		// Locks held across a single bounded transport write. A policy change
		// after this boundary may still precede DOM insertion; the signed
		// expiry limits in-flight work, not cross-machine atomicity.
		writeCtx,stop:=context.WithTimeout(ctx,250*time.Millisecond);defer stop()
		if writeCtx.Err()!=nil{return errProspectivePolicy}
		if e=write(writeCtx,env);e!=nil{return e}
		return writeCtx.Err()
	})
}
