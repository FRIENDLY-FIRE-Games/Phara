package main

import (
 "context"
 "crypto/ed25519"
 "errors"
 "net"
 "os"
 "time"

 "phara/internal/auth"
 "phara/internal/platform"
 "phara/internal/quietdelivery"
)
func startOrdinaryMentionOwner(ctx context.Context,s *auth.Service)(func(),error){
 off:=func(){};flag:=envOr("PHARA_MENTION_OWNER_ENABLED","0")
 if flag=="0"{return off,nil}
 if flag!="1"{return nil,errors.New("invalid mention owner flag")}
 addrs,e:=net.InterfaceAddrs();if e!=nil{return nil,e}
 bind,e:=presencePrivateBindAddress(os.Getenv("PHARA_MENTION_OWNER_LISTEN_IP"),os.Getenv("PHARA_MENTION_OWNER_SUBNET"),addrs);if e!=nil{return nil,e}
 ip,_,e:=net.SplitHostPort(bind);if e!=nil{return nil,e};bind=net.JoinHostPort(ip,"8445")
 var c auth.OrdinaryMentionOwnerConfig
 k,e:=quietdelivery.ReadMentionRuntimeKey("audience-request");if e!=nil{return nil,e};c.AudienceRequest=append([]byte(nil),k[:]...);clear(k[:]);defer clear(c.AudienceRequest)
 k,e=quietdelivery.ReadMentionRuntimeKey("audience-signing-seed");if e!=nil{return nil,e};c.AudienceSigner=platform.Signer{KeyID:os.Getenv("PHARA_MENTION_AUDIENCE_KEY_ID"),Key:ed25519.NewKeyFromSeed(k[:])};clear(k[:]);defer clear(c.AudienceSigner.Key)
 k,e=quietdelivery.ReadMentionRuntimeKey("permit-signing-seed");if e!=nil{return nil,e};c.PermitKey=ed25519.NewKeyFromSeed(k[:]);clear(k[:]);defer clear(c.PermitKey)
 if c.PeerSPKI,e=quietdelivery.ReadMentionRuntimeKey("messenger-spki");e!=nil{return nil,e}
 if c.TLS.ClientRootsPEM,e=quietdelivery.ReadMentionRuntimeFile("owner-client-ca.pem");e!=nil{return nil,e}
 if c.TLS.ServerCertPEM,e=quietdelivery.ReadMentionRuntimeFile("owner-server-cert.pem");e!=nil{return nil,e}
 if c.TLS.ServerKeyPEM,e=quietdelivery.ReadMentionRuntimeFile("owner-server-key.pem");e!=nil{return nil,e};defer clear(c.TLS.ServerKeyPEM)
 server,e:=s.PrepareOrdinaryMentionOwnerServer(ctx,flag,c);if e!=nil{return nil,e}
 listener,e:=net.Listen("tcp4",bind);if e!=nil{return nil,e};server.Addr=bind
 done:=make(chan struct{});go func(){defer close(done);_ =server.ServeTLS(listener,"","")}()
 return func(){shutdown,cancel:=context.WithTimeout(context.Background(),3*time.Second);defer cancel();_ =server.Shutdown(shutdown);_ =listener.Close();<-done},nil
}
