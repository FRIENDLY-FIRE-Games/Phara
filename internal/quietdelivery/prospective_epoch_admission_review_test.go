package quietdelivery

import (
	"crypto/ed25519"
	"testing"
	"time"

	"phara/internal/platform"
)

func TestProspectiveEpochDistinctSignedAdmissionProofs(t *testing.T){
	op,owner,e:=ed25519.GenerateKey(nil);if e!=nil{t.Fatal(e)}
	wp,writer,e:=ed25519.GenerateKey(nil);if e!=nil{t.Fatal(e)}
	b:=ProspectiveFenceBinding{Scope:platform.RandomID(),Incarnation:platform.RandomID(),DeliveryEpoch:platform.RandomID(),WriterInstance:platform.RandomID()}
	seed:=ProspectiveFenceSeed{Binding:b,Targets:[]ProspectiveFenceSeedTarget{{Recipient:0,PolicyDigest:[32]byte{1}},{Recipient:7,PolicyDigest:[32]byte{2}}}}
	copy(seed.OwnerKey[:],op);copy(seed.WriterKey[:],wp)
	h,e:=seed.Digest();if e!=nil{t.Fatal(e)}
	now:=time.Now().UTC().Truncate(time.Microsecond);end:=now.Add(time.Minute)
	closure:=ProspectiveEpochClosure{Binding:b,ReleaseDigest:[32]byte{9},PriorIncarnation:platform.RandomID(),PredecessorEvent:platform.RandomID(),PriorGeneration:3,PriorBodyDigest:[32]byte{7},ObservedAt:now,ExpiresAt:end}
	cs,e:=SignProspectiveEpochClosure(closure,writer,seed.WriterKey);if e!=nil{t.Fatal(e)}
	ch,e:=VerifyProspectiveEpochClosure(closure,cs,seed.WriterKey,now);if e!=nil{t.Fatal(e)}
	if _,e=VerifyProspectiveEpochClosure(closure,cs,seed.OwnerKey,now);e==nil{t.Fatal("closure direction confused")}
	i:=ProspectiveEpochIntent{Binding:b,SeedDigest:h,ReleaseDigest:closure.ReleaseDigest,ClosureDigest:ch,PredecessorEvent:closure.PredecessorEvent,ApprovalNonce:platform.RandomID(),Challenge:platform.RandomID(),Actor:7,SessionEpoch:2,AuthorityRevision:3,SessionHash:[32]byte{6},IssuedAt:now,ExpiresAt:end}
	is,e:=SignProspectiveEpochIntent(i,owner,seed.OwnerKey);if e!=nil{t.Fatal(e)}
	ih,qh,e:=VerifyProspectiveEpochIntent(i,is,seed.OwnerKey,now);if e!=nil{t.Fatal(e)}
	for _,change:=range []func(*ProspectiveEpochIntent){func(x *ProspectiveEpochIntent){x.Actor++},func(x *ProspectiveEpochIntent){x.SessionEpoch++},func(x *ProspectiveEpochIntent){x.SessionHash[0]++},func(x *ProspectiveEpochIntent){x.AuthorityRevision++},func(x *ProspectiveEpochIntent){x.Challenge=platform.RandomID()},func(x *ProspectiveEpochIntent){x.ApprovalNonce=platform.RandomID()},func(x *ProspectiveEpochIntent){x.SeedDigest[0]++},func(x *ProspectiveEpochIntent){x.ReleaseDigest[0]++},func(x *ProspectiveEpochIntent){x.Binding.Incarnation=platform.RandomID()}}{
		x:=i;change(&x);if _,_,e=VerifyProspectiveEpochIntent(x,is,seed.OwnerKey,now);e==nil{t.Fatal("changed owner intent admitted")}
	}
	a:=ProspectiveEpochApproval{Binding:b,SeedDigest:h,ReleaseDigest:i.ReleaseDigest,ClosureDigest:ch,IntentDigest:ih,ChallengeDigest:qh,PredecessorEvent:i.PredecessorEvent,ApprovalNonce:i.ApprovalNonce,Actor:i.Actor,SessionEpoch:i.SessionEpoch,AuthorityRevision:i.AuthorityRevision,ApprovedAt:now.Add(time.Second),ExpiresAt:end}
	as,e:=SignProspectiveEpochApproval(seed,a,owner);if e!=nil{t.Fatal(e)}
	ah,e:=VerifyProspectiveEpochApproval(seed,a,as,a.ApprovedAt);if e!=nil{t.Fatal(e)}
	if _,e=VerifyProspectiveEpochApproval(seed,a,is,a.ApprovedAt);e==nil{t.Fatal("challenge signature reused as approval")}
	if _,e=VerifyProspectiveEpochApproval(seed,a,as,end);e==nil{t.Fatal("expired approval admitted")}
	r:=ProspectiveEpochReceipt{Binding:b,SeedDigest:h,ApprovalDigest:ah,PreparedAt:now.Add(2*time.Second),ExpiresAt:end}
	rs,e:=SignProspectiveEpochReceipt(seed,a,as,r,writer);if e!=nil{t.Fatal(e)}
	rh,e:=VerifyProspectiveEpochReceipt(seed,a,as,r,rs,r.PreparedAt);if e!=nil{t.Fatal(e)}
	if _,e=VerifyProspectiveEpochReceipt(seed,a,as,r,as,r.PreparedAt);e==nil{t.Fatal("approval signature reused as receipt")}
	x:=r;x.PreparedAt=a.ApprovedAt.Add(-time.Microsecond);if _,e=SignProspectiveEpochReceipt(seed,a,as,x,writer);e==nil{t.Fatal("writer prepared before approval")}
	c:=ProspectiveEpochCommit{Binding:b,SeedDigest:h,ApprovalDigest:ah,ReceiptDigest:rh,CommittedAt:now.Add(3*time.Second),ExpiresAt:end}
	commit,e:=SignProspectiveEpochCommit(seed,a,as,r,rs,c,owner);if e!=nil{t.Fatal(e)}
	if _,e=VerifyProspectiveEpochCommit(seed,a,as,r,rs,c,commit,c.CommittedAt);e!=nil{t.Fatal(e)}
	if _,e=VerifyProspectiveEpochCommit(seed,a,as,r,rs,c,as,c.CommittedAt);e==nil{t.Fatal("approval signature reused as final commit")}
	if _,e=VerifyProspectiveEpochCommit(seed,a,as,r,rs,c,commit,end);e==nil{t.Fatal("expired final commit")}
	c.ReceiptDigest[0]++;if _,e=SignProspectiveEpochCommit(seed,a,as,r,rs,c,owner);e==nil{t.Fatal("wrong receipt binding")}
}
