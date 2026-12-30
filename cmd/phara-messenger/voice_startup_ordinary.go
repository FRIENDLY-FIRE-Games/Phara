//go:build !phara_voice_legacy_media_fixture

package main

import (
 "context"
 "phara/internal/messenger"
)

// The ordinary release cannot construct a broad voice controller by toggling
// PHARA_VOICE_ENABLED or any other environment flag.
func startLegacySyntheticVoice(context.Context,*messenger.Server,func(string)string)bool{return false}
