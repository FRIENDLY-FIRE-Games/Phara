package main
import("context";"net";"testing")
func TestVirginEpochOwnerProtectedStartupDefaultOff(t *testing.T){
 t.Setenv("PHARA_QUIET_VIRGIN_OWNER_ENABLED","0")
 stop,e:=startOrdinaryVirginEpochOwner(context.Background(),nil);if e!=nil||stop==nil{t.Fatal("off read service or secrets",e)};stop()
 t.Setenv("PHARA_QUIET_VIRGIN_OWNER_ENABLED","yes")
 if _,e=startOrdinaryVirginEpochOwner(context.Background(),nil);e==nil{t.Fatal("invalid enable accepted")}
}

type virginFixtureAddress string
func(a virginFixtureAddress) Network()string{return "ip"}
func(a virginFixtureAddress) String()string{return string(a)}
func TestVirginEpochOwnerDedicatedPeer(t *testing.T){
 good:=[]net.Addr{virginFixtureAddress("127.0.0.1/8"),virginFixtureAddress("172.22.0.2/24"),virginFixtureAddress("172.31.0.2/29")}
 if v,e:=virginOwnerWriterPeer("172.31.0.2","172.31.0.3","172.31.0.0/29",good);e!=nil||v!="172.31.0.3"{t.Fatal("exact private peer rejected",e)}
 for _,tc:=range []struct{owner,writer,subnet string}{{"172.31.0.2","172.31.0.2","172.31.0.0/29"},{"172.31.0.1","172.31.0.3","172.31.0.0/29"},{"172.31.0.2","172.31.0.1","172.31.0.0/29"},{"172.31.0.2","172.31.0.7","172.31.0.0/29"},{"172.31.0.2","172.31.1.3","172.31.0.0/29"},{"172.31.0.2","8.8.8.8","172.31.0.0/29"},{"172.31.0.2","172.31.0.3","172.31.0.0/24"},{"172.31.0.2","172.31.0.3","172.31.0.1/29"},{"172.31.0.2","messenger","172.31.0.0/29"}}{if _,e:=virginOwnerWriterPeer(tc.owner,tc.writer,tc.subnet,good);e==nil{t.Errorf("invalid binding accepted: %+v",tc)}}
 for _,bad:=range [][]net.Addr{nil,good[:2],append(append([]net.Addr(nil),good...),virginFixtureAddress("172.31.0.2/29")),append(append([]net.Addr(nil),good...),virginFixtureAddress("172.31.0.3/29")),append(append([]net.Addr(nil),good...),virginFixtureAddress("172.31.0.4/29"))}{if _,e:=virginOwnerWriterPeer("172.31.0.2","172.31.0.3","172.31.0.0/29",bad);e==nil{t.Error("ambiguous/missing interface accepted")}}
}