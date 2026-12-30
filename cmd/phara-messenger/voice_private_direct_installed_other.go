//go:build !linux

package main

import "phara/internal/messenger"
func readInstalledVoiceDirectProvider(scope,compiledSchema string)messenger.VoiceDirectStartupProvider{return nil}
