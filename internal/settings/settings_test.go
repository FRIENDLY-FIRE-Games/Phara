package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func value(text string) json.RawMessage { return json.RawMessage(text) }

func TestRegistryScopesAndIsolation(t *testing.T) {
	seen := map[string]bool{}
	for _, scope := range []Scope{User, Device, Profile, Server} {
		list := Fields(scope)
		if len(list) == 0 {
			t.Fatalf("scope %q empty", scope)
		}
		for _, field := range list {
			if seen[field.ID] || field.Scope != scope {
				t.Fatalf("invalid field %s", field.ID)
			}
			seen[field.ID] = true
			if len(field.Default) != 0 {
				if _, err := ValidateValue(field.ID, field.Default); err != nil {
					t.Fatalf("%s default: %v", field.ID, err)
				}
			}
			if field.Exportable && scope != User && scope != Device {
				t.Fatalf("private scope exported: %s", field.ID)
			}
			if field.Policy && scope != User {
				t.Fatalf("server policy on non-user scope: %s", field.ID)
			}
		}
	}
	theme, _ := Lookup("appearance.theme")
	theme.Choices[0] = "forged"
	theme.Default[1] = 'x'
	again, _ := Lookup("appearance.theme")
	if again.Choices[0] != "dark" || string(again.Default) != `"dark"` {
		t.Fatal("lookup leaked mutable registry")
	}
	cache, _ := Lookup("files.cache-limit-mib")
	*cache.Min = -1
	cacheAgain, _ := Lookup("files.cache-limit-mib")
	if *cacheAgain.Min != 0 {
		t.Fatal("numeric bound mutated")
	}
}

func TestRoleGateSeparatesSpaceFromServer(t *testing.T) {
	for _, actor := range []Actor{{}, {ServerAdmin: true}, {SpaceManager: true}, {Verified: true, SpaceManager: true}, {Verified: true}} {
		if actor.CanOpenConsole() || actor.Allows(Server) {
			t.Fatalf("untrusted or non-server-admin actor allowed: %+v", actor)
		}
		if actor.Allows(User) != actor.Verified || actor.Allows(Profile) != actor.Verified || actor.Allows(Device) != actor.Verified {
			t.Fatalf("incorrect own settings scope: %+v", actor)
		}
	}
	admin := Actor{Verified: true, ServerAdmin: true}
	if _, err := VisibleFields(Actor{Verified: true, SpaceManager: true}, Server); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("space admin descriptors exposed")
	}
	if result, err := VisibleFields(admin, Server); err != nil || len(result) == 0 {
		t.Fatal("console descriptors missing")
	}
	if !admin.CanOpenConsole() || admin.Allows(Scope("unknown")) {
		t.Fatal("wrong console gate")
	}
}

func TestCanonicalValueValidation(t *testing.T) {
	cases := []struct{ field, input, want string }{
		{"appearance.theme", ` "system" `, `"system"`},
		{"notifications.badges", " true ", "true"},
		{"auth.remember-days", "365", "365"},
		{"storage.reserve-mib", "1024", "1024"},
		{"files.cache-limit-mib", "0", "0"},
		{"profile.display-name", `"  Роман  "`, `"Роман"`},
		{"profile.handle", `"roman.borik"`, `"roman.borik"`},
		{"profile.bio", `"line\nnext"`, `"line\nnext"`},
		{"profile.timezone", `"Asia/Vladivostok"`, `"Asia/Vladivostok"`},
		{"profile.timezone", `"UTC"`, `"UTC"`},
		{"notifications.quiet-days", "[7,1,3]", "[1,3,7]"},
		{"notifications.quiet-days", "[]", "[]"},
	}
	for _, c := range cases {
		got, err := ValidateValue(c.field, value(c.input))
		if err != nil || string(got) != c.want {
			t.Errorf("%s input %s: got %s err=%v, want %s", c.field, c.input, got, err, c.want)
		}
	}
	invalid := map[string][]string{
		"appearance.theme":          {`"other"`, "true", "null", `{"value":"dark"}`, `"light" "dark"`},
		"notifications.badges":      {"null", "1", `"true"`, "false true"},
		"auth.remember-days":        {"0", "366", "-1", "1.0", "1e2", "01", "null", `"30"`},
		"storage.reserve-mib":       {"1023", "1048577", "999999999999999999999999999999999"},
		"files.cache-limit-mib":     {"1", "15", "8193", "-500"},
		"profile.handle":            {`"admin"`, `"Upper"`, `"@tag"`, `"a/b"`, `""`},
		"profile.display-name":      {`" "`, `"\u0000"`, `"\ud800"`, strings.Repeat("x", maxValueBytes+1)},
		"profile.timezone":          {`"Local"`, `"../etc/passwd"`, `"/etc/passwd"`, `"Asia/NotAZone"`},
		"notifications.quiet-days":  {"null", "[null]", "[0]", "[8]", "[1,1]", "[1.0]", `["1"]`, "[{}]"},
		"notifications.quiet-start": {"1440", "-1"},
		"appearance.accent":         {`"url(https://evil.invalid)"`},
		"region.language":           {`"unshipped-locale"`},
	}
	for id, inputs := range invalid {
		for _, input := range inputs {
			if got, err := ValidateValue(id, value(input)); !errors.Is(err, ErrInvalidValue) || got != nil {
				t.Errorf("%s accepted %q: %s %v", id, input, got, err)
			}
		}
	}
	if _, err := ValidateValue("secret.unknown", value(`"secret"`)); !errors.Is(err, ErrUnknownField) {
		t.Fatal("unknown field accepted")
	}
	if _, err := ValidateValue("profile.display-name", []byte{'"', 0xff, '"'}); !errors.Is(err, ErrInvalidValue) {
		t.Fatal("invalid utf8 accepted")
	}
}

