package quietdelivery

import(
 "bytes"
 "crypto/ed25519"
 "encoding/json"
 "testing"
 "time"
 "phara/internal/platform"
)
func TestVirginEpochOperatorWireConfirmation(t *testing.T){
 op,owner,e:=ed25519.GenerateKey(nil);if e!=nil{t.Fatal(e)}
 wp,writer,e:=ed25519.GenerateKey(nil);if e!=nil{t.Fatal(e)}
 b:=ProspectiveFenceBinding{Scope:platform.RandomID(),Incarnation:platform.RandomID(),DeliveryEpoch:platform.RandomID(),WriterInstance:platform.RandomID()}
 p:=VirginEpochPin{Binding:b,ReleaseDigest:[32]byte{9}};copy(p.OwnerKey[:],op);copy(p.WriterKey[:],wp)
 seed:=ProspectiveFenceSeed{Binding:b,OwnerKey:p.OwnerKey,WriterKey:p.WriterKey,Targets:[]ProspectiveFenceSeedTarget{{Recipient:0,PolicyDigest:[32]byte{1}},{Recipient:7,PolicyDigest:[32]byte{2}}}}
 d,e:=seed.Digest();if e!=nil{t.Fatal(e)}
 now:=time.Now().UTC().Truncate(time.Microsecond);end:=now.Add(time.Minute)
 absent:=ProspectiveVirginClosureProof{Binding:b,ReleaseDigest:p.ReleaseDigest,ClosureIncarnation:platform.RandomID(),ClosureEvent:platform.RandomID(),ObservedAt:now,ExpiresAt:end}
 as,e:=SignProspectiveVirginClosure(absent,writer,p.WriterKey);if e!=nil{t.Fatal(e)}
 h,e:=VerifyProspectiveVirginClosure(absent,as,p.WriterKey,now);if e!=nil{t.Fatal(e)}
 a:=ProspectiveEpochApproval{Binding:b,SeedDigest:d,ReleaseDigest:p.ReleaseDigest,ClosureDigest:h,IntentDigest:[32]byte{3},ChallengeDigest:[32]byte{4},PredecessorEvent:absent.ClosureEvent,ApprovalNonce:platform.RandomID(),Actor:7,SessionEpoch:2,ApprovedAt:now.Add(time.Second),ExpiresAt:end}
 sig,e:=SignProspectiveEpochApproval(seed,a,owner);if e!=nil{t.Fatal(e)}
 q:=VirginEpochPrepare{Seed:seed,Absence:VirginEpochAbsence{Proof:absent,Signature:as},Approval:a,Signature:sig}
 ah,e:=VerifyProspectiveEpochApproval(seed,a,sig,a.ApprovedAt);if e!=nil{t.Fatal(e)}
 r:=ProspectiveEpochReceipt{Binding:b,SeedDigest:d,ApprovalDigest:ah,PreparedAt:now.Add(2*time.Second),ExpiresAt:end}
 rs,e:=SignProspectiveEpochReceipt(seed,a,sig,r,writer);if e!=nil{t.Fatal(e)}
 rh,e:=VerifyProspectiveEpochReceipt(seed,a,sig,r,rs,r.PreparedAt);if e!=nil{t.Fatal(e)}
 c:=ProspectiveEpochCommit{Binding:b,SeedDigest:d,ApprovalDigest:ah,ReceiptDigest:rh,CommittedAt:now.Add(3*time.Second),ExpiresAt:end}
 cs,e:=SignProspectiveEpochCommit(seed,a,sig,r,rs,c,owner);if e!=nil{t.Fatal(e)}
 req:=VirginEpochCommit{Prepare:q,Writer:VirginEpochPrepared{Receipt:r,Signature:rs},Commit:c,Signature:cs}
 at:=now.Add(4*time.Second);ch,e:=p.VerifyCommit(req,at);if e!=nil{t.Fatal(e)}
 out:=VirginEpochCommitted{Binding:b,SeedDigest:d,OwnerCommitDigest:ch,CommittedAt:at}
 confirm,e:=SignVirginEpochCommitted(p,req,out,writer,at);if e!=nil{t.Fatal(e)}
 final:=SignedVirginEpochCommitted{Confirmation:out,Signature:confirm}
 if !p.VerifyCommitted(req,final,at){t.Fatal("valid confirmation denied")}
 for _,bad:=range []SignedVirginEpochCommitted{{Confirmation:out,Signature:rs},{Confirmation:out,Signature:cs},{Confirmation:VirginEpochCommitted{Binding:b,SeedDigest:d,OwnerCommitDigest:ch,CommittedAt:at.Add(-2*time.Second)},Signature:confirm}}{if p.VerifyCommitted(req,bad,at){t.Fatal("wrong confirmation admitted")}}
 if p.VerifyCommitted(req,final,end){t.Fatal("expired confirmation accepted")}
 foreign:=p;foreign.ReleaseDigest[0]++;if foreign.VerifyCommitted(req,final,at){t.Fatal("foreign release confirmed")}
 raw,e:=json.Marshal(req);if e!=nil{t.Fatal(e)};var decoded VirginEpochCommit
 if !ReadVirginEpochWire(bytes.NewReader(raw),&decoded)||!p.VerifyCommitted(decoded,final,at){t.Fatal("wire exact decode")}
 if ReadVirginEpochWire(bytes.NewReader(append(append([]byte(nil),raw...),byte(' '))),&decoded){t.Fatal("noncanonical accepted")}
}

func TestVirginEpochPinnedDialAddress(t *testing.T){
 if v,e:=pinnedVirginEpochDialAddress("172.31.0.3","tcp",VirginEpochHost);e!=nil||v!="172.31.0.3:8446"{t.Fatal("exact dial rejected",e)}
 for _,tc:=range []struct{ip,network,address string}{{"8.8.8.8","tcp",VirginEpochHost},{"messenger","tcp",VirginEpochHost},{"127.0.0.1","tcp",VirginEpochHost},{"::1","tcp",VirginEpochHost},{"172.31.0.3","udp",VirginEpochHost},{"172.31.0.3","tcp","messenger:8444"},{"172.31.0.3","tcp","other:8446"}}{if _,e:=pinnedVirginEpochDialAddress(tc.ip,tc.network,tc.address);e==nil{t.Errorf("unexpected dial accepted: %+v",tc)}}
}