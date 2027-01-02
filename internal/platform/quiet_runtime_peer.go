package platform

import (
 "net"
 "net/netip"
)

// QuietRuntimePeer requires the exact local interface and one distinct private peer in the reviewed /29.
func QuietRuntimePeer(ownerRaw,writerRaw,subnetRaw string,addrs []net.Addr)(string,error){
 owner,e:=netip.ParseAddr(ownerRaw);if e!=nil||!owner.Is4()||!owner.IsPrivate()||owner.String()!=ownerRaw{return "",errPrivateMTLSReview}
 writer,e:=netip.ParseAddr(writerRaw);if e!=nil||!writer.Is4()||!writer.IsPrivate()||writer.String()!=writerRaw||owner==writer{return "",errPrivateMTLSReview}
 p,e:=netip.ParsePrefix(subnetRaw);if e!=nil||!p.Addr().Is4()||!p.Addr().IsPrivate()||p.Bits()!=29||p.Masked()!=p||p.String()!=subnetRaw||!p.Contains(owner)||!p.Contains(writer){return "",errPrivateMTLSReview}
 base:=p.Addr();broadcast:=base;for i:=0;i<7;i++{broadcast=broadcast.Next()}
 if owner==base||owner==base.Next()||owner==broadcast||writer==base||writer==base.Next()||writer==broadcast{return "",errPrivateMTLSReview}
 count:=0;for _,a:=range addrs{v,e:=netip.ParsePrefix(a.String());if e!=nil{continue};if v.Addr()==writer{return "",errPrivateMTLSReview};if v.Addr()==owner&&v.Bits()==29&&v.Masked()==p{count++}else if p.Contains(v.Addr()){return "",errPrivateMTLSReview}}
 if count!=1{return "",errPrivateMTLSReview};return writer.String(),nil
}
