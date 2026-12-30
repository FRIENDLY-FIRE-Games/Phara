package main

import (
 "bytes"
 "context"
 "errors"
 "net/http"
 "net/http/httptest"
 "testing"
 "github.com/jackc/pgx/v5/pgxpool"
 "phara/internal/messenger"
 "phara/internal/voicepermitreview"
)

type startupFixtureIdentity struct{}
func(startupFixtureIdentity)Check(context.Context,string)(bool,error){return false,nil}
func startupFixtureServer()*messenger.Server{return &messenger.Server{Store:messenger.Store{Scope:"11111111-1111-4111-8111-111111111111",DB:&pgxpool.Pool{}},Identity:startupFixtureIdentity{}}}
func startupFixtureEnv(legacy,canary string)func(string)string{return func(k string)string{switch k{case "PHARA_VOICE_ENABLED":return legacy;case "PHARA_VOICE_CANARY_REQUESTED":return canary;default:return ""}}}
func TestVoiceStartupReviewDefaultOffNoLegacyFallback(t *testing.T){
 for _,tc:=range []struct{name,legacy,canary,want string}{
  {"empty","","","off"},{"explicit-off","false","false","off"},{"legacy-only","true","","legacy-voice-disabled"},{"legacy-canary-conflict","true","true","configuration-invalid"},{"malformed-legacy","TRUE","","configuration-invalid"},{"malformed-canary","","1","configuration-invalid"},{"missing-provider","false","true","canary-authority-unavailable"},
 }{t.Run(tc.name,func(t *testing.T){s:=startupFixtureServer();if got:=configureVoiceStartup(t.Context(),s,startupFixtureEnv(tc.legacy,tc.canary),nil);got!=tc.want||s.Voice!=nil||s.VoiceMedia!=nil{t.Fatalf("unexpected startup mode %s",got)};r:=httptest.NewRecorder();s.Handler().ServeHTTP(r,httptest.NewRequest(http.MethodGet,"/healthz",nil));if r.Code!=200{t.Fatal("disabled voice disrupted text service health")}})}
}
func TestVoiceStartupReviewProviderFailureFreshProcess(t *testing.T){
 s:=startupFixtureServer();var seen []messenger.VoiceCanaryStartupRequest
 provider:=func(_ context.Context,r messenger.VoiceCanaryStartupRequest)(messenger.VoiceCanaryStartupInputs,error){seen=append(seen,r);return messenger.VoiceCanaryStartupInputs{},errors.New("synthetic unavailable")}
 for range 2{if got:=configureVoiceStartup(t.Context(),s,startupFixtureEnv("false","true"),provider);got!="canary-validation-failed"||s.Voice!=nil||s.VoiceMedia!=nil{t.Fatal("failed canary fallback")}}
 if len(seen)!=2||seen[0].Scope!=s.Store.Scope||!voicepermitreview.ReviewHash(seen[0].InstanceNonceSHA256)||!voicepermitreview.ReviewHash(seen[1].InstanceNonceSHA256)||seen[0].InstanceNonceSHA256==seen[1].InstanceNonceSHA256||len(seen[0].RuntimePublicKey)!=32||len(seen[1].RuntimePublicKey)!=32||bytes.Equal(seen[0].RuntimePublicKey,seen[1].RuntimePublicKey){t.Fatal("startup reused runtime process identity")}
 for _,v:=range []struct{legacy,canary string}{{"true","true"},{"false","false"},{"true","false"}}{configureVoiceStartup(t.Context(),s,startupFixtureEnv(v.legacy,v.canary),provider)};if len(seen)!=2{t.Fatal("provider invoked outside exact canary request")}
}
