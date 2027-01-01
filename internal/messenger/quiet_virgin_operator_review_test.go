package messenger
import("context";"testing")
func TestVirginEpochWriterDefaultOff(t *testing.T){
 s:=Store{}
 if server,e:=s.PrepareOrdinaryVirginEpochWriter(context.Background(),"0",OrdinaryVirginEpochWriterConfig{});e!=nil||server!=nil{t.Fatal("off touched writer",e)}
 if _,e:=s.PrepareOrdinaryVirginEpochWriter(context.Background(),"1",OrdinaryVirginEpochWriterConfig{});e==nil{t.Fatal("missing writer database accepted")}
}
