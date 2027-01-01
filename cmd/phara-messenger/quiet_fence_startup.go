package main

import (
 "context"
 "crypto/ed25519"
 "errors"
 "net"
 "net/netip"
 "os"
 "time"

 "phara/internal/messenger"
 "phara/internal/platform"
 "phara/internal/quietdelivery"
)
var errQuietFenceWriterStartup=errors.New("private quiet fence writer startup unavailable")
func quietFenceWriterBind(rawIP,rawSubnet string,addrs []net.Addr)(string,error){
 ip,e:=netip.ParseAddr(rawIP);if e!=nil||!ip.Is4()||!ip.IsPrivate()||ip.String()!=rawIP{return "",errQuietFenceWriterStartup}
 p,e:=netip.ParsePrefix(rawSubnet);if e!=nil||!p.Addr().Is4()||!p.Addr().IsPrivate()||p.Bits()!=29||p.Masked()!=p||p.String()!=rawSubnet||!p.Contains(ip){return "",errQuietFenceWriterStartup}
 base:=p.Addr();broadcast:=base;for i:=0;i<7;i++{broadcast=broadcast.Next()}
 if ip==base||ip==base.Next()||ip==broadcast{return "",errQuietFenceWriterStartup}
 count:=0;for _,a:=range addrs{v,e:=netip.ParsePrefix(a.String());if e==nil&&v.Addr()==ip&&v.Bits()==29&&v.Masked()==p{count++}}
 if count!=1{return "",errQuietFenceWriterStartup};return net.JoinHostPort(ip.String(),"8444"),nil
}
func startOrdinaryQuietFenceWriter(ctx context.Context,s *messenger.Server)(func(),error){
 flag:=platform.Env("PHARA_QUIET_FENCE_WRITER_ENABLED","0")
 if flag=="0"{return func(){},nil}
 if flag!="1"||s==nil{return nil,errQuietFenceWriterStartup}
 addrs,e:=net.InterfaceAddrs();if e!=nil{return nil,errQuietFenceWriterStartup}
 bind,e:=quietFenceWriterBind(os.Getenv("PHARA_QUIET_FENCE_WRITER_LISTEN_IP"),os.Getenv("PHARA_QUIET_FENCE_WRITER_SUBNET"),addrs);if e!=nil{return nil,e}
 seed,pin,e:=quietdelivery.ReadFenceRuntimeSeed(os.Getenv("PHARA_QUIET_FENCE_SEED_SHA256"));if e!=nil{return nil,e}
 c:=messenger.OrdinaryQuietFenceWriterConfig{Seed:seed,ExpectedSeed:pin,Tickets:s.Tickets}
 k,e:=quietdelivery.ReadFenceRuntimeKey("writer-receipt-seed");if e!=nil{return nil,e};c.ReceiptKey=ed25519.NewKeyFromSeed(k[:]);clear(k[:]);defer clear(c.ReceiptKey)
 k,e=quietdelivery.ReadFenceRuntimeKey("ring-witness-public");if e!=nil{return nil,e};c.WitnessPublic=append([]byte(nil),k[:]...)
 k,e=quietdelivery.ReadFenceRuntimeKey("ring-permit-public");if e!=nil{return nil,e};c.PermitPublic=append([]byte(nil),k[:]...)
 if c.ClientSPKI,e=quietdelivery.ReadFenceRuntimeKey("owner-spki");e!=nil{return nil,e}
 if c.TLS.ClientRootsPEM,e=quietdelivery.ReadFenceRuntimeFile("owner-ca.pem");e!=nil{return nil,e}
 if c.TLS.ServerCertPEM,e=quietdelivery.ReadFenceRuntimeFile("writer-server-cert.pem");e!=nil{return nil,e}
 if c.TLS.ServerKeyPEM,e=quietdelivery.ReadFenceRuntimeFile("writer-server-key.pem");e!=nil{return nil,e};defer clear(c.TLS.ServerKeyPEM)
 server,e:=s.Store.PrepareOrdinaryQuietFenceWriter(ctx,flag,c);if e!=nil{return nil,e}
 server.Addr=bind
 listener,e:=net.Listen("tcp4",bind);if e!=nil{return nil,errQuietFenceWriterStartup}
 done:=make(chan struct{})
 go func(){defer close(done);_ = server.ServeTLS(listener,"","")}()
 return func(){shutdown,cancel:=context.WithTimeout(context.Background(),3*time.Second);defer cancel();_ = server.Shutdown(shutdown);_ = listener.Close();<-done},nil
}
