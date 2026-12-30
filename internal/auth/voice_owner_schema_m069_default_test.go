//go:build !phara_voice_m069_review

package auth

import "testing"

func TestVoiceOwnerM069ReviewOrdinaryDisabled(t *testing.T){
 s:=&Service{}
 const pin="205c8fad7f4e5b34cd9db15911d817f8f464af6f990500f408a7233488b9cfd3"
 if e:=s.CheckPrivateVoiceOwnerSchemaReview(t.Context(),pin);e==nil{t.Fatal("ordinary schema admitted review pin")}
 if server,e:=s.BuildPrivateVoiceAuthorityM069Review(t.Context(),PrivateVoiceAuthorityReviewInputs{ExpectedSchemaSHA256:pin});e==nil||server!=nil{t.Fatal("ordinary listener constructed")}
 if signed,e:=s.issuePrivateVoicePlanM069Review(t.Context(),PrivateVoicePlanReviewInputs{ExpectedSchemaSHA256:pin});e==nil||len(signed.Payload)!=0{t.Fatal("ordinary M069 plan issued")}
}
