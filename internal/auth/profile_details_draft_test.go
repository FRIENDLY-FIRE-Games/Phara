package auth

import (
	"encoding/json"
	"strings"
	"testing"
)

const draftValidInput = `{"version":0,"title":"Engineer","team":"Studio","bio":"About\nMe","timezone":"Europe/Amsterdam","status":"Working","availability":"busy","workEmail":"WORK@example.test","workPhone":"+31 123 456","workMessenger":"Telegram: @work","workEmailVisible":false,"workPhoneVisible":false,"workMessengerVisible":false}`

func TestDraftProfileDetailsValidation(t *testing.T) {
	var value draftProfileUpdate
	if err := json.Unmarshal([]byte(draftValidInput), &value); err != nil || value.WorkEmail != "work@example.test" || value.Bio != "About\nMe" || value.Version != 0 || value.WorkEmailVisible {
		t.Fatalf("valid profile: %+v %v", value, err)
	}
	for _, tc := range []struct{ old, new string }{
		{`"title":"Engineer"`, `"title":"` + strings.Repeat("я", 101) + `"`}, {`"bio":"About\nMe"`, `"bio":"` + strings.Repeat("x", 501) + `"`},
		{`"version":0`, `"version":null`}, {`"version":0`, `"version":-1`}, {`"version":0`, `"version":9007199254740991`},
		{`"timezone":"Europe/Amsterdam"`, `"timezone":"../etc/passwd"`}, {`"timezone":"Europe/Amsterdam"`, `"timezone":"Not/AZone"`},
		{`"status":"Working"`, `"status":"x\nspoof"`}, {`"team":"Studio"`, `"team":"x\u202ey"`}, {`"title":"Engineer"`, `"title":"x\ud800y"`},
		{`"availability":"busy"`, `"availability":"online-actual"`}, {`"workEmail":"WORK@example.test"`, `"workEmail":"Name <work@example.test>"`},
		{`"workPhone":"+31 123 456"`, `"workPhone":"javascript:123"`}, {`"workMessenger":"Telegram: @work"`, `"workMessenger":"https://example.test/work"`},
		{`"workEmailVisible":false`, `"workEmailVisible":null`}, {`"workEmailVisible":false`, `"workEmailVisible":false,"workEmailVisible":true`},
		{`"workEmailVisible":false`, `"accountId":7`}, {`"workEmailVisible":false,`, ` `},
		{`"workEmail":"WORK@example.test"`, `"workEmail":""` + `,"workEmailVisible":true`},
	} {
		invalid := strings.Replace(draftValidInput, tc.old, tc.new, 1)
		if err := json.Unmarshal([]byte(invalid), &value); err == nil {
			t.Errorf("accepted %s", tc.new)
		}
	}
	invalidVisibility := strings.Replace(strings.Replace(draftValidInput, `"workEmail":"WORK@example.test"`, `"workEmail":""`, 1), `"workEmailVisible":false`, `"workEmailVisible":true`, 1)
	if err := json.Unmarshal([]byte(invalidVisibility), &value); err == nil {
		t.Fatal("visible empty contact accepted")
	}
	cleared := strings.ReplaceAll(draftValidInput, `"Europe/Amsterdam"`, `""`)
	cleared = strings.ReplaceAll(cleared, `"busy"`, `""`)
	if err := json.Unmarshal([]byte(cleared), &value); err != nil || value.Timezone != "" || value.Availability != "" {
		t.Fatalf("unset timezone and availability: %v", err)
	}
}
