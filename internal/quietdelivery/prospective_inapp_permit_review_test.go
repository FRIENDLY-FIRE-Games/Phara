package quietdelivery

import (
    "crypto/ed25519"
    "crypto/rand"
    "testing"
    "time"

    "phara/internal/platform"
)

func TestProspectiveInAppPermitExactFreshEventAndReceiver(t *testing.T){
    now:=time.UnixMilli(1800000000000)
    event:=ProspectiveInAppEvent{Scope:platform.RandomID(),Recipient:7,Source:"task",NotificationID:11,CreatedAtMicros:now.Add(-100*time.Millisecond).UnixMicro()}
    r:=ProspectiveInAppReceiver{Scope:event.Scope,Incarnation:platform.RandomID(),DeliveryEpoch:platform.RandomID(),Recipient:event.Recipient,SessionID:platform.RandomID(),SessionEpoch:2,LeaseID:platform.RandomID(),ConnectionID:platform.RandomID(),ExpiresAt:now.Add(600*time.Millisecond).UnixMilli()}
    p,e:=NewProspectiveInAppPermit(event,r,[32]byte{1},[32]byte{2},3,4,now,now.Add(500*time.Millisecond));if e!=nil{t.Fatal(e)}
    pub,key,e:=ed25519.GenerateKey(rand.Reader);if e!=nil{t.Fatal(e)}
    raw,e:=ProspectiveInAppPermitBytes(p);if e!=nil{t.Fatal(e)};sig:=ed25519.Sign(key,raw)
    if !VerifyProspectiveInAppPermit(pub,now,p,sig,event,r){t.Fatal("valid exact owner signature denied")}
    deny:=func(candidate ProspectiveInAppPermit,ev ProspectiveInAppEvent,receiver ProspectiveInAppReceiver,at time.Time){t.Helper();if VerifyProspectiveInAppPermit(pub,at,candidate,sig,ev,receiver){t.Fatal("invalid event, receiver, policy or expiry accepted")}}
    changed:=event;changed.Recipient++;deny(p,changed,r,now)
    changed=event;changed.Source="document";deny(p,changed,r,now)
    changed=event;changed.NotificationID++;deny(p,changed,r,now)
    changed=event;changed.CreatedAtMicros++;deny(p,changed,r,now)
    other:=r;other.SessionID=platform.RandomID();deny(p,event,other,now)
    other=r;other.SessionEpoch++;deny(p,event,other,now)
    other=r;other.ConnectionID=platform.RandomID();deny(p,event,other,now)
    other=r;other.LeaseID=platform.RandomID();deny(p,event,other,now)
    other=r;other.DeliveryEpoch=platform.RandomID();deny(p,event,other,now)
    mutated:=p;mutated.RecipientGeneration++;deny(mutated,event,r,now)
    mutated=p;mutated.GlobalDigest=p.RecipientDigest;deny(mutated,event,r,now)
    deny(p,event,r,now.Add(-time.Millisecond));deny(p,event,r,now.Add(500*time.Millisecond))
    forged:=ed25519.Sign(key,[]byte("phara-prospective-incoming-ring-permit-v1\x00"));if VerifyProspectiveInAppPermit(pub,now,p,forged,event,r){t.Fatal("cross-surface signature accepted")}
    for _,until:=range []time.Time{now,now.Add(601*time.Millisecond),now.Add(2*time.Second)}{if _,e=NewProspectiveInAppPermit(event,r,[32]byte{1},[32]byte{2},3,4,now,until);e==nil{t.Fatal("invalid expiry accepted")}}
    old:=event;old.CreatedAtMicros=now.Add(-3*time.Second).UnixMicro();if _,e=NewProspectiveInAppPermit(old,r,[32]byte{1},[32]byte{2},3,4,now,now.Add(100*time.Millisecond));e==nil{t.Fatal("old notification replay accepted")}
    future:=event;future.CreatedAtMicros=now.Add(time.Second).UnixMicro();if _,e=NewProspectiveInAppPermit(future,r,[32]byte{1},[32]byte{2},3,4,now,now.Add(100*time.Millisecond));e==nil{t.Fatal("future notification accepted")}
}

func TestProspectiveInAppDispatchStableAcrossEpochAndTab(t *testing.T){
    event:=ProspectiveInAppEvent{Scope:platform.RandomID(),Recipient:42,Source:"document",NotificationID:123,CreatedAtMicros:1800000000000000}
    id,e:=event.DispatchID();if e!=nil||!platform.ValidID(id){t.Fatal("invalid deterministic dispatch",id,e)}
    again,e:=event.DispatchID();if e!=nil||again!=id{t.Fatal("unstable dispatch")}
    // CreatedAt must be verified with the row and permit but cannot allow a
    // second reservation of the same stable notification identity.
    shifted:=event;shifted.CreatedAtMicros++;shiftedID,e:=shifted.DispatchID();if e!=nil||shiftedID!=id{t.Fatal("same row got a new dispatch")}
    for _,other:=range []ProspectiveInAppEvent{{Scope:platform.RandomID(),Recipient:event.Recipient,Source:event.Source,NotificationID:event.NotificationID,CreatedAtMicros:event.CreatedAtMicros},{Scope:event.Scope,Recipient:43,Source:event.Source,NotificationID:event.NotificationID,CreatedAtMicros:event.CreatedAtMicros},{Scope:event.Scope,Recipient:event.Recipient,Source:"task",NotificationID:event.NotificationID,CreatedAtMicros:event.CreatedAtMicros},{Scope:event.Scope,Recipient:event.Recipient,Source:event.Source,NotificationID:124,CreatedAtMicros:event.CreatedAtMicros}}{got,e:=other.DispatchID();if e!=nil||got==id{t.Fatal("cross-event or recipient collision",e)}}
    event.Source="incoming-ring";if _,e=event.DispatchID();e==nil{t.Fatal("ring reused as ordinary workspace event")}
}