func TestPolicyPrecedenceAndImmutableResult(t *testing.T) {
	policy := Policy{Version: 4, Defaults: Values{"appearance.theme": value(`"light"`)}, Mandatory: Values{"notifications.sound": value("false")}}
	explicit := Values{"appearance.theme": value(`"system"`), "notifications.sound": value("true")}
	test := func(id string, input Values, want string, source Source, locked bool) {
		t.Helper()
		got, err := Resolve(id, input, policy)
		if err != nil || string(got.Value) != want || got.Source != source || got.Locked != locked || got.PolicyVersion != 4 {
			t.Fatalf("%s: %+v, %v", id, got, err)
		}
		if got.Locked != (got.Reason != "") {
			t.Fatal("lock reason not provided")
		}
		got.Value[0] = 'x'
	}
	test("appearance.theme", explicit, `"system"`, UserChoice, false)
	test("appearance.theme", nil, `"light"`, ServerDefault, false)
	test("notifications.sound", explicit, "false", ServerLocked, true)
	test("appearance.density", nil, `"normal"`, Builtin, false)
	test("files.cache-limit-mib", nil, "0", Builtin, false)
	test("appearance.theme", explicit, `"system"`, UserChoice, false)
	test("appearance.theme", nil, `"light"`, ServerDefault, false)
	if _, err := Resolve("profile.handle", nil, policy); !errors.Is(err, ErrWrongScope) {
		t.Fatal("identity incorrectly resolved as a personal pref")
	}
	for _, id := range []string{"files.cache-limit-mib", "profile.handle", "auth.remember-days", "voice.prefer-microphone"} {
		if _, err := ValidatePolicy(Policy{Mandatory: Values{id: value("false")}}); !errors.Is(err, ErrPolicyField) {
			t.Errorf("policy incorrectly accepted %s: %v", id, err)
		}
	}
	if _, err := Resolve("appearance.theme", nil, Policy{Mandatory: Values{"appearance.theme": value(`"bad"`)}}); !errors.Is(err, ErrInvalidValue) {
		t.Fatal("malformed policy failed open")
	}
}

