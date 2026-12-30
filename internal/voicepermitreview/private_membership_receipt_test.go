package voicepermitreview

import (
 "bytes"
 "crypto/ed25519"
 "strings"
 "testing"
 "time"
)
func TestPrivateMembershipReceiptExactFresh(t *testing.T){
 now:=time.Now().UTC();key:=ed25519.NewKeyFromSeed(bytes.Repeat([]byte{80},32));foreign:=ed25519.NewKeyFromSeed(bytes.Repeat([]byte{81},32));pub:=key.Public().(ed25519.PublicKey)
 intent:=Intent{Scope:"11111111-1111-4111-8111-111111111111",Channel:"22222222-2222-4222-8222-222222222222",Accounts:[2]int64{2,3},ManifestSHA256:strings.Repeat("a",64),MembershipSHA256:strings.Repeat("b",64),MaintenanceSHA256:strings.Repeat("c",64),StartUnix:now.Unix()+1,EndUnix:now.Unix()+60}
 receipt:=PrivateMembershipReceipt{Intent:intent,MeasuredUnix:now.Unix()};signed,_:=Sign(PrivateMembershipReceiptDomain,key,receipt);if !VerifyPrivateMembershipReceipt(pub,signed,intent,now){t.Fatal("exact receipt denied")}
 changed:=intent;changed.Accounts[1]=4;if VerifyPrivateMembershipReceipt(pub,signed,changed,now){t.Fatal("different account approved")};changed=intent;changed.MembershipSHA256=strings.Repeat("d",64);if VerifyPrivateMembershipReceipt(pub,signed,changed,now){t.Fatal("changed membership approved")}
 forged,_:=Sign(PrivateMembershipReceiptDomain,foreign,receipt);if VerifyPrivateMembershipReceipt(pub,forged,intent,now){t.Fatal("foreign signer approved")};if VerifyPrivateMembershipReceipt(pub,signed,intent,now.Add(StatusFreshness)){t.Fatal("stale receipt approved")}
 var observed Observation;if VerifyCanonical(ObserverDomain,pub,signed,&observed){t.Fatal("membership receipt promoted to observation")}
}
