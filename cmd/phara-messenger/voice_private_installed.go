package main

import (
 "phara/internal/messenger"
)

// Empty until exact reviewed owner migration/ACL/backup schema manifest is
// approved and compiled. Neither env nor mounted values can fill this pin.
// This branch is review-only and must remain unactivatable in normal release.
const installedVoiceOwnerSchemaManifestSHA256=""

func installedVoicePrivateProvider(scope string,getenv func(string)string)messenger.VoiceCanaryStartupProvider{
 if getenv==nil||voiceStartupSelection(getenv("PHARA_VOICE_ENABLED"),getenv("PHARA_VOICE_CANARY_REQUESTED"))!=voiceStartupCanary{return nil}
 return readInstalledVoicePrivateProvider(scope,installedVoiceOwnerSchemaManifestSHA256)
}
