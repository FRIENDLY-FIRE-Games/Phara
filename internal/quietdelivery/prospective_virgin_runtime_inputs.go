package quietdelivery

import (
 "bytes"
 "encoding/base64"
 "encoding/hex"
 "encoding/json"
 "io"
 "os"
 "path/filepath"

 "phara/internal/platform"
)
func(p VirginEpochPin) Digest()([32]byte,error){
 if !p.Valid(){return [32]byte{},errFenceWire}
 return fenceHash("phara-prospective-virgin-epoch-operator-config-v1",p)
}
// Fixed protected role files only; secret bytes are not environment or CLI
// arguments. Off callers never access the path. Separate admission TLS from
// later fence/mention runtime; the admitted signing identities are retained.
func ReadVirginEpochRuntimeFile(name string)([]byte,error){
 limit:=int64(65536)
 switch name{
 case "pin.json":limit=4096
 case "owner-signing-seed","ring-witness-seed","ring-permit-public","writer-ca.pem","writer-spki","owner-client-cert.pem","owner-client-key.pem","writer-receipt-seed","ring-witness-public","owner-ca.pem","owner-spki","writer-server-cert.pem","writer-server-key.pem":
 default:return nil,errFenceWire
 }
 path:=filepath.Join("/run/secrets","phara_virgin_epoch_"+name)
 info,e:=os.Lstat(path);if e!=nil||!info.Mode().IsRegular()||!virginRoleFileOwner(info)||info.Mode().Perm()!=0400&&info.Mode().Perm()!=0440||info.Size()<1||info.Size()>limit{return nil,errFenceWire}
 f,e:=os.Open(path);if e!=nil{return nil,errFenceWire};defer f.Close()
 actual,e:=f.Stat();if e!=nil||!os.SameFile(info,actual)||!actual.Mode().IsRegular()||!virginRoleFileOwner(actual)||actual.Mode().Perm()!=info.Mode().Perm(){return nil,errFenceWire}
 raw,e:=io.ReadAll(io.LimitReader(f,limit+1));if e!=nil||int64(len(raw))!=actual.Size()||int64(len(raw))>limit{return nil,errFenceWire};return raw,nil
}
func ReadVirginEpochRuntimeKey(name string)([32]byte,error){
 var out [32]byte;raw,e:=ReadVirginEpochRuntimeFile(name);if e!=nil{return out,e};defer clear(raw)
 value:=string(bytes.TrimSpace(raw));key,e:=base64.StdEncoding.Strict().DecodeString(value);if e!=nil||len(key)!=32||base64.StdEncoding.EncodeToString(key)!=value||bytes.Equal(key,make([]byte,32)){return out,errFenceWire}
 copy(out[:],key);clear(key);return out,nil
}
func parseVirginEpochRuntimePin(raw []byte,expected string)(VirginEpochPin,error){
 var p VirginEpochPin
 d,e:=hex.DecodeString(expected);if e!=nil||len(d)!=32||hex.EncodeToString(d)!=expected||len(raw)>4096||!platform.DecodeStrictJSON(bytes.TrimSpace(raw),&p){return VirginEpochPin{},errFenceWire}
 canonical,e:=json.Marshal(p);if e!=nil||!bytes.Equal(bytes.TrimSpace(raw),canonical){return VirginEpochPin{},errFenceWire}
 got,e:=p.Digest();if e!=nil||!bytes.Equal(got[:],d){return VirginEpochPin{},errFenceWire};return p,nil
}
func ReadVirginEpochRuntimePin(expected string)(VirginEpochPin,error){
 raw,e:=ReadVirginEpochRuntimeFile("pin.json");if e!=nil{return VirginEpochPin{},e};return parseVirginEpochRuntimePin(raw,expected)
}
