package auth

// Review-only foreground socket protocol. No route registration, no ordinary
// socket changes, no persistent receipt. Exactly one admitted attempt per
// socket; ACK is transient evidence of the matching browser-reported insertion.
import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"phara/internal/platform"
	"phara/internal/quietdelivery"
)

const workspaceAlertAdmissionDomainReview = "phara-workspace-alert-socket-admission-v1\x00"
const workspaceAlertAttemptDomainReview = "phara-workspace-alert-socket-attempt-v1\x00"
const workspaceAlertSocketTTLReview = 2*time.Second // challenge/echo/signing deadline
const workspaceAlertAdmittedTTLReview = 15*time.Second // one foreground admitted slot

type workspaceAlertSocketChallengeReview struct{
	Type string `json:"type"`
	SocketID string `json:"socketId"`
	Challenge string `json:"challenge"`
	ExpiresAt int64 `json:"expiresAt"`
}
type workspaceAlertSocketEchoReview struct{
	Type string `json:"type"`
	SocketID string `json:"socketId"`
	Challenge string `json:"challenge"`
	Scope string `json:"scope"`
	Account int64 `json:"accountId"`
	Handle string `json:"handle"`
}
type workspaceAlertSocketAdmissionProofReview struct{
	SocketID,Challenge string
	Receiver quietdelivery.ProspectiveInAppReceiver
	ExpiresAt int64
}
type workspaceAlertSignedFrameReview struct{
	Type string `json:"type"`
	Proof string `json:"proof"`
	Signature string `json:"signature"`
}
type workspaceAlertSocketAttemptProofReview struct{
	SocketID,Challenge,Nonce,DispatchID,PermitDigest,ReceiverDigest string
	ExpiresAt int64
}
type workspaceAlertSocketAttemptReview struct{
	Type string `json:"type"`
	Proof string `json:"proof"`
	Signature string `json:"signature"`
	Envelope workspaceAlertReviewEnvelope `json:"envelope"`
}
type workspaceAlertSocketAckReview struct{
	Type string `json:"type"`
	SocketID string `json:"socketId"`
	Challenge string `json:"challenge"`
	Nonce string `json:"nonce"`
	DispatchID string `json:"dispatchId"`
	PermitDigest string `json:"permitDigest"`
	ConnectionID string `json:"connectionId"`
}

func workspaceAlertSignedReview(key ed25519.PrivateKey,domain string,proof any)(string,string,error){
	if len(key)!=ed25519.PrivateKeySize||!bytes.Equal(key,ed25519.NewKeyFromSeed(key.Seed())){return "","",errProspectivePolicy}
	body,e:=json.Marshal(proof);if e!=nil{return "","",e}
	raw:=append([]byte(domain),body...)
	return base64.StdEncoding.EncodeToString(raw),base64.StdEncoding.EncodeToString(ed25519.Sign(key,raw)),nil
}
func workspaceAlertSocketReadReview(conn *websocket.Conn,deadline time.Time,target any)error{
	if conn==nil||!deadline.After(time.Now())||conn.SetReadDeadline(deadline)!=nil{return errProspectivePolicy}
	kind,raw,e:=conn.ReadMessage()
	if e!=nil||kind!=websocket.TextMessage||len(raw)>4096||!platform.DecodeStrictJSON(raw,target){return errProspectivePolicy}
	canonical,e:=json.Marshal(target)
	if e!=nil||!bytes.Equal(bytes.TrimSpace(raw),canonical){return errProspectivePolicy}
	return nil
}
func workspaceAlertSocketWriteReview(conn *websocket.Conn,deadline time.Time,frame any)error{
	if conn==nil||!deadline.After(time.Now())||conn.SetWriteDeadline(deadline)!=nil{return errProspectivePolicy}
	return conn.WriteJSON(frame)
}
func workspaceAlertSocketChallengeStartReview(conn *websocket.Conn,deadline time.Time,scope string,account int64)(workspaceAlertSocketChallengeReview,workspaceAlertSocketEchoReview,error){
	c:=workspaceAlertSocketChallengeReview{Type:"workspace.alert.challenge.v1",SocketID:platform.RandomID(),Challenge:platform.RandomID(),ExpiresAt:deadline.UnixMilli()}
	var echo workspaceAlertSocketEchoReview
	if e:=workspaceAlertSocketWriteReview(conn,deadline,c);e!=nil{return c,echo,e}
	if e:=workspaceAlertSocketReadReview(conn,deadline,&echo);e!=nil{return c,echo,e}
	handle,e:=base64.RawURLEncoding.Strict().DecodeString(echo.Handle)
	if e!=nil||len(handle)!=32||base64.RawURLEncoding.EncodeToString(handle)!=echo.Handle||echo.Type!="workspace.alert.echo.v1"||echo.SocketID!=c.SocketID||echo.Challenge!=c.Challenge||echo.Scope!=scope||echo.Account!=account{return c,workspaceAlertSocketEchoReview{},errProspectivePolicy}
	return c,echo,nil
}

