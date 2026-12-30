//go:build !linux

package main

import "phara/internal/messenger"

func readInstalledVoicePrivateProvider(scope,compiledSchema string)messenger.VoiceCanaryStartupProvider{return nil}
