package quietdelivery
import("encoding/hex";"encoding/json";"testing";"phara/internal/platform")
func TestVirginEpochRuntimePinCanonical(t *testing.T){
 p:=VirginEpochPin{Binding:ProspectiveFenceBinding{Scope:platform.RandomID(),Incarnation:platform.RandomID(),DeliveryEpoch:platform.RandomID(),WriterInstance:platform.RandomID()},OwnerKey:[32]byte{1},WriterKey:[32]byte{2},ReleaseDigest:[32]byte{3}}
 d,e:=p.Digest();if e!=nil{t.Fatal(e)};pin:=hex.EncodeToString(d[:]);raw,e:=json.Marshal(p);if e!=nil{t.Fatal(e)}
 if got,e:=parseVirginEpochRuntimePin(raw,pin);e!=nil||got!=p{t.Fatal("valid pinned config",e)}
 altered:=p;altered.Binding.WriterInstance=platform.RandomID();other,_:=json.Marshal(altered)
 if _,e=parseVirginEpochRuntimePin(other,pin);e==nil{t.Fatal("altered config accepted")}
 if _,e=parseVirginEpochRuntimePin(raw,"00"+pin[2:]);e==nil&&pin[:2]!="00"{t.Fatal("wrong pin accepted")}
 if _,e=parseVirginEpochRuntimePin([]byte(`{"Binding":{},"OwnerKey":[],"WriterKey":[],"ReleaseDigest":[]}`),pin);e==nil{t.Fatal("invalid shapes accepted")}
}
