package auth

import (
 "net/http"
 "net/http/httptest"
 "testing"
)
func TestWorkspaceQuietControlDefaultOffAndStrictChange(t *testing.T){
 s:=&Service{}
 if e:=s.ConfigureOrdinaryWorkspaceQuietControl("0");e!=nil{t.Fatal(e)}
 if e:=s.ConfigureOrdinaryWorkspaceQuietControl("1");e==nil{t.Fatal("must require real runtime and alert authority")}
 if s.currentWorkspaceQuietCapability(&ordinaryWorkspaceAlertCapability{Version:1,Account:7,Scope:"x"})!=nil{t.Fatal("off capability")}
 mux:=http.NewServeMux();s.registerOrdinaryWorkspaceQuietControl(mux);w:=httptest.NewRecorder();mux.ServeHTTP(w,httptest.NewRequest("GET",ordinaryWorkspaceQuietRoute,nil));if w.Code!=404{t.Fatal("off route")}
 good:=`{"globalGeneration":1,"recipientGeneration":1,"globalVersion":1,"personalVersion":0,"availabilityRevision":1,"overridden":true,"schedule":{"enabled":true,"zone":"UTC","startMinute":60,"endMinute":120}}`
 if _,e:=parseWorkspaceQuietChange([]byte(good));e!=nil{t.Fatal(e)}
 for _,bad:=range []string{"{}",good[:len(good)-1]+`,"mode":"dnd"}`,`{"globalGeneration":1,"globalGeneration":2}`,`{"globalGeneration":1,"recipientGeneration":1,"globalVersion":1,"personalVersion":0,"availabilityRevision":1,"overridden":false,"schedule":{"enabled":true,"zone":"UTC","startMinute":60,"endMinute":120}}`,`{"globalGeneration":1,"recipientGeneration":1,"globalVersion":1,"personalVersion":0,"availabilityRevision":null,"overridden":true,"schedule":{"enabled":true,"zone":"UTC","startMinute":60,"endMinute":120}}`}{if _,e:=parseWorkspaceQuietChange([]byte(bad));e==nil{t.Fatal("invalid request accepted")}}
}
