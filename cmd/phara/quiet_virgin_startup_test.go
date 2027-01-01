package main
import("context";"testing")
func TestVirginEpochOwnerProtectedStartupDefaultOff(t *testing.T){
 t.Setenv("PHARA_QUIET_VIRGIN_OWNER_ENABLED","0")
 stop,e:=startOrdinaryVirginEpochOwner(context.Background(),nil);if e!=nil||stop==nil{t.Fatal("off read service or secrets",e)};stop()
 t.Setenv("PHARA_QUIET_VIRGIN_OWNER_ENABLED","yes")
 if _,e=startOrdinaryVirginEpochOwner(context.Background(),nil);e==nil{t.Fatal("invalid enable accepted")}
}