func TestPatchResetAndPolicyProposals(t *testing.T) {
	user := Actor{Verified: true, SpaceManager: true}
	admin := Actor{Verified: true, ServerAdmin: true}
	policy := Policy{Version: 3, Mandatory: Values{"appearance.theme": value(`"dark"`)}}
	if _, err := PlanPatch(user, Server, Values{"auth.remember-days": value("30")}, policy); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("space admin may not change server policy")
	}
	if _, err := PlanPatch(user, User, Values{"appearance.theme": value(`"light"`)}, policy); !errors.Is(err, ErrLockedField) {
		t.Fatal("locked field accepted")
	}
	for _, id := range []string{"files.cache-limit-mib", "profile.display-name", "auth.remember-days"} {
		if _, err := PlanPatch(user, User, Values{id: value("30")}, policy); !errors.Is(err, ErrWrongScope) {
			t.Errorf("wrong scope %s accepted: %v", id, err)
		}
	}
	if got, err := PlanPatch(admin, Server, Values{"auth.remember-days": value("60")}, policy); err != nil || !got.RequiresStepUp {
		t.Fatalf("dangerous setting missing step-up: %+v %v", got, err)
	}
	if got, err := PlanPatch(admin, Server, Values{"workspace.default-task-layout": value(`"table"`)}, policy); err != nil || got.RequiresStepUp {
		t.Fatalf("ordinary proposed default should not require step-up: %+v %v", got, err)
	}
	if got, err := PlanPatch(user, Device, Values{"files.cache-limit-mib": value("256")}, policy); err != nil || got.RequiresStepUp {
		t.Fatalf("local settings patch: %+v %v", got, err)
	}
	if _, err := PlanPatch(user, Profile, Values{"profile.display-name": value(`"test"`)}, policy); !errors.Is(err, ErrWrongScope) {
		t.Fatal("identity writes must not go through generic patch")
	}
	keys, err := PlanSectionReset(user, User, "appearance", policy)
	if err != nil || len(keys) != 4 {
		t.Fatalf("reset locked theme and only appearance: %v %v", keys, err)
	}
	for _, id := range keys {
		if id == "appearance.theme" || !strings.HasPrefix(id, "appearance.") {
			t.Fatal("reset crossed field scope or lock")
		}
	}
	if _, err := PlanSectionReset(admin, Server, "audit", policy); !errors.Is(err, ErrWrongScope) {
		t.Fatal("generic reset must not purge admin policy")
	}
	next := Policy{Version: 3, Defaults: Values{"appearance.theme": value(`"light"`)}}
	if _, _, err := PlanPolicy(user, policy, next); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("space manager can propose server policy")
	}
	if _, step, err := PlanPolicy(admin, policy, next); err != nil || !step {
		t.Fatal("clearing mandatory requires fresh step-up")
	}
	current := Policy{Version: 3}
	if _, step, err := PlanPolicy(admin, current, next); err != nil || step {
		t.Fatal("ordinary default should be autosave eligible")
	}
	next.Version++
	if _, _, err := PlanPolicy(admin, current, next); !errors.Is(err, ErrInvalidValue) {
		t.Fatal("stale policy proposal accepted")
	}
}

func TestPortableExportImportExcludesPrivateAndOperationalData(t *testing.T) {
	actor := Actor{Verified: true}
	user := Values{
		"appearance.theme": value(`"light"`), "notifications.quiet-days": value("[7,1]"),
		"profile.display-name": value(`"private-profile"`), "profile.work-email": value(`"private@example.invalid"`),
		"session.token": value(`"secret-token"`), "auth.remember-days": value("60"),
		"notifications.channel-id": value(`"private-channel"`),
		"files.ask-save":           value("false"), // wrong scope, deliberately excluded
	}
	device := Values{
		"files.ask-save": value("true"), "files.cache-limit-mib": value("256"),
		"voice.prefer-microphone": value("true"), "voice.output-volume": value("44"),
		"raw.device-id": value(`"local-secret-id"`), "files.path": value(`"private-path"`),
	}
	exported, err := Export(actor, user, device)
	if err != nil {
		t.Fatal(err)
	}
	var document portableDocument
	if err := json.Unmarshal(exported, &document); err != nil || document.SchemaVersion != SchemaVersion || len(document.Values) != 3 {
		t.Fatalf("unexpected portable document %s %v", exported, err)
	}
	for _, unwanted := range []string{"private", "secret", "auth.remember-days", "cache-limit-mib", "voice.prefer-microphone", "voice.output-volume", "accountId", "serverScope"} {
		if bytes.Contains(exported, []byte(unwanted)) {
			t.Fatalf("export leaked %s", unwanted)
		}
	}
	policy := Policy{Mandatory: Values{"appearance.theme": value(`"dark"`)}}
	preview, err := PreviewImport(actor, exported, policy)
	if err != nil || len(preview.User) != 1 || string(preview.User["notifications.quiet-days"]) != "[1,7]" ||
		len(preview.Device) != 1 || string(preview.Device["files.ask-save"]) != "true" || len(preview.Blocked) != 1 || preview.Blocked[0] != "appearance.theme" {
		t.Fatalf("invalid preview %+v %v", preview, err)
	}
	for _, input := range []string{
		`{"schemaVersion":1,"values":{},"accountId":123}`,
		`{"schemaVersion":1,"values":{},"serverScope":"other"}`,
		`{"SchemaVersion":1,"values":{}}`,
		`{"schemaVersion":2,"values":{}}`,
		`{"schemaVersion":1,"schemaVersion":1,"values":{}}`,
		`{"schemaVersion":1,"values":{"appearance.theme":"light","appearance.theme":"dark"}}`,
		`{"schemaVersion":1,"values":null}`,
		`{"schemaVersion":1,"values":[]}`,
		`{"schemaVersion":1,"values":{}} {}`,
		`{"schemaVersion":1,"values":{"profile.display-name":"secret"}}`,
		`{"schemaVersion":1,"values":{"credentials.token":"secret"}}`,
		`{"schemaVersion":1,"values":{"__proto__":{"admin":true}}}`,
		`{"schemaVersion":1,"values":{"files.cache-limit-mib":256}}`,
		`{"schemaVersion":1,"values":{"appearance.theme":"evil"}}`,
		strings.Repeat(" ", MaxPortableBytes+1),
	} {
		got, err := PreviewImport(actor, []byte(input), policy)
		if err == nil || got.User != nil || got.Device != nil || strings.Contains(err.Error(), "secret") {
			t.Fatalf("unsafe import did not reject atomically: %v", err)
		}
	}
	if _, err := Export(Actor{}, user, device); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("unauthenticated export")
	}
	if _, err := PreviewImport(Actor{}, exported, policy); !errors.Is(err, ErrUnauthorized) {
		t.Fatal("unexpected unauthenticated import")
	}
}