// The signed frame binds the immutable permit bytes and actual receiver proof
// to this socket's independent server challenge and fresh one-use nonce.
func workspaceAlertSocketAttemptFrameReview(key ed25519.PrivateKey,c workspaceAlertSocketChallengeReview,r quietdelivery.ProspectiveInAppReceiver,admittedUntil int64,env workspaceAlertReviewEnvelope)(workspaceAlertSocketAttemptReview,workspaceAlertSocketAttemptProofReview,error){
	var p quietdelivery.ProspectiveInAppPermit
	var zero workspaceAlertSocketAttemptReview;var z workspaceAlertSocketAttemptProofReview
	if len(key)!=ed25519.PrivateKeySize||!platform.ValidID(c.SocketID)||!platform.ValidID(c.Challenge)||c.SocketID==c.Challenge||admittedUntil<=time.Now().UnixMilli()||admittedUntil>r.ExpiresAt{return zero,z,errProspectivePolicy}
	raw,e:=base64.StdEncoding.Strict().DecodeString(env.Permit)
	if e!=nil||base64.StdEncoding.EncodeToString(raw)!=env.Permit||!bytes.HasPrefix(raw,[]byte("phara-prospective-workspace-in-app-permit-v1\x00"))||!platform.DecodeStrictJSON(bytes.TrimPrefix(raw,[]byte("phara-prospective-workspace-in-app-permit-v1\x00")),&p){return zero,z,errProspectivePolicy}
	canonical,e:=quietdelivery.ProspectiveInAppPermitBytes(p)
	sig,se:=base64.StdEncoding.Strict().DecodeString(env.Signature)
	if e!=nil||se!=nil||!bytes.Equal(raw,canonical)||!quietdelivery.VerifyProspectiveInAppPermit(key.Public().(ed25519.PublicKey),time.Now(),p,sig,p.Event,r)||p.ExpiresAt>admittedUntil{return zero,z,errProspectivePolicy}
	d:=sha256.Sum256(raw)
	proof:=workspaceAlertSocketAttemptProofReview{SocketID:c.SocketID,Challenge:c.Challenge,Nonce:platform.RandomID(),DispatchID:p.DispatchID,PermitDigest:hex.EncodeToString(d[:]),ReceiverDigest:p.ReceiverDigest,ExpiresAt:p.ExpiresAt}
	body,signature,e:=workspaceAlertSignedReview(key,workspaceAlertAttemptDomainReview,proof)
	if e!=nil{return zero,z,e}
	return workspaceAlertSocketAttemptReview{Type:"workspace.alert.attempt.v1",Proof:body,Signature:signature,Envelope:env},proof,nil
}

type workspaceAlertPendingReview struct{
	Proof workspaceAlertSocketAttemptProofReview
	ConnectionID string
	consumed bool
}
func(p *workspaceAlertPendingReview) consume(now time.Time,ack workspaceAlertSocketAckReview)bool{
	if p==nil||p.consumed{return false}
	p.consumed=true // any response burns the only pending attempt
	v:=p.Proof
	return now.UnixMilli()<v.ExpiresAt&&ack==(workspaceAlertSocketAckReview{Type:"workspace.alert.dom-inserted.v1",SocketID:v.SocketID,Challenge:v.Challenge,Nonce:v.Nonce,DispatchID:v.DispatchID,PermitDigest:v.PermitDigest,ConnectionID:p.ConnectionID})
}
func(p *workspaceAlertPendingReview) receive(conn *websocket.Conn)(workspaceAlertSocketAckReview,error){
	var ack workspaceAlertSocketAckReview
	if p==nil||p.consumed{return ack,errProspectivePolicy}
	if e:=workspaceAlertSocketReadReview(conn,time.UnixMilli(p.Proof.ExpiresAt),&ack);e!=nil{p.consumed=true;return workspaceAlertSocketAckReview{},errProspectivePolicy}
	if !p.consume(time.Now(),ack){return workspaceAlertSocketAckReview{},errProspectivePolicy}
	return ack,nil
}

