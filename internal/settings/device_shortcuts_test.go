package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestShippingDeviceShortcutsUseRegistryDefaults(t *testing.T) {
	rawFile, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "device-shortcut-definitions.json"))
	if err != nil {
		t.Fatal(err)
	}
	var descriptors []struct {
		ID, Context, Default string
		Choices              []string
	}
	if err = json.Unmarshal(rawFile, &descriptors); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, field := range Fields(Device) {
		if field.Kind == Shortcut {
			count++
		}
	}
	if len(descriptors) != count {
		t.Fatal("device shortcut registry differs")
	}
	seen := map[string]bool{}
	for _, descriptor := range descriptors {
		field, ok := Lookup(descriptor.ID)
		if !ok || seen[descriptor.ID] || field.Scope != Device || field.Kind != Shortcut || field.Policy || field.ShortcutContext != descriptor.Context {
			t.Fatal(descriptor.ID)
		}
		seen[descriptor.ID] = true
		var defaultKey string
		if err = json.Unmarshal(field.Default, &defaultKey); err != nil || defaultKey != descriptor.Default {
			t.Fatal(descriptor.ID, "default")
		}
		defaultPresent := false
		for _, candidate := range descriptor.Choices {
			if candidate == defaultKey {
				defaultPresent = true
			}
			out, err := canonicalShortcut(candidate)
			if err != nil || out != candidate {
				t.Fatal(descriptor.ID, candidate, err)
			}
		}
		if !defaultPresent {
			t.Fatal(descriptor.ID, "choices exclude default")
		}
	}
}
