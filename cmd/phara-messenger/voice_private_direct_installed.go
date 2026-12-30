package main

import (
 "context"
 "phara/internal/messenger"
)
// Separate exact compiled schema pin is the verified M069 catalog; actual
// provider/maintenance installation remains separately approved. Nothing
// in env or a mounted file can fill the compile-time pin.
const installedVoiceDirectSchemaManifestSHA256="205c8fad7f4e5b34cd9db15911d817f8f464af6f990500f408a7233488b9cfd3"
func installedVoiceDirectProvider(scope string,getenv func(string)string)messenger.VoiceDirectStartupProvider{
 if getenv==nil||getenv("PHARA_VOICE_SUPERVISED_DIRECT_REQUESTED")!="true"||voiceStartupSelection(getenv("PHARA_VOICE_ENABLED"),getenv("PHARA_VOICE_CANARY_REQUESTED"))!=voiceStartupOff{return nil};return readInstalledVoiceDirectProvider(scope,installedVoiceDirectSchemaManifestSHA256)
}
func configureVoiceStartupWithDirect(ctx context.Context,s *messenger.Server,getenv func(string)string,strict messenger.VoiceCanaryStartupProvider,direct messenger.VoiceDirectStartupProvider)string{
 if getenv==nil||s==nil||s.Voice!=nil||s.VoiceMedia!=nil{return "configuration-invalid"};switch getenv("PHARA_VOICE_SUPERVISED_DIRECT_REQUESTED"){case "","false":return configureVoiceStartup(ctx,s,getenv,strict);case "true":if voiceStartupSelection(getenv("PHARA_VOICE_ENABLED"),getenv("PHARA_VOICE_CANARY_REQUESTED"))!=voiceStartupOff{return "configuration-invalid"};if direct==nil{return "supervised-direct-authority-unavailable"};if s.StartVoiceSupervisedDirect(ctx,direct)!=nil{return "supervised-direct-validation-failed"};return "supervised-direct-ready";default:return "configuration-invalid"}
}
