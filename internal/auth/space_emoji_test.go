package auth

import "testing"

func TestValidSpaceEmoji(t *testing.T) {
	for _, icon := range []string{"", "📁", "☕", "🏳️‍🌈", "👩🏽‍💻", "🇷🇺", "1️⃣", "🚀", "⭐"} {
		if !validSpaceEmoji(icon) {
			t.Errorf("valid icon rejected: %q", icon)
		}
	}
	for _, icon := range []string{"words", "<img>", "🐙🚀", "🚀x", "\u200d", "\u0000"} {
		if validSpaceEmoji(icon) {
			t.Errorf("invalid icon accepted: %q", icon)
		}
	}
}
