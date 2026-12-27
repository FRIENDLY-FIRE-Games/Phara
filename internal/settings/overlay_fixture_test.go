package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// A checked-in synthetic fixture generated from the authoritative descriptors,
// not a second hand-maintained settings schema. No runtime route or user data.
func TestPersonalOverlayFixtureMatchesRegistry(t *testing.T) {
	type row struct {
		Descriptor Field     `json:"descriptor"`
		Effective  Effective `json:"effective"`
	}
	type section struct {
		ID            string `json:"id"`
		Version       int64  `json:"version"`
		PolicyVersion int64  `json:"policyVersion"`
		Fields        []row  `json:"fields"`
	}
	policy := Policy{Version: 3, Mandatory: Values{"notifications.sound": raw(false)}}
	owner := Actor{Verified: true}
	makeSection := func(id string, ids ...string) section {
		out := section{ID: id, Version: 1, PolicyVersion: policy.Version, Fields: make([]row, 0, len(ids))}
		for _, fieldID := range ids {
			field, ok := Lookup(fieldID)
			if !ok || field.Section != id || !owner.Allows(field.Scope) {
				t.Fatalf("fixture field not authorized: %s", fieldID)
			}
			var effective Effective
			if field.Scope == Profile {
				synthetic := Values{"profile.display-name": raw("Ирина Пример"), "profile.handle": raw("fixture")}
				value, err := ValidateValue(fieldID, synthetic[fieldID])
				if err != nil {
					t.Fatal(err)
				}
				effective = Effective{Value: value, Source: UserChoice, PolicyVersion: policy.Version}
			} else {
				value, err := Resolve(fieldID, nil, policy)
				if err != nil {
					t.Fatal(err)
				}
				effective = value
			}
			out.Fields = append(out.Fields, row{field, effective})
		}
		return out
	}
	fixture := struct {
		SchemaVersion int       `json:"schemaVersion"`
		ServerScope   string    `json:"serverScope"`
		AccountID     int       `json:"accountId"`
		Sections      []section `json:"sections"`
		MemberConsole bool      `json:"memberConsole"`
		SpaceConsole  bool      `json:"spaceConsole"`
		AdminConsole  bool      `json:"adminConsole"`
	}{
		SchemaVersion: SchemaVersion,
		ServerScope:   "00000000-0000-4000-8000-000000000001",
		AccountID:     7,
		Sections: []section{
			makeSection("profile", "profile.display-name", "profile.handle"),
			makeSection("appearance", "appearance.theme", "appearance.density", "appearance.font-size", "appearance.motion", "appearance.accent"),
			makeSection("notifications", "notifications.workspace", "notifications.messenger", "notifications.mentions", "notifications.direct", "notifications.sound", "notifications.badges", "notifications.quiet-enabled", "notifications.quiet-start", "notifications.quiet-end", "notifications.quiet-days"),
		},
		MemberConsole: owner.CanOpenConsole(),
		SpaceConsole:  (Actor{Verified: true, SpaceManager: true}).CanOpenConsole(),
		AdminConsole:  (Actor{Verified: true, ServerAdmin: true}).CanOpenConsole(),
	}
	want, err := json.MarshalIndent(fixture, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want = append(want, '\n')
	path := filepath.Join("..", "..", "web", "personal-settings-fixture.json")
	if os.Getenv("PHARA_REGENERATE_SETTINGS_FIXTURE") == "1" {
		if err := os.WriteFile(path, want, 0644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatal("synthetic settings fixture differs from registry; regenerate explicitly")
	}
}
