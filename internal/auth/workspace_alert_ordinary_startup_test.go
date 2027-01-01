package auth

import (
 "bytes"
 "context"
 "crypto/ed25519"
 "net/http"
 "net/http/httptest"
 "testing"

 "phara/internal/platform"
 "phara/internal/quietdelivery"
)

func TestOrdinaryWorkspaceAlertDefaultOff(t *testing.T) {
 s:=&Service{}
 stop,e:=s.ConfigureOrdinaryWorkspaceAlerts(context.Background(),"0",OrdinaryWorkspaceAlertConfig{})
 if e!=nil||stop==nil||s.workspaceAlertReviewConfig!=nil||s.workspaceAlertReviewHandler!=nil{t.Fatal("ordinary default must be inert",e)}
 stop()
 mux:=http.NewServeMux();s.registerOrdinaryWorkspaceAlerts(mux)
 r:=httptest.NewRequest(http.MethodGet,ordinaryWorkspaceAlertRoute,nil);w:=httptest.NewRecorder();mux.ServeHTTP(w,r)
 if w.Code!=http.StatusNotFound||s.currentOrdinaryWorkspaceAlertCapability(r,7)!=nil{t.Fatal("unexpected default route/capability")}
 if _,e=s.ConfigureOrdinaryWorkspaceAlerts(context.Background(),"true",OrdinaryWorkspaceAlertConfig{});e==nil{t.Fatal("noncanonical flag")}
 if _,e=s.ConfigureOrdinaryWorkspaceAlerts(context.Background(),"1",OrdinaryWorkspaceAlertConfig{});e==nil{t.Fatal("enabled without presence/schema")}
}

func TestOrdinaryWorkspaceAlertConfigPins(t *testing.T) {
 key:=func(n byte)ed25519.PrivateKey{return ed25519.NewKeyFromSeed(bytes.Repeat([]byte{n},32))}
 pub:=func(n byte)ed25519.PublicKey{return key(n).Public().(ed25519.PublicKey)}
 makeConfig:=func()OrdinaryWorkspaceAlertConfig{
  b:=quietdelivery.ProspectiveFenceBinding{Scope:"11111111-1111-1111-1111-111111111111",Incarnation:"22222222-2222-2222-2222-222222222222",DeliveryEpoch:"33333333-3333-3333-3333-333333333333",WriterInstance:"44444444-4444-4444-4444-444444444444"}
  seed:=quietdelivery.ProspectiveFenceSeed{Binding:b,Targets:[]quietdelivery.ProspectiveFenceSeedTarget{{Recipient:0,PolicyDigest:[32]byte{1}},{Recipient:7,PolicyDigest:[32]byte{2}}}}
  copy(seed.OwnerKey[:],pub(1));copy(seed.WriterKey[:],pub(2));d,e:=seed.Digest();if e!=nil{t.Fatal(e)}
  return OrdinaryWorkspaceAlertConfig{Seed:seed,ExpectedSeed:d,AlertKey:key(3),ExpectedAlertPublic:pub(3),OwnerEventKey:key(1),RingWitnessKey:key(4),PermitPublic:pub(5),Tickets:platform.Verifier{Scope:b.Scope,Audience:"messenger",Keys:map[string]ed25519.PublicKey{"current":pub(6)}}}
 }
 valid:=makeConfig();c,e:=valid.compile();if e!=nil||!c.valid(){t.Fatal("valid independent exact keys",e)}
 valid.AlertKey[0]^=1;valid.Seed.Targets[0].PolicyDigest[0]^=1;valid.Tickets.Keys["current"][0]^=1
 if !c.valid()||!bytes.Equal(c.AlertKey,key(3))||c.Fence.Seed.Targets[0].PolicyDigest[0]!=1||!bytes.Equal(c.Fence.Ring.Tickets.Keys["current"],pub(6)){t.Fatal("config must own immutable inputs")}
 for name,change:=range map[string]func(*OrdinaryWorkspaceAlertConfig){
  "seed digest":func(c *OrdinaryWorkspaceAlertConfig){c.ExpectedSeed[0]^=1},
  "wrong alert pin":func(c *OrdinaryWorkspaceAlertConfig){c.ExpectedAlertPublic=pub(7)},
  "wrong owner":func(c *OrdinaryWorkspaceAlertConfig){c.OwnerEventKey=key(7)},
  "duplicate ticket":func(c *OrdinaryWorkspaceAlertConfig){c.Tickets.Keys["current"]=pub(5)},
  "duplicate witness":func(c *OrdinaryWorkspaceAlertConfig){c.RingWitnessKey=key(3)},
  "wrong scope":func(c *OrdinaryWorkspaceAlertConfig){c.Tickets.Scope=c.Seed.Binding.Incarnation},
  "truncated key":func(c *OrdinaryWorkspaceAlertConfig){c.AlertKey=c.AlertKey[:32]},
  "unsorted targets":func(c *OrdinaryWorkspaceAlertConfig){c.Seed.Targets[1].Recipient=0},
 }{t.Run(name,func(t *testing.T){v:=makeConfig();change(&v);if _,e:=v.compile();e==nil{t.Fatal("invalid configuration accepted")}})}
}
