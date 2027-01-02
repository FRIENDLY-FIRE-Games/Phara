package main

import (
 "context"
 "errors"
 "os"
 "phara/internal/auth"
 "phara/internal/platform"
 "phara/internal/quietdelivery"
)

// A separately selected local command, never ordinary startup or HTTP. All
// owner admission/delivery flags must be off; the operator must also have
// disabled those modes in the actually running services before provisioning.
func provisionOwnerQuietSeed(ctx context.Context,s *auth.Service)error{
 deny:=errors.New("committed owner seed provisioning unavailable")
 if s==nil{return deny}
 for _,name:=range []string{"PHARA_QUIET_VIRGIN_OWNER_ENABLED","PHARA_WORKSPACE_ALERTS_ENABLED","PHARA_QUIET_FENCE_DELIVERY_ENABLED","PHARA_MENTION_OWNER_ENABLED","PHARA_WORKSPACE_QUIET_CONTROL_ENABLED"}{if envOr(name,"0")!="0"{return deny}}
 scope,e:=platform.ScopeEnv();if e!=nil{return deny}
 return quietdelivery.ProvisionCommittedVirginSeed(ctx,os.Getenv("PHARA_QUIET_VIRGIN_EPOCH_PIN_SHA256"),os.Getenv("PHARA_QUIET_VIRGIN_SEED_SHA256"),func(ctx context.Context,pin quietdelivery.VirginEpochPin,expected [32]byte)(quietdelivery.ProspectiveFenceSeed,error){
  if pin.Binding.Scope!=scope{return quietdelivery.ProspectiveFenceSeed{},deny};return s.ReadCommittedVirginOwnerSeed(ctx,pin,expected)
 })
}