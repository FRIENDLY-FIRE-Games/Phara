package main

import (
 "context"
 "crypto/ed25519"
 "errors"
 "os"
 "net"

 "phara/internal/messenger"
 "phara/internal/platform"
 "phara/internal/quietdelivery"
)
func startOrdinaryMentionRuntime(ctx context.Context,s *messenger.Server)(func(),error){
 flag:=platform.Env("PHARA_MESSENGER_MENTION_RUNTIME_ENABLED","0")
 if flag=="0"{return func(){},nil}
 if flag!="1"||s==nil||platform.Env("PHARA_QUIET_FENCE_WRITER_ENABLED","0")!="1"{return nil,errors.New("mention runtime requires current signed writer receipt service")}
 seed,d,e:=quietdelivery.ReadFenceRuntimeSeed(os.Getenv("PHARA_QUIET_FENCE_SEED_SHA256"));if e!=nil{return nil,e}
 c:=messenger.OrdinaryMentionRuntimeConfig{Seed:seed,ExpectedSeed:d,OwnerOrigin:"https://app:8445"}
 k,e:=quietdelivery.ReadFenceRuntimeKey("ring-witness-public");if e!=nil{return nil,e};c.WitnessPublic=append([]byte(nil),k[:]...)
 k,e=quietdelivery.ReadFenceRuntimeKey("ring-permit-public");if e!=nil{return nil,e};c.PermitPublic=append([]byte(nil),k[:]...)
 k,e=quietdelivery.ReadMentionRuntimeKey("audience-request");if e!=nil{return nil,e};c.AudienceRequest=append([]byte(nil),k[:]...);clear(k[:]);defer clear(c.AudienceRequest)
 k,e=quietdelivery.ReadMentionRuntimeKey("audience-public");if e!=nil{return nil,e};id:=os.Getenv("PHARA_MENTION_AUDIENCE_KEY_ID");if !platform.ValidKeyID(id){return nil,platform.ErrUnauthorized};c.AudienceKeys=map[string]ed25519.PublicKey{id:append([]byte(nil),k[:]...)}
 addrs,e:=net.InterfaceAddrs();if e!=nil{return nil,e}
 c.TLS.QuietPeerIP,e=platform.QuietRuntimePeer(os.Getenv("PHARA_QUIET_FENCE_WRITER_LISTEN_IP"),os.Getenv("PHARA_MENTION_OWNER_LISTEN_IP"),os.Getenv("PHARA_QUIET_FENCE_WRITER_SUBNET"),addrs);if e!=nil{return nil,e}
 if c.TLS.OwnerSPKI,e=quietdelivery.ReadMentionRuntimeKey("owner-spki");e!=nil{return nil,e}
 if c.TLS.OwnerRootPEM,e=quietdelivery.ReadMentionRuntimeFile("owner-ca.pem");e!=nil{return nil,e}
 if c.TLS.ClientCertPEM,e=quietdelivery.ReadMentionRuntimeFile("messenger-client-cert.pem");e!=nil{return nil,e}
 if c.TLS.ClientKeyPEM,e=quietdelivery.ReadMentionRuntimeFile("messenger-client-key.pem");e!=nil{return nil,e};defer clear(c.TLS.ClientKeyPEM)
 return s.PrepareOrdinaryMentionRuntime(ctx,flag,c)
}