func TestKnownLocalShortcutShapeAndConflicts(t *testing.T) {
	actor := Actor{Verified: true}
	for _, input := range []string{`"Mod+W"`, `"Ctrl+L"`, `"Meta+Shift+I"`, `"Alt+F4"`, `"Shift+S"`, `"Mod+Ctrl+K"`, `"Ctrl+Ctrl+K"`, `"Mod+Space"`, `"Mod+K+J"`, `"Mod+https://evil.invalid"`} {
		if _, err := ValidateValue("shortcuts.workspace.search", value(input)); !errors.Is(err, ErrInvalidValue) {
			t.Errorf("reserved or malformed chord accepted: %s (%v)", input, err)
		}
	}
	got, err := ValidateValue("shortcuts.document.child-page", value(`"Alt+Mod+n"`))
	if err != nil || string(got) != `"Mod+Alt+N"` {
		t.Fatalf("shortcut normalization %s %v", got, err)
	}
	if err := ValidateShortcutAssignments(nil); err != nil {
		t.Fatalf("existing defaults conflict: %v", err)
	}
	if err := ValidateShortcutAssignments(Values{"shortcuts.document.child-page": value(`"Ctrl+K"`)}); !errors.Is(err, ErrShortcutConflict) {
		t.Fatal("document shortcut remap collided with existing Mod+K")
	}
	candidate := Values{"shortcuts.document.link": value(`"Mod+Shift+K"`), "shortcuts.document.child-page": value(`"Mod+K"`), "shortcuts.messenger.search": value(`"Mod+K"`)}
	if err := ValidateShortcutAssignments(candidate); err != nil {
		t.Fatalf("different contexts or atomic remap wrongly blocked: %v", err)
	}
	exported, err := Export(actor, nil, candidate)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := PreviewImport(actor, exported, Policy{})
	if err != nil || len(preview.Device) != 3 || len(preview.User) != 0 {
		t.Fatalf("safe shortcut portable preview: %+v %v", preview, err)
	}
	if got, err := PreviewImport(actor, []byte(`{"schemaVersion":1,"values":{"shortcuts.document.child-page":"Mod+K"}}`), Policy{}); !errors.Is(err, ErrShortcutConflict) || got.Device != nil {
		t.Fatal("conflicting import accepted")
	}
	if _, err := PlanPatch(actor, User, candidate, Policy{}); !errors.Is(err, ErrWrongScope) {
		t.Fatal("local shortcut assigned to server preference scope")
	}
	keys, err := PlanSectionReset(actor, Device, "shortcuts", Policy{})
	if err != nil || len(keys) != 4 {
		t.Fatalf("shortcut reset missing real commands: %v %v", keys, err)
	}
}
