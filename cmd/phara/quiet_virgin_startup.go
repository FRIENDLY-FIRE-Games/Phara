package main

import(
 "context"
 "crypto/ed25519"
 "errors"
 "os"
 "time"
 "phara/internal/auth"
 "phara/internal/platform"
 "phara/internal/quietdelivery"
)
var errVirginOwnerStartup=errors.New("protected virgin epoch owner operator unavailable")
func startOrdinaryVirginEpochOwner(ctx context.Context,s *auth.Service)(func(),error){
 off:=func(){};flag:=envOr("PHARA_QUIET_VIRGIN_OWNER_ENABLED","0")
 if flag=="0"{return off,nil}
 if flag!="1"||s==nil{return nil,errVirginOwnerStartup}
 for _,name:=range []string{"PHARA_WORKSPACE_ALERTS_ENABLED","PHARA_QUIET_FENCE_DELIVERY_ENABLED","PHARA_MENTION_OWNER_ENABLED","PHARA_WORKSPACE_QUIET_CONTROL_ENABLED"}{if envOr(name,"0")!="0"{return nil,errVirginOwnerStartup}}
 scope,e:=platform.ScopeEnv();if e!=nil{return nil,errVirginOwnerStartup}
 pin,e:=quietdelivery.ReadVirginEpochRuntimePin(os.Getenv("PHARA_QUIET_VIRGIN_EPOCH_PIN_SHA256"));if e!=nil||pin.Binding.Scope!=scope{return nil,errVirginOwnerStartup}
 key,e:=platform.SecretEnv("PHARA_PLATFORM_PUBLIC_KEY");if e!=nil{return nil,errVirginOwnerStartup}
 id:=os.Getenv("PHARA_PLATFORM_SIGNING_KEY_ID");if !platform.ValidKeyID(id){return nil,errVirginOwnerStartup}
 tickets:=platform.Verifier{Scope:scope,Audience:"messenger",Keys:map[string]ed25519.PublicKey{id:key},KeyNotAfter:map[string]time.Time{}}
 previous,prior,until,e:=platform.PreviousKey("PHARA_PLATFORM_PREVIOUS_PUBLIC_KEY",id,time.Now());if e!=nil{return nil,errVirginOwnerStartup};if previous!=""{tickets.Keys[previous]=prior;tickets.KeyNotAfter[previous]=until}
 c:=auth.OrdinaryVirginEpochOwnerConfig{Pin:pin,Tickets:tickets}
 k,e:=quietdelivery.ReadVirginEpochRuntimeKey("owner-signing-seed");if e!=nil{return nil,e};c.OwnerKey=ed25519.NewKeyFromSeed(k[:]);clear(k[:]);defer clear(c.OwnerKey)
 k,e=quietdelivery.ReadVirginEpochRuntimeKey("ring-witness-seed");if e!=nil{return nil,e};c.WitnessKey=ed25519.NewKeyFromSeed(k[:]);clear(k[:]);defer clear(c.WitnessKey)
 k,e=quietdelivery.ReadVirginEpochRuntimeKey("ring-permit-public");if e!=nil{return nil,e};c.PermitPublic=append([]byte(nil),k[:]...)
 if c.WriterTLS.OwnerRootPEM,e=quietdelivery.ReadVirginEpochRuntimeFile("writer-ca.pem");e!=nil{return nil,e}
 if c.WriterTLS.OwnerSPKI,e=quietdelivery.ReadVirginEpochRuntimeKey("writer-spki");e!=nil{return nil,e}
 if c.WriterTLS.ClientCertPEM,e=quietdelivery.ReadVirginEpochRuntimeFile("owner-client-cert.pem");e!=nil{return nil,e}
 if c.WriterTLS.ClientKeyPEM,e=quietdelivery.ReadVirginEpochRuntimeFile("owner-client-key.pem");e!=nil{return nil,e};defer clear(c.WriterTLS.ClientKeyPEM)
 return s.ConfigureOrdinaryVirginEpochOperator(ctx,flag,c)
}
