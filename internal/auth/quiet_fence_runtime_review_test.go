package auth

import (
 "context"
 "testing"
 "phara/internal/platform"
)
func TestOrdinaryQuietFenceDeliveryDefaultOff(t *testing.T){
 var s *Service
 stop,e:=s.StartOrdinaryQuietFenceDelivery(context.Background(),"0",platform.PrivateMTLSConfigReview{})
 if e!=nil||stop==nil{t.Fatal("off must be inert",e)};stop()
 if _,e=s.StartOrdinaryQuietFenceDelivery(context.Background(),"1",platform.PrivateMTLSConfigReview{});e==nil{t.Fatal("enabled without existing owner authority")}
 if _,e=s.StartOrdinaryQuietFenceDelivery(context.Background(),"yes",platform.PrivateMTLSConfigReview{});e==nil{t.Fatal("invalid flag")}
}
