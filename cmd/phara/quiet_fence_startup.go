package main

import (
 "context"
 "errors"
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
 if c.OwnerRootPEM,e=quietdelivery.ReadFenceRuntimeFile("writer-ca.pem");e!=nil{return nil,e}
 if c.ClientCertPEM,e=quietdelivery.ReadFenceRuntimeFile("owner-client-cert.pem");e!=nil{return nil,e}
 if c.ClientKeyPEM,e=quietdelivery.ReadFenceRuntimeFile("owner-client-key.pem");e!=nil{return nil,e};defer clear(c.ClientKeyPEM)
 if c.OwnerSPKI,e=quietdelivery.ReadFenceRuntimeKey("writer-spki");e!=nil{return nil,e}
 return s.StartOrdinaryQuietFenceDelivery(ctx,flag,c)
}
