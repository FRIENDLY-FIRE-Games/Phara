package main

import(
 "context"
 "crypto/ed25519"
 "errors"
 "net"
 "os"
 "time"
 "phara/internal/messenger"
 "phara/internal/platform"
 "phara/internal/quietdelivery"
)
var errVirginWriterStartup=errors.New("protected virgin epoch writer operator unavailable")
func startOrdinaryVirginEpochWriter(ctx context.Context,s *messenger.Server)(func(),error){
 off:=func(){};flag:=platform.Env("PHARA_QUIET_VIRGIN_WRITER_ENABLED","0")
 if flag=="0"{return off,nil}
 if flag!="1"||s==nil||platform.Env("PHARA_QUIET_FENCE_WRITER_ENABLED","0")!="0"||platform.Env("PHARA_MESSENGER_MENTION_RUNTIME_ENABLED","0")!="0"{return nil,errVirginWriterStartup}
 addrs,e:=net.InterfaceAddrs();if e!=nil{return nil,e}
 bind,e:=quietFenceWriterBind(os.Getenv("PHARA_QUIET_VIRGIN_WRITER_LISTEN_IP"),os.Getenv("PHARA_QUIET_VIRGIN_WRITER_SUBNET"),addrs);if e!=nil{return nil,e}
 ip,_,e:=net.SplitHostPort(bind);if e!=nil{return nil,e};bind=net.JoinHostPort(ip,"8446")
 pin,e:=quietdelivery.ReadVirginEpochRuntimePin(os.Getenv("PHARA_QUIET_VIRGIN_EPOCH_PIN_SHA256"));if e!=nil||pin.Binding.Scope!=s.Store.Scope{return nil,errVirginWriterStartup}
 c:=messenger.OrdinaryVirginEpochWriterConfig{Pin:pin,Tickets:s.Tickets}
 k,e:=quietdelivery.ReadVirginEpochRuntimeKey("writer-receipt-seed");if e!=nil{return nil,e};c.ReceiptKey=ed25519.NewKeyFromSeed(k[:]);clear(k[:]);defer clear(c.ReceiptKey)
 k,e=quietdelivery.ReadVirginEpochRuntimeKey("ring-witness-public");if e!=nil{return nil,e};c.WitnessPublic=append([]byte(nil),k[:]...)
 k,e=quietdelivery.ReadVirginEpochRuntimeKey("ring-permit-public");if e!=nil{return nil,e};c.PermitPublic=append([]byte(nil),k[:]...)
 if c.ClientSPKI,e=quietdelivery.ReadVirginEpochRuntimeKey("owner-spki");e!=nil{return nil,e}
 if c.TLS.ClientRootsPEM,e=quietdelivery.ReadVirginEpochRuntimeFile("owner-ca.pem");e!=nil{return nil,e}
 if c.TLS.ServerCertPEM,e=quietdelivery.ReadVirginEpochRuntimeFile("writer-server-cert.pem");e!=nil{return nil,e}
 if c.TLS.ServerKeyPEM,e=quietdelivery.ReadVirginEpochRuntimeFile("writer-server-key.pem");e!=nil{return nil,e};defer clear(c.TLS.ServerKeyPEM)
 server,e:=s.Store.PrepareOrdinaryVirginEpochWriter(ctx,flag,c);if e!=nil{return nil,e}
 listener,e:=net.Listen("tcp4",bind);if e!=nil{return nil,e};server.Addr=bind
 done:=make(chan struct{});go func(){defer close(done);_ =server.ServeTLS(listener,"","")}()
 return func(){shutdown,cancel:=context.WithTimeout(context.Background(),3*time.Second);defer cancel();_ =server.Shutdown(shutdown);_ =listener.Close();<-done},nil
}
