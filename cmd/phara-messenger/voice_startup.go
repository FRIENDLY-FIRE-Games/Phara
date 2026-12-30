package main

import (
 "context"
 "phara/internal/messenger"
)

// Exact mode selector. The environment may REQUEST a canary but can never
// authorize one. Broad legacy true is rejected in the ordinary binary; the
// separate compile-tag-only hosted media fixture preserves historical tests.
type voiceStartupMode uint8
const(voiceStartupOff voiceStartupMode=iota;voiceStartupCanary;voiceStartupLegacyFixture;voiceStartupInvalid)
func voiceStartupSelection(legacy,canary string)voiceStartupMode{
 if (legacy!=""&&legacy!="false"&&legacy!="true")||(canary!=""&&canary!="false"&&canary!="true"){return voiceStartupInvalid}
 if legacy=="true"&&canary=="true"{return voiceStartupInvalid}
 if canary=="true"{return voiceStartupCanary}
 if legacy=="true"{return voiceStartupLegacyFixture}
 return voiceStartupOff
}

// Returns a fixed redaction-safe reason for status/logging. No error stops
// text startup. No fallback from a missing/failed canary provider to legacy.
func configureVoiceStartup(ctx context.Context,s *messenger.Server,getenv func(string)string,provider messenger.VoiceCanaryStartupProvider)string{
 if getenv==nil||s==nil||s.Voice!=nil||s.VoiceMedia!=nil{return "configuration-invalid"}
 switch voiceStartupSelection(getenv("PHARA_VOICE_ENABLED"),getenv("PHARA_VOICE_CANARY_REQUESTED")){
 case voiceStartupOff:return "off"
 case voiceStartupCanary:if provider==nil{return "canary-authority-unavailable"};if s.StartVoiceCanary(ctx,provider)!=nil{return "canary-validation-failed"};return "canary-ready"
 case voiceStartupLegacyFixture:if startLegacySyntheticVoice(ctx,s,getenv){return "synthetic-fixture-ready"};return "legacy-voice-disabled"
 default:return "configuration-invalid"
 }
}
