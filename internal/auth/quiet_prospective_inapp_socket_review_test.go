package auth

import (
	"crypto/ed25519"
	"encoding/base64"
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"phara/internal/platform"
	"phara/internal/quietdelivery"
)

func TestWorkspaceAlertSocketExactPendingAckReview(t *testing.T){
	proof:=workspaceAlertSocketAttemptProofReview{SocketID:platform.RandomID(),Challenge:platform.RandomID(),Nonce:platform.RandomID(),DispatchID:platform.RandomID(),PermitDigest:strings.Repeat("a",64),ReceiverDigest:strings.Repeat("b",64),ExpiresAt:time.Now().Add(time.Second).UnixMilli()}
	connection:=platform.RandomID()
	good:=workspaceAlertSocketAckReview{Type:"workspace.alert.dom-inserted.v1",SocketID:proof.SocketID,Challenge:proof.Challenge,Nonce:proof.Nonce,DispatchID:proof.DispatchID,PermitDigest:proof.PermitDigest,ConnectionID:connection}
	for _,mutate:=range []func(*workspaceAlertSocketAckReview){
		func(a *workspaceAlertSocketAckReview){a.SocketID=platform.RandomID()},
		func(a *workspaceAlertSocketAckReview){a.Challenge=platform.RandomID()},
		func(a *workspaceAlertSocketAckReview){a.Nonce=platform.RandomID()},
		func(a *workspaceAlertSocketAckReview){a.DispatchID=platform.RandomID()},
		func(a *workspaceAlertSocketAckReview){a.PermitDigest=strings.Repeat("c",64)},
		func(a *workspaceAlertSocketAckReview){a.ConnectionID=platform.RandomID()},
		func(a *workspaceAlertSocketAckReview){a.Type="read"},
	}{
		p:=workspaceAlertPendingReview{Proof:proof,ConnectionID:connection}
		changed:=good;mutate(&changed)
		if p.consume(time.Now(),changed)||p.consume(time.Now(),good){t.Fatal("mismatch or fallback accepted")}
	}
	p:=workspaceAlertPendingReview{Proof:proof,ConnectionID:connection}
	if !p.consume(time.Now(),good)||p.consume(time.Now(),good){t.Fatal("exact pending replay boundary")}
	p=workspaceAlertPendingReview{Proof:proof,ConnectionID:connection}
	if p.consume(time.UnixMilli(proof.ExpiresAt),good){t.Fatal("expired ACK accepted")}
}

