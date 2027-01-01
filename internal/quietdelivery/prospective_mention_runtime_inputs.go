package quietdelivery

import (
 "bytes"
 "encoding/base64"
 "io"
 "os"
 "path/filepath"
)
func ReadMentionRuntimeFile(name string)([]byte,error){
 switch name{
 case "owner-ca.pem","owner-server-cert.pem","owner-server-key.pem","owner-client-ca.pem","owner-spki","messenger-client-cert.pem","messenger-client-key.pem","messenger-spki","audience-request","audience-signing-seed","audience-public","permit-signing-seed":
 default:return nil,ErrRingReceiverProof
 }
 path:=filepath.Join("/run/secrets","phara_mention_"+name)
 info,e:=os.Lstat(path);if e!=nil||!info.Mode().IsRegular()||info.Mode().Perm()!=0400&&info.Mode().Perm()!=0440||info.Size()<1||info.Size()>65536{return nil,ErrRingReceiverProof}
 f,e:=os.Open(path);if e!=nil{return nil,ErrRingReceiverProof};defer f.Close()
 actual,e:=f.Stat();if e!=nil||!os.SameFile(info,actual)||!actual.Mode().IsRegular()||actual.Mode().Perm()!=info.Mode().Perm(){return nil,ErrRingReceiverProof}
 body,e:=io.ReadAll(io.LimitReader(f,65537));if e!=nil||int64(len(body))!=actual.Size()||len(body)>65536{return nil,ErrRingReceiverProof};return body,nil
}
func ReadMentionRuntimeKey(name string)([32]byte,error){
 var out [32]byte;raw,e:=ReadMentionRuntimeFile(name);if e!=nil{return out,e};defer clear(raw)
 value:=string(bytes.TrimSpace(raw));k,e:=base64.StdEncoding.Strict().DecodeString(value);if e!=nil||len(k)!=32||base64.StdEncoding.EncodeToString(k)!=value||bytes.Equal(k,make([]byte,32)){return out,ErrRingReceiverProof}
 copy(out[:],k);clear(k);return out,nil
}
