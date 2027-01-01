package quietdelivery

import (
 "bytes"
 "encoding/json"
 "testing"
 "phara/internal/platform"
)
func TestProspectiveFenceRuntimeStrictWire(t *testing.T){
 v:=ProspectiveFenceRuntimeRequest{Signature:bytes.Repeat([]byte{7},64)}
 raw,e:=json.Marshal(v);if e!=nil{t.Fatal(e)}
 var got ProspectiveFenceRuntimeRequest
 if !exactFenceRuntimeJSON(bytes.NewReader(raw),&got)||!bytes.Equal(got.Signature,v.Signature){t.Fatal("canonical typed wire rejected")}
 for _,bad:=range [][]byte{append([]byte(" "),raw...),append(append([]byte(nil),raw...),[]byte("\n")...),[]byte("{}"),[]byte("{\"Envelope\":{},\"Envelope\":{},\"Signature\":null}"),bytes.Repeat([]byte("x"),prospectiveFenceRuntimeLimit+1)}{
  if exactFenceRuntimeJSON(bytes.NewReader(bad),&got){t.Fatal("noncanonical/ambiguous wire accepted")}
 }
 if c,e:=NewProspectiveFenceRuntimeClient(ProspectiveFenceSeed{},platform.PrivateMTLSConfigReview{});e==nil||c!=nil{t.Fatal("empty seed client accepted")}
 // Even correctly formed HTTP cannot apply without actual verified TLS peer.
 if fenceRuntimePeer(nil,[32]byte{1}){t.Fatal("absent TLS peer accepted")}
}
