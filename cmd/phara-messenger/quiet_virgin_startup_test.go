package main
import("context";"testing")
func TestVirginEpochWriterProtectedStartupDefaultOff(t *testing.T){
 t.Setenv("PHARA_QUIET_VIRGIN_WRITER_ENABLED","0")
 stop,e:=startOrdinaryVirginEpochWriter(context.Background(),nil);if e!=nil||stop==nil{t.Fatal("off read service or secrets",e)};stop()
 t.Setenv("PHARA_QUIET_VIRGIN_WRITER_ENABLED","yes")
 if _,e=startOrdinaryVirginEpochWriter(context.Background(),nil);e==nil{t.Fatal("invalid enable accepted")}
}
