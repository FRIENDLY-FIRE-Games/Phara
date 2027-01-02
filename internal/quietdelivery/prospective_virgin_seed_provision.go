package quietdelivery

// Explicit role-local provisioning from independently approved committed
// evidence. No stdout payload, HTTP, key generation, role changes or DB writes.
import (
 "context"
 "encoding/hex"
 "encoding/json"
 "errors"
)

var errVirginSeedProvision=errors.New("protected committed virgin seed provisioning unavailable")
const virginSeedProvisionMax=1<<20

func approvedVirginSeedDigest(value string)([32]byte,error){
 var out [32]byte
 raw,e:=hex.DecodeString(value);if e!=nil||len(raw)!=32||hex.EncodeToString(raw)!=value{return out,errVirginSeedProvision};copy(out[:],raw);if out==([32]byte{}){return out,errVirginSeedProvision};return out,nil
}

func canonicalCommittedVirginSeed(pin VirginEpochPin,expected [32]byte,seed ProspectiveFenceSeed)([]byte,error){
 if expected==([32]byte{})||!pin.seed(seed){return nil,errVirginSeedProvision}
 d,e:=seed.Digest();if e!=nil||d!=expected{return nil,errVirginSeedProvision}
 raw,e:=json.Marshal(seed);if e!=nil||len(raw)<1||len(raw)>virginSeedProvisionMax{return nil,errVirginSeedProvision};return raw,nil
}

type CommittedVirginSeedReader func(context.Context,VirginEpochPin,[32]byte)(ProspectiveFenceSeed,error)

// Only the explicitly selected local owner/writer command calls this helper.
// The separately reviewed runtime-role pin and the approved actual committed
// seed digest are independent inputs. The typed DB reader is authoritative;
// the output helper never accepts an arbitrary file path or caller payload.
func ProvisionCommittedVirginSeed(ctx context.Context,pinDigest,seedDigest string,read CommittedVirginSeedReader)error{
 if ctx.Err()!=nil||read==nil{return errVirginSeedProvision}
 expected,e:=approvedVirginSeedDigest(seedDigest);if e!=nil{return e}
 pin,e:=ReadVirginEpochRuntimePin(pinDigest);if e!=nil{return errVirginSeedProvision}
 seed,e:=read(ctx,pin,expected);if e!=nil||ctx.Err()!=nil{return errVirginSeedProvision}
 raw,e:=canonicalCommittedVirginSeed(pin,expected,seed);if e!=nil{return e};defer clear(raw)
 if ctx.Err()!=nil{return errVirginSeedProvision};return writeProtectedVirginSeed(ctx,raw)
}