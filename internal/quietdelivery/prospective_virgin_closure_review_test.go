package quietdelivery

import (
	"crypto/ed25519"
	"testing"
	"time"
	"phara/internal/platform"
)

func TestProspectiveVirginClosureProofIsDistinctFromHistoricalDelivery(t *testing.T){
	pub,key,e:=ed25519.GenerateKey(nil);if e!=nil{t.Fatal(e)}
	var writer [32]byte;copy(writer[:],pub)
	now:=time.Now().UTC().Truncate(time.Microsecond)
	p:=ProspectiveVirginClosureProof{Binding:ProspectiveFenceBinding{Scope:platform.RandomID(),Incarnation:platform.RandomID(),DeliveryEpoch:platform.RandomID(),WriterInstance:platform.RandomID()},ReleaseDigest:[32]byte{1},ClosureIncarnation:platform.RandomID(),ClosureEvent:platform.RandomID(),ObservedAt:now,ExpiresAt:now.Add(time.Minute)}
	sig,e:=SignProspectiveVirginClosure(p,key,writer);if e!=nil{t.Fatal(e)}
	h,e:=VerifyProspectiveVirginClosure(p,sig,writer,now);if e!=nil||h==([32]byte{}){t.Fatal(e)}
	other:=ProspectiveEpochClosure{Binding:p.Binding,ReleaseDigest:p.ReleaseDigest,PriorIncarnation:p.ClosureIncarnation,PredecessorEvent:p.ClosureEvent,PriorGeneration:1,PriorBodyDigest:[32]byte{2},ObservedAt:p.ObservedAt,ExpiresAt:p.ExpiresAt}
	if _,e=VerifyProspectiveEpochClosure(other,sig,writer,now);e==nil{t.Fatal("absence signature passed as historical closure")}
	for _,change:=range []func(*ProspectiveVirginClosureProof){func(x *ProspectiveVirginClosureProof){x.Binding.Scope=platform.RandomID()},func(x *ProspectiveVirginClosureProof){x.Binding.Incarnation=platform.RandomID()},func(x *ProspectiveVirginClosureProof){x.Binding.DeliveryEpoch=platform.RandomID()},func(x *ProspectiveVirginClosureProof){x.Binding.WriterInstance=platform.RandomID()},func(x *ProspectiveVirginClosureProof){x.ReleaseDigest[0]++},func(x *ProspectiveVirginClosureProof){x.ClosureIncarnation=platform.RandomID()},func(x *ProspectiveVirginClosureProof){x.ClosureEvent=platform.RandomID()}}{
		x:=p;change(&x);if _,e=VerifyProspectiveVirginClosure(x,sig,writer,now);e==nil{t.Fatal("tampered absence accepted")}
	}
	x:=p;x.ClosureEvent=x.Binding.DeliveryEpoch;if _,e=SignProspectiveVirginClosure(x,key,writer);e==nil{t.Fatal("reused epoch/closure identity")}
	if _,e=VerifyProspectiveVirginClosure(p,sig,writer,p.ExpiresAt);e==nil{t.Fatal("expired absence proof")}
	b1,e:=ProspectiveVirginClosureBodyDigest(h,[32]byte{8});if e!=nil{t.Fatal(e)}
	b2,e:=ProspectiveVirginClosureBodyDigest(h,[32]byte{9});if e!=nil||b1==b2{t.Fatal("closure body not bound to actual owner approval")}
	if _,e=ProspectiveVirginClosureBodyDigest(h,[32]byte{});e==nil{t.Fatal("closure body without owner approval")}
}
