//go:build linux || windows

package auth

import "testing"

func TestUploadSpacePlatformQuery(t *testing.T) {
	if _, err := uploadAvailableBytes(t.TempDir()); err != nil {
		t.Fatalf("local existing filesystem query: %v", err)
	}
}
