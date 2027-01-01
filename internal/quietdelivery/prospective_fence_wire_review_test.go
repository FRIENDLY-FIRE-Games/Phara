package quietdelivery

import (
	"bytes"
	"crypto/ed25519"
	"testing"
	"time"

	"phara/internal/platform"
)

func TestProspectiveFenceDirectionalWireBindings(t *testing.T){
	ownerPub,owner,e:=ed25519.GenerateKey(nil);if e!=nil{t.Fatal(e)}
	writerPub,writer,e:=ed25519.GenerateKey(nil);if e!=nil{t.Fatal(e)}
	b:=ProspectiveFenceBinding{Scope:platform.RandomID(),Incarnation:platform.RandomID(),DeliveryEpoch:platform.RandomID(),WriterInstance:platform.RandomID()}
	seed:=ProspectiveFenceSeed{Binding:b,Targets:[]ProspectiveFenceSeedTarget{{Recipient:0,PolicyDigest:[32]byte{1}},{Recipient:7,PolicyDigest:[32]byte{2}}}}
	copy(seed.OwnerKey[:],ownerPub);copy(seed.WriterKey[:],writerPub)
	h,e:=seed.Digest();if e!=nil{t.Fatal(e)}
	event:=ProspectivePolicyFenceEvent{Scope:b.Scope,Incarnation:b.Incarnation,DeliveryEpoch:b.DeliveryEpoch,EventID:platform.RandomID(),Recipient:7,Generation:2,PolicyDigest:[32]byte{3},OccurredAt:time.Now().UTC().Truncate(time.Microsecond)}
	d,e:=ProspectivePolicyFenceDigest(event);if e!=nil{t.Fatal(e)}
	env:=ProspectiveFenceEnvelope{Binding:b,SeedDigest:h,Event:event,EventDigest:d,PreviousPolicyDigest:[32]byte{2}}
	sig,e:=SignProspectiveFence(seed,env,owner);if e!=nil||!VerifyProspectiveFence(seed,env,sig){t.Fatal("owner signature",e)}
	if _,e=SignProspectiveFence(seed,env,writer);e==nil{t.Fatal("writer key signed owner event")}
	for _,change:=range []func(*ProspectiveFenceEnvelope){
		func(x *ProspectiveFenceEnvelope){x.Binding.WriterInstance=platform.RandomID()},
		func(x *ProspectiveFenceEnvelope){x.SeedDigest=[32]byte{22}},
		func(x *ProspectiveFenceEnvelope){x.Event.EventID=platform.RandomID()},
		func(x *ProspectiveFenceEnvelope){x.Event.Recipient++},
		func(x *ProspectiveFenceEnvelope){x.Event.Generation++},
		func(x *ProspectiveFenceEnvelope){x.Event.PolicyDigest=[32]byte{44}},
		func(x *ProspectiveFenceEnvelope){x.PreviousPolicyDigest=[32]byte{33}},
		func(x *ProspectiveFenceEnvelope){x.PreviousEventDigest=[32]byte{44}},
		func(x *ProspectiveFenceEnvelope){x.PreviousReceiptDigest=[32]byte{44}},
	}{x:=env;change(&x);if VerifyProspectiveFence(seed,x,sig){t.Fatal("tampered envelope accepted")}}
	badSeed:=seed;badSeed.Targets=append([]ProspectiveFenceSeedTarget(nil),seed.Targets...);badSeed.Targets[1].PolicyDigest=[32]byte{9}
	if VerifyProspectiveFence(badSeed,env,sig){t.Fatal("changed seed accepted")}
	badSeed=seed;badSeed.Targets=[]ProspectiveFenceSeedTarget{{Recipient:0,PolicyDigest:[32]byte{1}},{Recipient:0,PolicyDigest:[32]byte{2}}};if _,e=badSeed.Digest();e==nil{t.Fatal("duplicate seed target")}
	if _,e=NewProspectiveFenceReceipt(seed,env,event.OccurredAt.Add(-time.Microsecond));e==nil{t.Fatal("receipt before event")}
	r,e:=NewProspectiveFenceReceipt(seed,env,event.OccurredAt.Add(time.Second));if e!=nil{t.Fatal(e)}
	ws,e:=SignProspectiveFenceReceipt(seed,env,r,writer);if e!=nil{t.Fatal(e)}
	ws2,e:=SignProspectiveFenceReceipt(seed,env,r,writer);if e!=nil||!bytes.Equal(ws,ws2){t.Fatal("non-deterministic exact replay")}
	hash,e:=ProspectiveFenceReceiptDigest(seed,env,r,ws);if e!=nil||hash==([32]byte{}){t.Fatal("receipt",e)}
	if _,e=SignProspectiveFenceReceipt(seed,env,r,owner);e==nil{t.Fatal("owner key signed writer receipt")}
	if _,e=ProspectiveFenceReceiptDigest(seed,env,r,sig);e==nil{t.Fatal("owner event signature reused as receipt")}
	x:=r;x.ReceivedAt=x.ReceivedAt.Add(time.Microsecond);if _,e=ProspectiveFenceReceiptDigest(seed,env,x,ws);e==nil{t.Fatal("receipt timestamp tamper")}
	next:=env;next.Event.Generation=3;next.Event.EventID=platform.RandomID();next.Event.PolicyDigest=[32]byte{4}
	next.EventDigest,e=ProspectivePolicyFenceDigest(next.Event);if e!=nil{t.Fatal(e)}
	next.PreviousPolicyDigest=env.Event.PolicyDigest;next.PreviousEventDigest=env.EventDigest
	if _,e=SignProspectiveFence(seed,next,owner);e==nil{t.Fatal("later generation missing receipt")}
	next.PreviousReceiptDigest=hash;if _,e=SignProspectiveFence(seed,next,owner);e!=nil{t.Fatal(e)}
}
