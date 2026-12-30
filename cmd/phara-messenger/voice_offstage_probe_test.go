package main

import "testing"

func TestVoiceOffStageProbeRequiresExactIsolatedNetwork(t *testing.T){
 t.Setenv("PHARA_VOICE_OFF_STAGE_PROBE","");if offStageNetworkOnly(){t.Fatal("ordinary probe admitted")}
 t.Setenv("PHARA_VOICE_OFF_STAGE_PROBE","1");t.Setenv("PHARA_VOICE_CANARY_REQUESTED","true");if offStageNetworkOnly(){t.Fatal("voice-enabled probe admitted")}
}
