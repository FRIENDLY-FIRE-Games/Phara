package messenger
import (
 "context"
 "net/http"
 "net/http/httptest"
 "testing"
 "phara/internal/platform"
)
func TestMentionBrokerNoHistoryBoundedOneShot(t *testing.T){
 b:=newMentionSourceBroker();binding:=mentionReviewAudienceBinding{Scope:platform.RandomID(),Incarnation:platform.RandomID(),Viewer:11};target:=mentionCommittedTarget{Dispatch:platform.RandomID(),Recipient:7}
 b.offer("fixture",binding,[]mentionCommittedTarget{target})
 slot:=b.reserve(7);if slot==nil||b.reserve(7)!=nil{t.Fatal("one slot per account")}
 b.offer("fixture",binding,[]mentionCommittedTarget{target});select{case <-slot.event:t.Fatal("unarmed received");default:}
 if !b.arm(slot){t.Fatal("arm")}
 b.offer("fixture",binding,[]mentionCommittedTarget{target});b.offer("fixture",binding,[]mentionCommittedTarget{{Dispatch:platform.RandomID(),Recipient:7}})
 select{case v:=<-slot.event:if v.target!=target{t.Fatal("wrong original event")};default:t.Fatal("missing original event")}
 select{case <-slot.event:t.Fatal("duplicate/queued second event");default:}
 b.release(slot);newSlot:=b.reserve(7);if newSlot==nil||!b.arm(newSlot){t.Fatal("new slot")};select{case <-newSlot.event:t.Fatal("old event replay");default:}
 for i:=0;i<mentionBrokerMax-1;i++{if b.reserve(int64(100+i))==nil{t.Fatal("unexpected global cap")}};if b.reserve(99999)!=nil{t.Fatal("global slot bound")}
}
func TestOrdinaryMentionReviewRuntimeDefaultOff(t *testing.T){
 s:=&Server{};stop,e:=s.PrepareOrdinaryMentionRuntime(context.Background(),"0",OrdinaryMentionRuntimeConfig{});if e!=nil||stop==nil||s.mentionRuntime!=nil{t.Fatal("default not inert",e)};stop()
 if _,e=s.PrepareOrdinaryMentionRuntime(context.Background(),"1",OrdinaryMentionRuntimeConfig{});e==nil{t.Fatal("enabled without actual config")}
 w:=httptest.NewRecorder();s.Handler().ServeHTTP(w,httptest.NewRequest(http.MethodGet,ordinaryMentionReceiverPath,nil));if w.Code!=404{t.Fatal("ordinary default route",w.Code)}
}
