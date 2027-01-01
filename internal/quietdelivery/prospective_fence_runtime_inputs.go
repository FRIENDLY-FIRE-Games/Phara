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
// Fixed role-specific protected files. Neither caller reads when opt-in off.
func ReadFenceRuntimeFile(name string)([]byte,error){
 limit:=int64(65536)
 switch name{
 case "seed.json":limit=1<<20
 case "owner-client-cert.pem","owner-client-key.pem","writer-ca.pem","writer-spki","writer-server-cert.pem","writer-server-key.pem","owner-ca.pem","owner-spki","writer-receipt-seed","ring-witness-public","ring-permit-public":
 default:return nil,errProspectiveFenceRuntime
 }
 path:=filepath.Join("/run/secrets","phara_quiet_fence_"+name)
 info,e:=os.Lstat(path);if e!=nil||!info.Mode().IsRegular()||info.Mode().Perm()!=0400&&info.Mode().Perm()!=0440||info.Size()<1||info.Size()>limit{return nil,errProspectiveFenceRuntime}
 f,e:=os.Open(path);if e!=nil{return nil,errProspectiveFenceRuntime};defer f.Close()
 actual,e:=f.Stat();if e!=nil||!os.SameFile(info,actual)||!actual.Mode().IsRegular()||actual.Mode().Perm()!=info.Mode().Perm(){return nil,errProspectiveFenceRuntime}
 raw,e:=io.ReadAll(io.LimitReader(f,limit+1));if e!=nil||int64(len(raw))!=actual.Size()||int64(len(raw))>limit{return nil,errProspectiveFenceRuntime};return raw,nil
}
func ReadFenceRuntimeKey(name string)([32]byte,error){
 var out [32]byte;raw,e:=ReadFenceRuntimeFile(name);if e!=nil{return out,e};defer clear(raw)
 value:=string(bytes.TrimSpace(raw));key,e:=base64.StdEncoding.Strict().DecodeString(value);if e!=nil||len(key)!=32||base64.StdEncoding.EncodeToString(key)!=value||bytes.Equal(key,make([]byte,32)){return out,errProspectiveFenceRuntime}
 copy(out[:],key);clear(key);return out,nil
}
func ReadFenceRuntimeSeed(pin string)(ProspectiveFenceSeed,[32]byte,error){
 var s ProspectiveFenceSeed;var d [32]byte
 p,e:=hex.DecodeString(pin);if e!=nil||len(p)!=32||hex.EncodeToString(p)!=pin{return s,d,errProspectiveFenceRuntime};copy(d[:],p)
 raw,e:=ReadFenceRuntimeFile("seed.json");if e!=nil||!platform.DecodeStrictJSON(bytes.TrimSpace(raw),&s){return s,d,errProspectiveFenceRuntime}
 canonical,e:=json.Marshal(s);if e!=nil||!bytes.Equal(bytes.TrimSpace(raw),canonical){return s,d,errProspectiveFenceRuntime}
 got,e:=s.Digest();if e!=nil||got!=d{return s,d,errProspectiveFenceRuntime};return s,d,nil
}
