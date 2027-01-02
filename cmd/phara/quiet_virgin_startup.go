package main

import(
 "context"
 "crypto/ed25519"
 "errors"
 "net"
 "net/netip"
 "os"
 "time"
 "phara/internal/auth"
 "phara/internal/platform"
 "phara/internal/quietdelivery"
)
var errVirginOwnerStartup=errors.New("protected virgin epoch owner operator unavailable")
// Verify the declared owner interface and exact non-gateway writer peer before
// reading any protected inputs. DNS may resolve another shared Docker network.
func virginOwnerWriterPeer(ownerRaw,writerRaw,subnetRaw string,addrs []net.Addr)(string,error){
 owner,e:=netip.ParseAddr(ownerRaw);if e!=nil||!owner.Is4()||!owner.IsPrivate()||owner.String()!=ownerRaw{return "",errVirginOwnerStartup}
 writer,e:=netip.ParseAddr(writerRaw);if e!=nil||!writer.Is4()||!writer.IsPrivate()||writer.String()!=writerRaw||owner==writer{return "",errVirginOwnerStartup}
 p,e:=netip.ParsePrefix(subnetRaw);if e!=nil||!p.Addr().Is4()||!p.Addr().IsPrivate()||p.Bits()!=29||p.Masked()!=p||p.String()!=subnetRaw||!p.Contains(owner)||!p.Contains(writer){return "",errVirginOwnerStartup}
 base:=p.Addr();broadcast:=base;for i:=0;i<7;i++{broadcast=broadcast.Next()}
 if owner==base||owner==base.Next()||owner==broadcast||writer==base||writer==base.Next()||writer==broadcast{return "",errVirginOwnerStartup}
 count:=0;for _,a:=range addrs{v,e:=netip.ParsePrefix(a.String());if e!=nil{continue};if v.Addr()==writer{return "",errVirginOwnerStartup};if v.Addr()==owner&&v.Bits()==29&&v.Masked()==p{count++}else if p.Contains(v.Addr()){return "",errVirginOwnerStartup}}
 if count!=1{return "",errVirginOwnerStartup};return writer.String(),nil
}
func startOrdinaryVirginEpochOwner(ctx context.Context,s *auth.Service)(func(),error){
 off:=func(){};flag:=envOr("PHARA_QUIET_VIRGIN_OWNER_ENABLED","0")
 if flag=="0"{return off,nil}
 if flag!="1"||s==nil{return nil,errVirginOwnerStartup}
 for _,name:=range []string{"PHARA_WORKSPACE_ALERTS_ENABLED","PHARA_QUIET_FENCE_DELIVERY_ENABLED","PHARA_MENTION_OWNER_ENABLED","PHARA_WORKSPACE_QUIET_CONTROL_ENABLED"}{if envOr(name,"0")!="0"{return nil,errVirginOwnerStartup}}
 addrs,e:=net.InterfaceAddrs();if e!=nil{return nil,errVirginOwnerStartup}
 writerIP,e:=virginOwnerWriterPeer(os.Getenv("PHARA_QUIET_VIRGIN_OWNER_INTERFACE_IP"),os.Getenv("PHARA_QUIET_VIRGIN_WRITER_LISTEN_IP"),os.Getenv("PHARA_QUIET_VIRGIN_WRITER_SUBNET"),addrs);if e!=nil{return nil,e}
 scope,e:=platform.ScopeEnv();if e!=nil{return nil,errVirginOwnerStartup}
 pin,e:=quietdelivery.ReadVirginEpochRuntimePin(os.Getenv("PHARA_QUIET_VIRGIN_EPOCH_PIN_SHA256"));if e!=nil||pin.Binding.Scope!=scope{return nil,errVirginOwnerStartup}
 key,e:=platform.SecretEnv("PHARA_PLATFORM_PUBLIC_KEY");if e!=nil{return nil,errVirginOwnerStartup}
 id:=os.Getenv("PHARA_PLATFORM_SIGNING_KEY_ID");if !platform.ValidKeyID(id){return nil,errVirginOwnerStartup}
 tickets:=platform.Verifier{Scope:scope,Audience:"messenger",Keys:map[string]ed25519.PublicKey{id:key},KeyNotAfter:map[string]time.Time{}}
 previous,prior,until,e:=platform.PreviousKey("PHARA_PLATFORM_PREVIOUS_PUBLIC_KEY",id,time.Now());if e!=nil{return nil,errVirginOwnerStartup};if previous!=""{tickets.Keys[previous]=prior;tickets.KeyNotAfter[previous]=until}
 c:=auth.OrdinaryVirginEpochOwnerConfig{Pin:pin,Tickets:tickets,WriterIP:writerIP}
 k,e:=quietdelivery.ReadVirginEpochRuntimeKey("owner-signing-seed");if e!=nil{return nil,e};c.OwnerKey=ed25519.NewKeyFromSeed(k[:]);clear(k[:]);defer clear(c.OwnerKey)
 k,e=quietdelivery.ReadVirginEpochRuntimeKey("ring-witness-seed");if e!=nil{return nil,e};c.WitnessKey=ed25519.NewKeyFromSeed(k[:]);clear(k[:]);defer clear(c.WitnessKey)
 k,e=quietdelivery.ReadVirginEpochRuntimeKey("ring-permit-public");if e!=nil{return nil,e};c.PermitPublic=append([]byte(nil),k[:]...)
 if c.WriterTLS.OwnerRootPEM,e=quietdelivery.ReadVirginEpochRuntimeFile("writer-ca.pem");e!=nil{return nil,e}
 if c.WriterTLS.OwnerSPKI,e=quietdelivery.ReadVirginEpochRuntimeKey("writer-spki");e!=nil{return nil,e}
 if c.WriterTLS.ClientCertPEM,e=quietdelivery.ReadVirginEpochRuntimeFile("owner-client-cert.pem");e!=nil{return nil,e}
 if c.WriterTLS.ClientKeyPEM,e=quietdelivery.ReadVirginEpochRuntimeFile("owner-client-key.pem");e!=nil{return nil,e};defer clear(c.WriterTLS.ClientKeyPEM)
 return s.ConfigureOrdinaryVirginEpochOperator(ctx,flag,c)
}
