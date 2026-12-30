package main

import "testing"

func TestVoicePrivateInstalledReviewDefaultNoProvider(t *testing.T){
 scope:="11111111-1111-4111-8111-111111111111"
 // Empty compiled schema is intentional while exact numbered migration and
 // recovery/observer remain review-only. No flag can provision a provider.
 for _,v:=range []struct{legacy,canary string}{{"",""},{"false","true"},{"true","true"},{"true","false"},{"false","1"}}{if installedVoicePrivateProvider(scope,startupFixtureEnv(v.legacy,v.canary))!=nil{t.Fatal("unreviewed installed provider constructed")}}
}
