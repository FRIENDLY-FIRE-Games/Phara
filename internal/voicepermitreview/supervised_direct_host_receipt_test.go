package voicepermitreview

import (
 "bytes"
 "crypto/ed25519"
 "strings"
 "testing"
 "time"
)
func TestSupervisedDirectHostReceiptExactBinding(t *testing.T){
 now:=time.Unix(1_800_000_000,0).UTC();h:=func(s string)string{return strings.Repeat(s,64)};key:=ed25519.NewKeyFromSeed(bytes.Repeat([]byte{7},32));pub:=key.Public().(ed25519.PublicKey)
 m:=DirectMaintenance{Policy:SupervisedDirectPolicy,ManifestSHA256:h("a"),SchemaSHA256:h("b"),RecoverySHA256:h("c"),RuntimeSHA256:h("d"),SiteCertSHA256:h("e"),AdvertisedIPv4:"8.8.8.8",SiteName:"workspace.example.invalid",DDNSName:"workspace-ddns.example.invalid",StartUnix:now.Add(-time.Minute).Unix(),EndUnix:now.Add(time.Minute).Unix(),ICEUDP:7882,ICETCP:7881};md,ok:=DirectMaintenanceDigest(m);if !ok{t.Fatal("maintenance")}
 p:=DirectInstalledPlan{Maintenance:m,Intent:Intent{Scope:"11111111-1111-4111-8111-111111111111",Channel:"22222222-2222-4222-8222-222222222222",Accounts:[2]int64{1,2},ManifestSHA256:m.ManifestSHA256,MembershipSHA256:h("f"),MaintenanceSHA256:md,StartUnix:m.StartUnix,EndUnix:m.EndUnix},ObserverExpectedSHA256:Digest(pub)}
 r:=DirectHostReceipt{Policy:SupervisedDirectPolicy,ManifestSHA256:m.ManifestSHA256,MaintenanceSHA256:md,RecoverySHA256:m.RecoverySHA256,SchemaSHA256:m.SchemaSHA256,RuntimeSHA256:m.RuntimeSHA256,SourceSHA256:Digest(pub),AdvertisedIPv4:m.AdvertisedIPv4,IdentityVerified:true,RevocationHealthy:true,MeasuredUnix:now.Unix()};out,_:=Sign(DirectHostReceiptDomain,key,r);if _,e:=VerifyDirectHostReceipt(pub,out,p,now);e!=nil{t.Fatal("exact signed host proof denied",e)}
 for _,change:=range []func(*DirectHostReceipt){func(r *DirectHostReceipt){r.TURNEnabled=true},func(r *DirectHostReceipt){r.RevocationHealthy=false},func(r *DirectHostReceipt){r.IdentityVerified=false},func(r *DirectHostReceipt){r.MeasuredUnix-=10},func(r *DirectHostReceipt){r.RuntimeSHA256=h("9")},func(r *DirectHostReceipt){r.RecoverySHA256=h("9")},func(r *DirectHostReceipt){r.SourceSHA256=h("9")},func(r *DirectHostReceipt){r.AdvertisedIPv4="1.1.1.1"}}{bad:=r;change(&bad);out,_:=Sign(DirectHostReceiptDomain,key,bad);if _,e:=VerifyDirectHostReceipt(pub,out,p,now);e==nil{t.Fatal("invalid host proof accepted")}}
 wrong:=ed25519.NewKeyFromSeed(bytes.Repeat([]byte{8},32));out,_=Sign(DirectHostReceiptDomain,wrong,r);if _,e:=VerifyDirectHostReceipt(pub,out,p,now);e==nil{t.Fatal("foreign host signer accepted")}
}
