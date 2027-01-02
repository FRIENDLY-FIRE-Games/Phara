package main

import (
 "context"
 "errors"
 "net"
 "os"
 "phara/internal/auth"
 "phara/internal/platform"
 "phara/internal/quietdelivery"
)
func startOrdinaryQuietFenceDelivery(ctx context.Context,s *auth.Service)(func(),error){
 flag:=envOr("PHARA_QUIET_FENCE_DELIVERY_ENABLED","0")
 if flag=="0"{return s.StartOrdinaryQuietFenceDelivery(ctx,flag,platform.PrivateMTLSConfigReview{})}
 if flag!="1"{return nil,errors.New("invalid quiet fence delivery flag")}
 var c platform.PrivateMTLSConfigReview
 var e error
 addrs,e:=net.InterfaceAddrs();if e!=nil{return nil,e}
 c.QuietPeerIP,e=platform.QuietRuntimePeer(os.Getenv("PHARA_MENTION_OWNER_LISTEN_IP"),os.Getenv("PHARA_QUIET_FENCE_WRITER_LISTEN_IP"),os.Getenv("PHARA_MENTION_OWNER_SUBNET"),addrs);if e!=nil{return nil,e}
 if c.OwnerRootPEM,e=quietdelivery.ReadFenceRuntimeFile("writer-ca.pem");e!=nil{return nil,e}
 if c.ClientCertPEM,e=quietdelivery.ReadFenceRuntimeFile("owner-client-cert.pem");e!=nil{return nil,e}
 if c.ClientKeyPEM,e=quietdelivery.ReadFenceRuntimeFile("owner-client-key.pem");e!=nil{return nil,e};defer clear(c.ClientKeyPEM)
 if c.OwnerSPKI,e=quietdelivery.ReadFenceRuntimeKey("writer-spki");e!=nil{return nil,e}
 return s.StartOrdinaryQuietFenceDelivery(ctx,flag,c)
}
