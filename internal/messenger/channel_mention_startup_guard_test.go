package messenger

import "testing"

func TestCombinedOrdinaryMentionStartupDefaultOff(t *testing.T) {
	for _, flag := range []string{"", "0"} {
		if err := ChannelMentionReviewStartupGuard(flag); err != nil { t.Fatal(err) }
	}
	for _, flag := range []string{"1", "invalid"} {
		if err := ChannelMentionReviewStartupGuard(flag); err == nil { t.Fatal("unapproved runtime", flag) }
	}
}