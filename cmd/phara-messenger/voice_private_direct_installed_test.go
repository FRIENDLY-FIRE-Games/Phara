package main

import (
 "context"
 "testing"
 "phara/internal/messenger"
)
func TestVoiceSupervisedDirectStartupDefaultAndConflict(t *testing.T){
 for _,x:=range []struct{env map[string]string;want string}{{map[string]string{},"off"},{map[string]string{"PHARA_VOICE_SUPERVISED_DIRECT_REQUESTED":"true"},"supervised-direct-authority-unavailable"},{map[string]string{"PHARA_VOICE_SUPERVISED_DIRECT_REQUESTED":"true","PHARA_VOICE_CANARY_REQUESTED":"true"},"configuration-invalid"},{map[string]string{"PHARA_VOICE_SUPERVISED_DIRECT_REQUESTED":"true","PHARA_VOICE_ENABLED":"true"},"configuration-invalid"},{map[string]string{"PHARA_VOICE_SUPERVISED_DIRECT_REQUESTED":"yes"},"configuration-invalid"}}{get:=func(k string)string{return x.env[k]};if installedVoiceDirectProvider("11111111-1111-4111-8111-111111111111",get)!=nil{t.Fatal("ordinary missing private installation produced provider")};if got:=configureVoiceStartupWithDirect(context.Background(),&messenger.Server{},get,nil,nil);got!=x.want{t.Fatal("mode mismatch",got)}}
}
