package messenger

import(
 "context"
 "net/http"
 "net/http/httptest"
 "testing"
 "phara/internal/platform"
)

func TestVoiceCanaryStartupReviewSocialNotAvailable(t *testing.T){
 v,_,_,_:=canaryFixture(t);server:=Server{Voice:v};social:=voiceSocialServer{server:server}
 cap:=platform.Capability{Subject:1};r:=httptest.NewRequest(http.MethodPost,"/api/messenger/v1/voice/room/ring/2",nil);w:=httptest.NewRecorder()
 if _,ok:=social.current(w,r,cap,"fixture");ok||w.Code!=http.StatusServiceUnavailable{t.Fatal("optional social dispatch allowed in accepted audio canary")}
 // The ordinary controller remains a distinct path used by historical
 // synthetic social tests, not implicitly converted to canary/DND policy.
 if !server.voiceCanaryOnly()|| (Server{}).voiceCanaryOnly()|| (Server{Voice:&VoiceController{}}).voiceCanaryOnly(){t.Fatal("canary-only policy not scoped")}
 if e:=(&Server{}).StartVoiceCanary(context.Background(),nil);e==nil{t.Fatal("missing authority provider accepted")}
}
