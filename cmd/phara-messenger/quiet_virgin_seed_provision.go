package main

import (
 "context"
 "errors"
 "os"
 "phara/internal/messenger"
 "phara/internal/platform"
 "phara/internal/quietdelivery"
)

// Explicit role-local command. No ordinary public service, worker, listener or
// role provisioning is started. Flags are a local guard, not a proof of remote
// service state; the current exact writer DB ledger is independently checked.
func provisionWriterQuietSeed(ctx context.Context,store messenger.Store)error{
 deny:=errors.New("committed writer seed provisioning unavailable")
 if store.DB==nil{return deny}
 for _,name:=range []string{"PHARA_QUIET_VIRGIN_WRITER_ENABLED","PHARA_QUIET_FENCE_WRITER_ENABLED","PHARA_MESSENGER_MENTION_RUNTIME_ENABLED","PHARA_CHANNEL_MENTIONS_ENABLED"}{if platform.Env(name,"0")!="0"{return deny}}
 return quietdelivery.ProvisionCommittedVirginSeed(ctx,os.Getenv("PHARA_QUIET_VIRGIN_EPOCH_PIN_SHA256"),os.Getenv("PHARA_QUIET_VIRGIN_SEED_SHA256"),func(ctx context.Context,pin quietdelivery.VirginEpochPin,expected [32]byte)(quietdelivery.ProspectiveFenceSeed,error){
  if pin.Binding.Scope!=store.Scope{return quietdelivery.ProspectiveFenceSeed{},deny};return store.ReadCommittedVirginWriterSeed(ctx,pin,expected)
 })
}