package messenger

import (
 "bytes"
 "context"
 "crypto/ed25519"
 "testing"

 "phara/internal/platform"
 "phara/internal/quietdelivery"
)
func TestOrdinaryQuietFenceWriterOffAndPins(t *testing.T){
 s:=Store{}
 if server,e:=s.PrepareOrdinaryQuietFenceWriter(context.Background(),"0",OrdinaryQuietFenceWriterConfig{});e!=nil||server!=nil{t.Fatal("off must not read DB or expose server",e)}
 if _,e:=s.PrepareOrdinaryQuietFenceWriter(context.Background(),"1",OrdinaryQuietFenceWriterConfig{});e==nil{t.Fatal("enabled without exact store")}
 key:=func(n byte)ed25519.PrivateKey{return ed25519.NewKeyFromSeed(bytes.Repeat([]byte{n},32))}
 pub:=func(n byte)ed25519.PublicKey{return key(n).Public().(ed25519.PublicKey)}
 makeConfig:=func()OrdinaryQuietFenceWriterConfig{
  b:=quietdelivery.ProspectiveFenceBinding{Scope:"11111111-1111-1111-1111-111111111111",Incarnation:"22222222-2222-2222-2222-222222222222",DeliveryEpoch:"33333333-3333-3333-3333-333333333333",WriterInstance:"44444444-4444-4444-4444-444444444444"}
  seed:=quietdelivery.ProspectiveFenceSeed{Binding:b,Targets:[]quietdelivery.ProspectiveFenceSeedTarget{{Recipient:0,PolicyDigest:[32]byte{1}},{Recipient:7,PolicyDigest:[32]byte{2}}}}
  copy(seed.OwnerKey[:],pub(1));copy(seed.WriterKey[:],pub(2));d,e:=seed.Digest();if e!=nil{t.Fatal(e)}
  return OrdinaryQuietFenceWriterConfig{Seed:seed,ExpectedSeed:d,ReceiptKey:key(2),WitnessPublic:pub(3),PermitPublic:pub(4),Tickets:platform.Verifier{Scope:b.Scope,Audience:"messenger",Keys:map[string]ed25519.PublicKey{"fixture":pub(5)}},ClientSPKI:[32]byte{6}}
 }
 valid:=makeConfig();out,e:=valid.compile();if e!=nil||!out.valid(){t.Fatal("valid pinned config",e)}
 valid.ReceiptKey[0]^=1;valid.Seed.Targets[0].PolicyDigest[0]^=1
 if !bytes.Equal(out.ReceiptKey,key(2))||out.Seed.Targets[0].PolicyDigest[0]!=1{t.Fatal("input mutation changed runtime")}
 for name,change:=range map[string]func(*OrdinaryQuietFenceWriterConfig){
 "wrong seed pin":func(c *OrdinaryQuietFenceWriterConfig){c.ExpectedSeed[0]^=1},
 "wrong receipt key":func(c *OrdinaryQuietFenceWriterConfig){c.ReceiptKey=key(1)},
 "duplicate witness":func(c *OrdinaryQuietFenceWriterConfig){c.WitnessPublic=pub(4)},
 "duplicate ticket":func(c *OrdinaryQuietFenceWriterConfig){c.Tickets.Keys["fixture"]=pub(2)},
 "missing client pin":func(c *OrdinaryQuietFenceWriterConfig){c.ClientSPKI=[32]byte{}},
 "wrong scope":func(c *OrdinaryQuietFenceWriterConfig){c.Tickets.Scope=c.Seed.Binding.Incarnation},
 }{t.Run(name,func(t *testing.T){v:=makeConfig();change(&v);if _,e:=v.compile();e==nil{t.Fatal("invalid writer config")}})}
}
