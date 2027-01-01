package quietdelivery

import (
    "crypto/ed25519"
    "encoding/hex"
    "testing"
    "time"

    "phara/internal/platform"
)
func TestProspectiveMentionPermitBindsExactNarrowedSourceAndReceiver(t *testing.T){
    now:=time.UnixMilli(1800000000000)
    source:=ProspectiveMentionSource{Scope:platform.RandomID(),Incarnation:platform.RandomID(),Channel:platform.RandomID(),Message:platform.RandomID(),Dispatch:platform.RandomID(),ClaimLease:platform.RandomID(),MessageVersion:1,Sender:5,Recipient:8,Membership:13,OriginalReasons:3,Reasons:1,CreatedAtMicros:now.Add(-time.Millisecond).UnixMicro(),ClaimUntilMicros:now.Add(time.Second).UnixMicro()}
    w:=RingReceiverV2OwnerProof{Scope:source.Scope,Incarnation:source.Incarnation,DeliveryEpoch:platform.RandomID(),Connection:platform.RandomID(),Challenge:platform.RandomID(),Recipient:source.Recipient,SessionID:platform.RandomID(),SessionEpoch:1,DeviceLease:platform.RandomID(),ObservedAt:now.UnixMilli(),ExpiresAt:now.Add(time.Second).UnixMilli()}
    receiver,_:=ReceiverProofDigest(w)
    p:=ProspectiveMentionPermit{Source:source,Authority:ProspectiveRingPermit{Scope:source.Scope,Incarnation:source.Incarnation,DeliveryEpoch:w.DeliveryEpoch,DispatchID:source.Dispatch,Recipient:source.Recipient,SessionID:w.SessionID,SessionEpoch:1,ReceiverDigest:receiver,GlobalDigest:hex.EncodeToString(makeDigest(1)),RecipientDigest:hex.EncodeToString(makeDigest(2)),GlobalGeneration:3,RecipientGeneration:4,ObservedAt:now.UnixMilli(),ExpiresAt:now.Add(600*time.Millisecond).UnixMilli()}}
    pub,key,e:=ed25519.GenerateKey(nil);if e!=nil{t.Fatal(e)};raw,_:=ProspectiveMentionPermitBytes(p);sig:=ed25519.Sign(key,raw)
    if !VerifyProspectiveMentionPermit(pub,now,p,sig,w,source){t.Fatal("valid narrowed permit denied")}
    deny:=func(candidate ProspectiveMentionSource,receiver RingReceiverV2OwnerProof){t.Helper();if VerifyProspectiveMentionPermit(pub,now,p,sig,receiver,candidate){t.Fatal("source/receiver substitution accepted")}}
    v:=source;v.Reasons=3;deny(v,w);v=source;v.Membership++;deny(v,w);v=source;v.Message=platform.RandomID();deny(v,w);v=source;v.ClaimLease=platform.RandomID();deny(v,w);v=source;v.Recipient++;deny(v,w);v=source;v.CreatedAtMicros++;deny(v,w)
    changed:=w;changed.Connection=platform.RandomID();deny(source,changed);changed=w;changed.SessionEpoch++;deny(source,changed)
    v=source;v.Reasons=4;if v.ValidAt(now){t.Fatal("reason expansion accepted")}
    if VerifyProspectiveRingPermit(pub,now,p.Authority,sig,w,source.Dispatch){t.Fatal("mention signature accepted as ring")}
    ringRaw,_:=ProspectiveRingPermitBytes(p.Authority);if VerifyProspectiveMentionPermit(pub,now,p,ed25519.Sign(key,ringRaw),w,source){t.Fatal("ring signature accepted as mention")}
    if VerifyProspectiveMentionPermit(pub,now.Add(time.Second),p,sig,w,source){t.Fatal("expired permit accepted")}
    digest,_:=ProspectiveMentionPermitDigest(p);n:=platform.RandomID();r:=ProspectiveMentionRevalidation{Nonce:n,PermitDigest:hex.EncodeToString(digest[:]),ObservedAt:now.UnixMilli(),ExpiresAt:now.Add(200*time.Millisecond).UnixMilli()};rr,_:=ProspectiveMentionRevalidationBytes(r);rs:=ed25519.Sign(key,rr)
    if !VerifyProspectiveMentionRevalidation(pub,now,p,n,r,rs)||VerifyProspectiveMentionRevalidation(pub,now,p,platform.RandomID(),r,rs){t.Fatal("final revalidation not nonce-bound")}
    if VerifyProspectiveMentionRevalidation(pub,now.Add(201*time.Millisecond),p,n,r,rs){t.Fatal("expired confirmation accepted")}
}
func makeDigest(value byte)[]byte{v:=make([]byte,32);v[0]=value;return v}
