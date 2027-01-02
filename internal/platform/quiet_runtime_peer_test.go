package platform

import (
 "net"
 "testing"
)
func TestQuietRuntimePeer(t *testing.T) {
 _,local,_:=net.ParseCIDR("10.218.3.2/29")
 local.IP=net.ParseIP("10.218.3.2").To4()
 valid:=[]net.Addr{local}
 if got,e:=QuietRuntimePeer("10.218.3.2","10.218.3.3","10.218.3.0/29",valid);e!=nil||got!="10.218.3.3"{t.Fatal("valid pinned peer rejected")}
 for _,peer:=range []string{"10.218.3.0","10.218.3.1","10.218.3.2","10.218.3.7","10.218.4.3","127.0.0.1","app","::ffff:10.218.3.3"} {
   if _,e:=QuietRuntimePeer("10.218.3.2",peer,"10.218.3.0/29",valid);e==nil{t.Fatal("invalid peer accepted",peer)}
 }
 _,other,_:=net.ParseCIDR("10.218.3.3/29")
 other.IP=net.ParseIP("10.218.3.3").To4()
 for _,addrs:=range [][]net.Addr{nil,{local,local},{local,other}}{
  if _,e:=QuietRuntimePeer("10.218.3.2","10.218.3.3","10.218.3.0/29",addrs);e==nil{t.Fatal("invalid local interfaces accepted")}
 }
}