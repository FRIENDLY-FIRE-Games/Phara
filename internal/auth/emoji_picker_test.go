package auth

import "testing"

func TestEmojiReferenceAndExtendedUnicode(t *testing.T) {
	for _, v := range []string{"🏴\U000e0067\U000e0062\U000e0065\U000e006e\U000e0067\U000e007f", "◽", "↔️", "‼️", "ℹ️", "〰️", "\U0001FAEA", ":emoji:abcdefghijklmnopqrstuv:"} {
		if !validSpaceEmoji(v) {
			t.Errorf("valid emoji %q rejected", v)
		}
	}
	for _, v := range []string{":emoji:0:", ":emoji:01:", ":emoji:abcdefghijklmnopqrstuvv:", ":emoji:abcdefghijklmnopqrstuv:/x", "https://example.test/a", "abc"} {
		if validSpaceEmoji(v) {
			t.Errorf("invalid emoji %q accepted", v)
		}
	}
}
