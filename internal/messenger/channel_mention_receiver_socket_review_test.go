package messenger
import (
 "encoding/json"
 "testing"
 "phara/internal/platform"
)
func TestMentionReceiverExactSameSocketAck(t *testing.T){
 frame:=mentionReceiverFrame{Type:"mention.receiver.delivery.v2",Connection:platform.RandomID(),Challenge:platform.RandomID(),Dispatch:platform.RandomID(),Nonce:platform.RandomID(),Channel:platform.RandomID(),Message:platform.RandomID(),Reasons:mentionReviewHere}
 ack:=mentionReceiverAck{Type:"mention.receiver.ack.v2",Connection:frame.Connection,Challenge:frame.Challenge,Dispatch:frame.Dispatch,Nonce:frame.Nonce};raw,_:=json.Marshal(ack)
 if !validMentionReceiverAck(raw,frame){t.Fatal("exact ACK rejected")}
 for i:=0;i<5;i++{v:=ack;switch i{case 0:v.Type="ring.receiver.ack.v2";case 1:v.Connection=platform.RandomID();case 2:v.Challenge=platform.RandomID();case 3:v.Dispatch=platform.RandomID();case 4:v.Nonce=platform.RandomID()};b,_:=json.Marshal(v);if validMentionReceiverAck(b,frame){t.Fatal("foreign ACK accepted")}}
 if validMentionReceiverAck(append(raw,'\n'),frame){t.Fatal("noncanonical ACK")}
}
