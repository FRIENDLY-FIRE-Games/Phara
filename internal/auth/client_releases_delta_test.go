package auth

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"testing"
	"testing/fstest"
)

func TestOptionalWindowsDeltaDoesNotDisableFullRelease(t *testing.T) {
	data := []byte("fixture installer")
	block := make([]byte, 36)
	binary.BigEndian.PutUint32(block, uint32(len(data)))
	digest := sha256.Sum256(data)
	copy(block[4:], digest[:])
	sig := base64.StdEncoding.EncodeToString(make([]byte, 256))
	valid := map[string]any{"version": 1, "map": base64.StdEncoding.EncodeToString(block), "signature": sig}
	for _, tc := range []struct {
		name  string
		delta any
		want  bool
	}{
		{"old", nil, false}, {"valid", valid, true},
		{"unknown field", map[string]any{"version": 1, "map": valid["map"], "signature": sig, "extra": true}, false},
		{"wrong version", map[string]any{"version": 2, "map": valid["map"], "signature": sig}, false},
		{"bad encoding", map[string]any{"version": 1, "map": "bad", "signature": sig}, false},
		{"bad size", map[string]any{"version": 1, "map": base64.StdEncoding.EncodeToString(make([]byte, 36)), "signature": sig}, false},
		{"bad signature shape", map[string]any{"version": 1, "map": valid["map"], "signature": "AAAA"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(tc.delta)
			if err != nil {
				t.Fatal(err)
			}
			windows := clientRelease{Platform: "windows", Version: "1.0.7", Build: 7, Size: int64(len(data)), SHA256: hex.EncodeToString(digest[:]), Signature: sig, Delta: raw}
			android := windows
			android.Platform = "android"
			catalog, err := json.Marshal(clientReleaseCatalog{Windows: windows, Android: android})
			if err != nil {
				t.Fatal(err)
			}
			files := fstest.MapFS{"latest.json": {Data: catalog}}
			release, err := readClientRelease(files, "windows")
			if err != nil {
				t.Fatalf("full release unavailable: %v", err)
			}
			if (len(release.Delta) > 0) != tc.want {
				t.Fatalf("unexpected delta: %s", release.Delta)
			}
			release, err = readClientRelease(files, "android")
			if err != nil || len(release.Delta) != 0 {
				t.Fatal("Android must retain full release only")
			}
		})
	}
}
