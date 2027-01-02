package quietdelivery

import (
 "bytes"
 "context"
 "encoding/hex"
 "encoding/json"
 "strings"
 "testing"
 "phara/internal/platform"
)
func syntheticProvisionSeed(t *testing.T)(VirginEpochPin,ProspectiveFenceSeed,[32]byte){
 t.Helper();p:=VirginEpochPin{Binding:ProspectiveFenceBinding{Scope:platform.RandomID(),Incarnation:platform.RandomID(),DeliveryEpoch:platform.RandomID(),WriterInstance:platform.RandomID()},OwnerKey:[32]byte{1},WriterKey:[32]byte{2},ReleaseDigest:[32]byte{3}}
 s:=ProspectiveFenceSeed{Binding:p.Binding,OwnerKey:p.OwnerKey,WriterKey:p.WriterKey,Targets:[]ProspectiveFenceSeedTarget{{Recipient:0,PolicyDigest:[32]byte{4}},{Recipient:7,PolicyDigest:[32]byte{5}}}}
 d,e:=s.Digest();if e!=nil{t.Fatal(e)};return p,s,d
}
func TestCommittedVirginSeedProvisionCanonical(t *testing.T){
 p,s,d:=syntheticProvisionSeed(t);expected:=hex.EncodeToString(d[:]);if x,e:=approvedVirginSeedDigest(expected);e!=nil||x!=d{t.Fatal("approved canonical digest rejected",e)}
 for _,bad:=range []string{"",strings.Repeat("0",64),strings.Repeat("A",64),expected+"\n",expected[:63]}{if _,e:=approvedVirginSeedDigest(bad);e==nil{t.Fatal("noncanonical digest accepted")}}
 raw,e:=canonicalCommittedVirginSeed(p,d,s);canonical,_:=json.Marshal(s);if e!=nil||!bytes.Equal(raw,canonical){t.Fatal("wrong canonical file",e)}
 wrong:=d;wrong[0]^=1;if _,e=canonicalCommittedVirginSeed(p,wrong,s);e==nil{t.Fatal("wrong approved digest accepted")}
 foreign:=p;foreign.Binding.WriterInstance=platform.RandomID();if _,e=canonicalCommittedVirginSeed(foreign,d,s);e==nil{t.Fatal("foreign binding accepted")}
 altered:=s;altered.Targets=append([]ProspectiveFenceSeedTarget(nil),s.Targets...);altered.Targets[1].PolicyDigest[0]^=1;if _,e=canonicalCommittedVirginSeed(p,d,altered);e==nil{t.Fatal("altered policy accepted")}
 if e=ProvisionCommittedVirginSeed(context.Background(),"invalid","invalid",func(context.Context,VirginEpochPin,[32]byte)(ProspectiveFenceSeed,error){t.Fatal("reader invoked without approved inputs");return s,nil});e==nil{t.Fatal("unapproved input accepted")}
 ctx,cancel:=context.WithCancel(context.Background());cancel();if e=ProvisionCommittedVirginSeed(ctx,expected,expected,func(context.Context,VirginEpochPin,[32]byte)(ProspectiveFenceSeed,error){t.Fatal("cancelled reader invoked");return s,nil});e==nil{t.Fatal("cancelled input accepted")}
}