// Real TCP WebSocket framing and same connection pending ACK; deliberately
// synthetic owner receiver and source, not a paired authenticated PG proof.
func TestWorkspaceAlertSocketActualChallengeAckReview(t *testing.T){
	for _,wrong:=range []bool{false,true}{
		key:=ed25519.NewKeyFromSeed(make([]byte,32))
		scope:=platform.RandomID()
		result:=make(chan error,1)
		srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
			conn,e:=(&websocket.Upgrader{}).Upgrade(w,r,nil);if e!=nil{result<-e;return};defer conn.Close();conn.SetReadLimit(4096)
			deadline:=time.Now().Add(workspaceAlertSocketTTLReview)
			challenge,_,e:=workspaceAlertSocketChallengeStartReview(conn,deadline,scope,7);if e!=nil{result<-e;return}
			now:=time.Now()
			receiver:=quietdelivery.ProspectiveInAppReceiver{Scope:scope,Incarnation:platform.RandomID(),DeliveryEpoch:platform.RandomID(),Recipient:7,SessionID:platform.RandomID(),SessionEpoch:1,LeaseID:platform.RandomID(),ConnectionID:platform.RandomID(),ExpiresAt:deadline.UnixMilli()}
			admission:=workspaceAlertSocketAdmissionProofReview{SocketID:challenge.SocketID,Challenge:challenge.Challenge,Receiver:receiver,ExpiresAt:deadline.UnixMilli()}
			body,sig,e:=workspaceAlertSignedReview(key,workspaceAlertAdmissionDomainReview,admission);if e!=nil{result<-e;return}
			if e=workspaceAlertSocketWriteReview(conn,deadline,workspaceAlertSignedFrameReview{Type:"workspace.alert.admitted.v1",Proof:body,Signature:sig});e!=nil{result<-e;return}
			event:=quietdelivery.ProspectiveInAppEvent{Scope:scope,Recipient:7,Source:"task",NotificationID:4,CreatedAtMicros:now.UnixMicro()}
			p,e:=quietdelivery.NewProspectiveInAppPermit(event,receiver,[32]byte{1},[32]byte{2},1,1,now,minTimeProspective(deadline,now.Add(time.Second)))
			if e!=nil{result<-e;return}
			raw,e:=quietdelivery.ProspectiveInAppPermitBytes(p);if e!=nil{result<-e;return}
			env:=workspaceAlertEnvelopeReview(raw,ed25519.Sign(key,raw))
			frame,proof,e:=workspaceAlertSocketAttemptFrameReview(key,challenge,receiver,admission.ExpiresAt,env)
			if e!=nil{result<-e;return}
			if e=workspaceAlertSocketWriteReview(conn,deadline,frame);e!=nil{result<-e;return}
			pending:=workspaceAlertPendingReview{Proof:proof,ConnectionID:receiver.ConnectionID}
			ack,e:=pending.receive(conn)
			if e==nil&&pending.consume(time.Now(),ack){e=errProspectivePolicy}
			result<-e
		}))
		conn,_,e:=websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL,"http"),nil)
		if e!=nil{srv.Close();t.Fatal(e)}
		_ =conn.SetReadDeadline(time.Now().Add(4*time.Second))
		var challenge workspaceAlertSocketChallengeReview
		if e=conn.ReadJSON(&challenge);e!=nil{t.Fatal(e)}
		handle,_:=newToken()
		echo:=workspaceAlertSocketEchoReview{Type:"workspace.alert.echo.v1",SocketID:challenge.SocketID,Challenge:challenge.Challenge,Scope:scope,Account:7,Handle:handle}
		if e=conn.WriteJSON(echo);e!=nil{t.Fatal(e)}
		var admissionFrame workspaceAlertSignedFrameReview
		if e=conn.ReadJSON(&admissionFrame);e!=nil{t.Fatal(e)}
		var admission workspaceAlertSocketAdmissionProofReview
		body,e:=base64.StdEncoding.Strict().DecodeString(admissionFrame.Proof);if e!=nil{t.Fatal(e)}
		sig,e:=base64.StdEncoding.Strict().DecodeString(admissionFrame.Signature)
		if e!=nil||!ed25519.Verify(key.Public().(ed25519.PublicKey),body,sig)||!bytes.HasPrefix(body,[]byte(workspaceAlertAdmissionDomainReview))||!platform.DecodeStrictJSON(bytes.TrimPrefix(body,[]byte(workspaceAlertAdmissionDomainReview)),&admission)||admission.SocketID!=challenge.SocketID||admission.Challenge!=challenge.Challenge{t.Fatal("bad signed admission",e)}
		var frame workspaceAlertSocketAttemptReview
		if e=conn.ReadJSON(&frame);e!=nil{t.Fatal(e)}
		connection:=admission.Receiver.ConnectionID
		// In the actual browser this proof and permit are independently
		// verified with WebCrypto before the DOM insertion and receipt.
		raw,e:=decodeWorkspaceAlertAttemptProofFixture(frame.Proof)
		if e!=nil{t.Fatal(e)}
		ack:=workspaceAlertSocketAckReview{Type:"workspace.alert.dom-inserted.v1",SocketID:raw.SocketID,Challenge:raw.Challenge,Nonce:raw.Nonce,DispatchID:raw.DispatchID,PermitDigest:raw.PermitDigest,ConnectionID:connection}
		if wrong{ack.Nonce=platform.RandomID()}
		if e=conn.WriteJSON(ack);e!=nil{t.Fatal(e)}
		select{case e=<-result:if (e!=nil)!=wrong{t.Fatal("socket pending acceptance mismatch",e)};case <-time.After(5*time.Second):t.Fatal("socket timeout")}
		conn.Close();srv.Close()
	}
}

func decodeWorkspaceAlertAttemptProofFixture(value string)(workspaceAlertSocketAttemptProofReview,error){
	var p workspaceAlertSocketAttemptProofReview
	raw,e:=base64.StdEncoding.Strict().DecodeString(value)
	if e!=nil||!bytes.HasPrefix(raw,[]byte(workspaceAlertAttemptDomainReview))||!platform.DecodeStrictJSON(bytes.TrimPrefix(raw,[]byte(workspaceAlertAttemptDomainReview)),&p){return p,errProspectivePolicy}
	return p,nil
}
