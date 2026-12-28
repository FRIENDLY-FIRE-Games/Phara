//go:build linux

package messenger

import "testing"

func TestAttachmentProbeMountVerification(t *testing.T) {
	const row = "12 1 8:1 /volumes/probe /run/phara-messenger-space ro,relatime master:1 - ext4 /dev/fixture rw\n"
	if !attachmentProbeMountVerified(row, "8:1") {
		t.Fatal("existing read-only exact mount rejected")
	}
	for _, tc := range []struct{ mounts, device string }{
		{"", "8:1"},
		{row, "8:2"},
		{row + row, "8:1"},
		{"12 1 8:1 /volumes/probe /run/phara-messenger-space rw,relatime - ext4 /dev/fixture rw\n", "8:1"},
		{row + "13 12 8:1 /other /run/phara-messenger-space/nested ro - ext4 /dev/fixture rw\n", "8:1"},
	} {
		if attachmentProbeMountVerified(tc.mounts, tc.device) {
			t.Fatal("ambiguous, writable or wrong-device mount accepted")
		}
	}
}
