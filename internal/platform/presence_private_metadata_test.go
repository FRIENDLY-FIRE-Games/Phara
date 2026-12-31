package platform

import (
	"context"
	"os"
	"testing"
)

func TestPresencePrivateMetadataExactAndNoForeignRole(t *testing.T) {
	for _, r := range []string{"owner", "messenger"} {
		names, e := presenceRuntimeNames(r)
		if e != nil || len(names) != 6 {
			t.Fatal("wrong fixed role names")
		}
	}
	if _, e := presenceRuntimeNames("../private"); e == nil {
		t.Fatal("foreign role")
	}
	if !validPresencePrivateMetadata(0440, 32, 0, 10001, 1) {
		t.Fatal("exact metadata refused")
	}
	for _, v := range []struct {
		mode            os.FileMode
		size            int64
		uid, gid, links uint64
	}{
		{0400, 32, 0, 10001, 1}, {0444, 32, 0, 10001, 1}, {os.ModeSymlink | 0440, 32, 0, 10001, 1}, {0440, 0, 0, 10001, 1}, {0440, 65537, 0, 10001, 1}, {0440, 32, 10001, 10001, 1}, {0440, 32, 0, 1001, 1}, {0440, 32, 0, 10001, 2},
	} {
		if validPresencePrivateMetadata(v.mode, v.size, v.uid, v.gid, v.links) {
			t.Fatalf("bad metadata accepted: %+v", v)
		}
	}
}

func TestPresencePrivateLocalStateRejectsArbitraryInput(t *testing.T) {
	if CheckPresenceLocalState(context.Background(), "https://example.invalid") == nil {
		t.Fatal("arbitrary state accepted")
	}
}