// Private one-shot broker composition. The factory is deliberately never
// registered in ordinary startup. Slot is reserved before upgrading and
// armed only after independently authenticated admission.
type workspaceAlertDispatchReview func(context.Context,prospectiveWorkspaceAlertConfig,workspaceAlertAdmissionReview,workspaceAlertSourceReview,workspaceAlertWriteReview)error
func(s *Service) workspaceAlertSocketHandlerReview(c prospectiveWorkspaceAlertConfig,broker *workspaceAlertBrokerReview,verified func(workspaceAlertSocketAckReview))http.Handler{
	return s.workspaceAlertSocketHandlerWithDispatchReview(c,broker,verified,s.dispatchWorkspaceCommentAlertReview)
}
// Private fixture composition may insert actual state mutations between the
// two existing authority boundaries. Ordinary review factory always uses
// the exact real dispatch above, no request-selectable override.
func(s *Service) workspaceAlertSocketHandlerWithDispatchReview(c prospectiveWorkspaceAlertConfig,broker *workspaceAlertBrokerReview,verified func(workspaceAlertSocketAckReview),dispatch workspaceAlertDispatchReview)http.Handler{
	return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		if s==nil||s.db==nil||!c.valid()||broker==nil||broker!=s.workspaceAlertReviewBroker||dispatch==nil||r.Method!=http.MethodGet||r.URL.RawQuery!=""||r.URL.ForceQuery||len(r.Header.Values("Origin"))!=1||r.Header.Get("Origin")!=s.origin{
			http.Error(w,"unavailable",http.StatusForbidden);return
		}
		account,ok:=s.requireAccount(w,r);if !ok{return}
		slot:=broker.reserve(account.ID);if slot==nil{http.Error(w,"unavailable",http.StatusTooManyRequests);return};defer broker.release(slot)
		token:=s.cookieToken(r,"phara_session");if token==""{return}
		upgrader:=websocket.Upgrader{HandshakeTimeout:time.Second,ReadBufferSize:2048,WriteBufferSize:4096,EnableCompression:false,CheckOrigin:func(req *http.Request)bool{return len(req.Header.Values("Origin"))==1&&req.Header.Get("Origin")==s.origin}}
		conn,e:=upgrader.Upgrade(w,r,nil);if e!=nil{return};defer conn.Close();conn.SetReadLimit(4096)
		ctx,cancel:=context.WithTimeout(r.Context(),workspaceAlertAdmittedTTLReview);defer cancel()
		stopSlot:=context.AfterFunc(slot.ctx,cancel);defer stopSlot()
		deadline,_:=ctx.Deadline()
		handshake,stopHandshake:=context.WithTimeout(ctx,workspaceAlertSocketTTLReview);defer stopHandshake()
		challengeDeadline,_:=handshake.Deadline()
		challenge,echo,e:=workspaceAlertSocketChallengeStartReview(conn,challengeDeadline,c.Fence.Seed.Binding.Scope,account.ID);if e!=nil{return}
		admission,e:=s.admitWorkspaceAlertConnectionReview(handshake,c,account.ID,hashToken(token),hashToken(echo.Handle));if e!=nil{return}
		if admission.Receiver.Scope!=echo.Scope||admission.Receiver.Recipient!=echo.Account{return}
		until:=minTimeProspective(deadline,time.UnixMilli(admission.Receiver.ExpiresAt))
		proof:=workspaceAlertSocketAdmissionProofReview{SocketID:challenge.SocketID,Challenge:challenge.Challenge,Receiver:admission.Receiver,ExpiresAt:until.UnixMilli()}
		body,sig,e:=workspaceAlertSignedReview(c.AlertKey,workspaceAlertAdmissionDomainReview,proof);if e!=nil{return}
		if e=workspaceAlertSocketWriteReview(conn,minTimeProspective(until,challengeDeadline),workspaceAlertSignedFrameReview{Type:"workspace.alert.admitted.v1",Proof:body,Signature:sig});e!=nil{return}
		// Only events produced after this actual admission may enter its slot.
		stopHandshake()
		if !broker.arm(slot,admission.Receiver,proof.ExpiresAt){return}
		// One reader owns the connection after admission. Early input/close
		// cancels the idle broker slot; any actual ACK has one bounded mailbox.
		var writeArmed atomic.Bool
		acks:=make(chan workspaceAlertSocketAckReview,1)
		go func(){
			var a workspaceAlertSocketAckReview
			if workspaceAlertSocketReadReview(conn,until,&a)!=nil||!writeArmed.Load(){cancel();return}
			acks<-a
		}()
		event,e:=broker.take(ctx,slot);if e!=nil||event.AccountID!=account.ID{return}
		var pending *workspaceAlertPendingReview
		e=dispatch(ctx,c,admission,event,func(writeCtx context.Context,env workspaceAlertReviewEnvelope)error{
			frame,p,e:=workspaceAlertSocketAttemptFrameReview(c.AlertKey,challenge,admission.Receiver,proof.ExpiresAt,env);if e!=nil||pending!=nil||p.ExpiresAt>proof.ExpiresAt{return errProspectivePolicy}
			// Burn one pending attempt before write; uncertain writes do not retry.
			pending=&workspaceAlertPendingReview{Proof:p,ConnectionID:admission.Receiver.ConnectionID}
			d,ok:=writeCtx.Deadline();if !ok{return errProspectivePolicy}
			writeArmed.Store(true)
			return workspaceAlertSocketWriteReview(conn,d,frame)
		})
		if e!=nil||pending==nil{return}
		ackCtx,stop:=context.WithDeadline(ctx,time.UnixMilli(pending.Proof.ExpiresAt));defer stop()
		var ack workspaceAlertSocketAckReview
		select{case <-ackCtx.Done():return;case ack=<-acks:}
		if ackCtx.Err()!=nil||!pending.consume(time.Now(),ack){return}
		// ACK is a transient same-socket assertion only. If cookie/lease/epoch
		// ceased to be current before acceptance, discard it. Never fabricate
		// durable confirmation or label the reservation as delivered.
		current,e:=s.admitWorkspaceAlertConnectionReview(ackCtx,c,account.ID,admission.sessionHash[:],admission.connectionHash[:])
		if e!=nil||current.Receiver!=admission.Receiver||ackCtx.Err()!=nil{return}
		if verified!=nil{verified(ack)}
	})
}
